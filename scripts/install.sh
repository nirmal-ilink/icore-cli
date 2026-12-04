#!/bin/sh
# Install the icore CLI on macOS or Linux.
#
#   curl -fsSL https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.sh | sh
#   curl -fsSL https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.sh | sh -s -- --version v0.1.0
#
# Options (flags or environment variables):
#   --version vX.Y.Z  / ICORE_VERSION       pin a release (default: latest)
#   --dir PATH        / ICORE_INSTALL_DIR   install folder (default: ~/.local/bin)
#   ICORE_RELEASES_URL                      mirror of the GitHub Releases layout
#
# The archive is verified against the release's checksums.txt before anything is
# installed. When cosign is on PATH, the checksums.txt signature is verified too.
# Never needs sudo unless you choose a folder that needs it.
set -eu

# Everything runs from main, called on the last line: a download cut short cannot
# run half a script.
main() {

REPO="nirmal-ilink/icore-cli"
BASE="${ICORE_RELEASES_URL:-https://github.com/$REPO/releases}"
BASE="${BASE%/}"
# Downloads use https only. Plain http is accepted for a loopback mirror (testing).
case "$BASE" in
  https://*) PROTO='=https' ;;
  http://127.0.0.1|http://127.0.0.1[:/]*|http://localhost|http://localhost[:/]*) PROTO='=http,https' ;;
  *) printf 'icore install: ICORE_RELEASES_URL must use https\n' >&2; exit 1 ;;
esac
VERSION="${ICORE_VERSION:-}"
INSTALL_DIR="${ICORE_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*" >&2; }
fail() { say "icore install: $*"; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || fail "--version needs a value"; VERSION="$2"; shift 2 ;;
    --version=*) VERSION="${1#*=}"; shift ;;
    --dir) [ $# -ge 2 ] || fail "--dir needs a value"; INSTALL_DIR="$2"; shift 2 ;;
    --dir=*) INSTALL_DIR="${1#*=}"; shift ;;
    -h|--help) sed -n '2,15p' "$0" 2>/dev/null || true; exit 0 ;;
    *) fail "unknown option: $1" ;;
  esac
done

# --- platform --------------------------------------------------------------
case "$(uname -s)" in
  Darwin) OS=darwin ;;
  Linux) OS=linux ;;
  *) fail "unsupported OS $(uname -s); on Windows use: irm https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.ps1 | iex" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  arm64|aarch64) ARCH=arm64 ;;
  *) fail "unsupported CPU $(uname -m)" ;;
esac
# An x86_64 shell under Rosetta on Apple silicon should still get the native build.
if [ "$OS" = darwin ] && [ "$ARCH" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
  ARCH=arm64
fi

# --- tools -----------------------------------------------------------------
if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --proto "$PROTO" --proto-redir "$PROTO" --retry 3 -o "$2" "$1"; }
  latest_url() { curl -fsSIL --proto "$PROTO" --proto-redir "$PROTO" -o /dev/null -w '%{url_effective}' "$BASE/latest"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q --https-only -O "$2" "$1"; }
  latest_url() { wget -q -S --spider "$BASE/latest" 2>&1 | sed -n 's/^ *[Ll]ocation: *//p' | tail -n 1 | tr -d '\r'; }
else
  fail "needs curl or wget"
fi
if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "needs sha256sum or shasum to verify the download"
fi

# --- version ---------------------------------------------------------------
if [ -z "$VERSION" ]; then
  url="$(latest_url)" || fail "could not look up the latest release at $BASE/latest"
  VERSION="${url##*/}"
fi
case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' || fail "invalid version '$VERSION'"
NUM="${VERSION#v}"
ASSET="icore_${NUM}_${OS}_${ARCH}.tar.gz"

# --- download and verify ---------------------------------------------------
TMP="$(mktemp -d 2>/dev/null || mktemp -d -t icore)"
trap 'rm -rf "$TMP"' EXIT INT TERM
say "Downloading icore $VERSION for ${OS}/${ARCH}..."
fetch "$BASE/download/$VERSION/checksums.txt" "$TMP/checksums.txt" || fail "could not download checksums.txt for $VERSION (does that release exist?)"
fetch "$BASE/download/$VERSION/$ASSET" "$TMP/$ASSET" || fail "could not download $ASSET"

want="$(awk -v a="$ASSET" '{ f=$2; sub(/^\*/, "", f); if (f == a) print $1 }' "$TMP/checksums.txt")"
[ -n "$want" ] || fail "checksums.txt has no entry for $ASSET"
got="$(sha256 "$TMP/$ASSET")"
[ "$want" = "$got" ] || fail "checksum mismatch for $ASSET (expected $want, got $got); nothing was installed"
say "Checksum verified (sha256 $got)."

# With cosign on PATH the signature is required: a missing bundle is a failure, not a skip.
if command -v cosign >/dev/null 2>&1 && [ "${ICORE_SKIP_SIGNATURE:-0}" != 1 ]; then
  fetch "$BASE/download/$VERSION/checksums.txt.sigstore.json" "$TMP/checksums.txt.sigstore.json" \
    || fail "the release has no signature bundle; nothing was installed"
  cosign verify-blob "$TMP/checksums.txt" \
    --bundle "$TMP/checksums.txt.sigstore.json" \
    --certificate-identity-regexp "^https://github.com/$REPO/\.github/workflows/release\.yml@refs/tags/v" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com >/dev/null 2>&1 \
    || fail "signature verification of checksums.txt failed; nothing was installed"
  say "Signature verified (cosign, Sigstore)."
elif command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1 && [ "${ICORE_SKIP_SIGNATURE:-0}" != 1 ]; then
  gh attestation verify "$TMP/$ASSET" --repo "$REPO" >/dev/null 2>&1     || fail "build provenance verification of $ASSET failed; nothing was installed"
  say "Provenance verified (gh attestation, Sigstore)."
else
  say "Note: neither cosign nor a signed-in gh was found, so only the checksum was checked:"
  say "this trusts GitHub's TLS. icore upgrade always verifies signatures."
fi

# --- install atomically ----------------------------------------------------
tar -xzf "$TMP/$ASSET" -C "$TMP" icore || fail "could not extract icore from $ASSET"
mkdir -p "$INSTALL_DIR" || fail "cannot create $INSTALL_DIR"
[ -w "$INSTALL_DIR" ] || fail "$INSTALL_DIR is not writable; choose another folder with --dir"
cp "$TMP/icore" "$INSTALL_DIR/.icore.new.$$"
chmod 755 "$INSTALL_DIR/.icore.new.$$"
mv -f "$INSTALL_DIR/.icore.new.$$" "$INSTALL_DIR/icore"

say "Installed icore $VERSION to $INSTALL_DIR/icore"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) say ""
     say "$INSTALL_DIR is not on your PATH. Add it, for example:"
     say "  echo 'export PATH=\"$INSTALL_DIR:\$PATH\"' >> ~/.profile" ;;
esac
"$INSTALL_DIR/icore" version >&2 || true
say ""
say "Next: icore init"
}

main "$@"
