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

function Fail([string]$msg) { Write-Host "icore install: $msg" -ForegroundColor Red; throw "icore install failed: $msg" }

$repo = 'nirmal-ilink/icore-cli'
$base = if ($env:ICORE_RELEASES_URL) { $env:ICORE_RELEASES_URL.TrimEnd('/') } else { "https://github.com/$repo/releases" }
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

    if ((Get-Command cosign -ErrorAction SilentlyContinue) -and $env:ICORE_SKIP_SIGNATURE -ne '1') {
        $bundle = Join-Path $tmp 'checksums.txt.sigstore.json'
        $haveBundle = $true
        try { Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$Version/checksums.txt.sigstore.json" -OutFile $bundle } catch { $haveBundle = $false }
        if ($haveBundle) {
            & cosign verify-blob (Join-Path $tmp 'checksums.txt') --bundle $bundle `
                --certificate-identity-regexp "^https://github.com/$repo/\.github/workflows/release\.yml@refs/tags/v" `
                --certificate-oidc-issuer https://token.actions.githubusercontent.com *> $null
            if ($LASTEXITCODE -ne 0) { Fail 'signature verification of checksums.txt failed; nothing was installed' }
            Write-Host 'Signature verified (cosign, Sigstore).'
        }
    }

    $unpacked = Join-Path $tmp 'unpacked'
    Expand-Archive -Path (Join-Path $tmp $asset) -DestinationPath $unpacked -Force
    $newExe = Join-Path $unpacked 'icore.exe'
    if (-not (Test-Path $newExe)) { Fail "$asset does not contain icore.exe" }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $target = Join-Path $InstallDir 'icore.exe'
    $staged = Join-Path $InstallDir ".icore.new.$PID.exe"
    Copy-Item $newExe $staged -Force
    if (Test-Path $target) {
        # A running icore.exe cannot be overwritten but can be renamed.
        $old = "$target.old"
        Remove-Item $old -Force -ErrorAction SilentlyContinue
        Move-Item $target $old -Force
    }
    Move-Item $staged $target -Force
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

Write-Host "Installed icore $Version to $target"
if (-not $NoModifyPath) {
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $entries = @($userPath -split ';' | Where-Object { $_ })
    if ($entries -notcontains $InstallDir) {
        [Environment]::SetEnvironmentVariable('Path', (($entries + $InstallDir) -join ';'), 'User')
        Write-Host "Added $InstallDir to your user PATH (open a new terminal to pick it up)."
    }
    if (($env:Path -split ';') -notcontains $InstallDir) { $env:Path = "$env:Path;$InstallDir" }
}
& $target version
Write-Host ''
Write-Host 'Next: icore init'
}
