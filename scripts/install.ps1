# Install the icore CLI on Windows.
#
#   irm https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.ps1 | iex
#
# Pin a version or folder with environment variables (irm | iex cannot take arguments):
#   $env:ICORE_VERSION = 'v0.1.0'; irm https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.ps1 | iex
#   $env:ICORE_INSTALL_DIR = 'D:\tools\icore'
# Or run it as a script block with parameters:
#   & ([scriptblock]::Create((irm https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.ps1))) -Version v0.1.0
#
# The zip is verified against the release's checksums.txt before anything is installed.
# Installs per user under %LOCALAPPDATA%\Programs\icore and adds it to the user PATH; no admin rights.
param(
    [string]$Version = $env:ICORE_VERSION,
    [string]$InstallDir = $env:ICORE_INSTALL_DIR,
    [switch]$NoModifyPath
)

# Everything runs in a child scope so `irm | iex` leaves no variables or preferences behind.
& {
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# Runs a native program, discards its output and returns its exit code. Windows PowerShell 5.1
# turns a native program's redirected stderr into error records, which $ErrorActionPreference =
# 'Stop' makes fatal: cosign and gh print their results on stderr, so the preference is relaxed
# for the call and the exit code decides.
function Invoke-Native([scriptblock]$Command) {
    $saved = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & $Command 2>&1 | Out-Null
        return $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $saved
    }
}

function Test-GhSignedIn {
    if (-not (Get-Command gh -ErrorAction SilentlyContinue)) { return $false }
    return ((Invoke-Native { gh auth status }) -eq 0)
}

function Fail([string]$msg) { Write-Host "icore install: $msg" -ForegroundColor Red; throw "icore install failed: $msg" }

$repo = 'nirmal-ilink/icore-cli'
$base = if ($env:ICORE_RELEASES_URL) { $env:ICORE_RELEASES_URL.TrimEnd('/') } else { "https://github.com/$repo/releases" }
if ($base -notmatch '^https://' -and $base -notmatch '^http://(127\.0\.0\.1|localhost)(:|/|$)') { Fail 'ICORE_RELEASES_URL must use https' }
if (-not $InstallDir) { $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\icore' }

# Windows PowerShell 5.1 defaults to old TLS versions.
try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch { }

# Only x64 builds are published; Windows on ARM runs them under emulation.
$arch = 'amd64'

Add-Type -AssemblyName System.Net.Http
$handler = New-Object System.Net.Http.HttpClientHandler
$handler.AllowAutoRedirect = $false
$noRedirect = New-Object System.Net.Http.HttpClient($handler)
$noRedirect.DefaultRequestHeaders.UserAgent.ParseAdd('icore-install-ps1')

if (-not $Version) {
    $resp = $noRedirect.SendAsync((New-Object System.Net.Http.HttpRequestMessage([System.Net.Http.HttpMethod]::Head, "$base/latest"))).GetAwaiter().GetResult()
    $location = $resp.Headers.Location
    if (-not $location) { Fail "could not look up the latest release at $base/latest (HTTP $([int]$resp.StatusCode))" }
    $Version = ($location.ToString().TrimEnd('/') -split '/')[-1]
}
if (-not $Version.StartsWith('v')) { $Version = "v$Version" }
if ($Version -notmatch '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$') { Fail "invalid version '$Version'" }
$num = $Version.Substring(1)
$asset = "icore_${num}_windows_${arch}.zip"

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("icore-install-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    Write-Host "Downloading icore $Version for windows/$arch..."
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$Version/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')
    } catch { Fail "could not download checksums.txt for $Version (does that release exist?)" }
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$Version/$asset" -OutFile (Join-Path $tmp $asset)
    } catch { Fail "could not download $asset" }

    $want = $null
    foreach ($line in Get-Content (Join-Path $tmp 'checksums.txt')) {
        $parts = $line -split '\s+'
        if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $asset) { $want = $parts[0].ToLowerInvariant() }
    }
    if (-not $want) { Fail "checksums.txt has no entry for $asset" }
    $got = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $asset)).Hash.ToLowerInvariant()
    if ($want -ne $got) { Fail "checksum mismatch for $asset (expected $want, got $got); nothing was installed" }
    Write-Host "Checksum verified (sha256 $got)."

    # With cosign on PATH the signature is required: a missing bundle is a failure, not a skip.
    if ((Get-Command cosign -ErrorAction SilentlyContinue) -and $env:ICORE_SKIP_SIGNATURE -ne '1') {
        $bundle = Join-Path $tmp 'checksums.txt.sigstore.json'
        try { Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$Version/checksums.txt.sigstore.json" -OutFile $bundle } catch { Fail 'the release has no signature bundle; nothing was installed' }
        $sums = Join-Path $tmp 'checksums.txt'
        $code = Invoke-Native { cosign verify-blob $sums --bundle $bundle `
            --certificate-identity-regexp "^https://github.com/$repo/\.github/workflows/release\.yml@refs/tags/v" `
            --certificate-oidc-issuer https://token.actions.githubusercontent.com }
        if ($code -ne 0) { Fail 'signature verification of checksums.txt failed; nothing was installed' }
        Write-Host 'Signature verified (cosign, Sigstore).'
    } elseif ($env:ICORE_SKIP_SIGNATURE -ne '1' -and (Test-GhSignedIn)) {
        $archive = Join-Path $tmp $asset
        $code = Invoke-Native { gh attestation verify $archive --repo $repo }
        if ($code -ne 0) { Fail "build provenance verification of $asset failed; nothing was installed" }
        Write-Host 'Provenance verified (gh attestation, Sigstore).'
    } else {
        Write-Host 'Note: neither cosign nor a signed-in gh was found, so only the checksum was checked:'
        Write-Host "this trusts GitHub's TLS. icore upgrade always verifies signatures."
    }

    $unpacked = Join-Path $tmp 'unpacked'
    Expand-Archive -Path (Join-Path $tmp $asset) -DestinationPath $unpacked -Force
    $newExe = Join-Path $unpacked 'icore.exe'
    if (-not (Test-Path $newExe)) { Fail "$asset does not contain icore.exe" }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $target = Join-Path $InstallDir 'icore.exe'
    $staged = Join-Path $InstallDir ".icore.new.$PID.exe"
    Copy-Item $newExe $staged -Force
    $old = "$target.old"
    $hadOld = Test-Path $target
    if ($hadOld) {
        # A running icore.exe cannot be overwritten but can be renamed.
        Remove-Item $old -Force -ErrorAction SilentlyContinue
        Move-Item $target $old -Force
    }
    try {
        Move-Item $staged $target -Force
    } catch {
        # Put the working binary back rather than leave no icore at all.
        if ($hadOld) { Move-Item $old $target -Force -ErrorAction SilentlyContinue }
        Remove-Item $staged -Force -ErrorAction SilentlyContinue
        Fail "could not install to ${target}: $($_.Exception.Message)"
    }
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

Write-Host "Installed icore $Version to $target"
if (-not $NoModifyPath) {
    # Read and write the raw registry value: [Environment]::SetEnvironmentVariable would
    # store PATH as REG_SZ and silently break entries such as %USERPROFILE%\bin.
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
    $raw = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    $entries = @($raw -split ';' | Where-Object { $_ })
    if ($entries -notcontains $InstallDir) {
        $kind = if ($raw) { $key.GetValueKind('Path') } else { [Microsoft.Win32.RegistryValueKind]::ExpandString }
        $key.SetValue('Path', (($entries + $InstallDir) -join ';'), $kind)
        # Tell running programs (Explorer, new terminals) that the environment changed.
        [Environment]::SetEnvironmentVariable('ICORE_INSTALL_PATH_REFRESH', '1', 'User')
        [Environment]::SetEnvironmentVariable('ICORE_INSTALL_PATH_REFRESH', $null, 'User')
        Write-Host "Added $InstallDir to your user PATH (open a new terminal to pick it up)."
    }
    $key.Close()
    if (($env:Path -split ';') -notcontains $InstallDir) { $env:Path = "$env:Path;$InstallDir" }
}
& $target version
Write-Host ''
Write-Host 'Next: icore init'
}
