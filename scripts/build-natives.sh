#!/usr/bin/env bash
# Cross-compiles tailcraft-helper for every supported platform and copies the
# binaries, checksums, and redistribution notices into run/.
#
# Uses `go` from PATH when it is the pinned version (as in CI via setup-go);
# otherwise downloads and verifies the official toolchain into the isolated build area.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BUILD_ROOT="$ROOT/run"
OUT="$BUILD_ROOT/native-bin"
RES="$BUILD_ROOT/native-resources/assets/tailcraft/native"
GO_VERSION=go1.27.4
mkdir -p "$OUT" "$RES" "$BUILD_ROOT/tmp"

export CGO_ENABLED=0
export GOTOOLCHAIN=local
export LC_ALL=C

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

GO=go
if ! command -v go >/dev/null 2>&1 || [[ $(go env GOVERSION) != "$GO_VERSION" ]]; then
  host_os=$(uname -s | tr '[:upper:]' '[:lower:]')
  host_arch=$(uname -m)
  case "$host_arch" in
    x86_64|amd64) host_arch=amd64 ;;
    arm64|aarch64) host_arch=arm64 ;;
    *) echo "unsupported build host architecture: $host_arch" >&2; exit 1 ;;
  esac
  [[ "$host_os" == darwin || "$host_os" == linux ]] || { echo "unsupported build host OS: $host_os" >&2; exit 1; }
  toolchain="$BUILD_ROOT/toolchains/$GO_VERSION"
  if [[ ! -x "$toolchain/bin/go" ]]; then
    file="$GO_VERSION.$host_os-$host_arch.tar.gz"
    want=$(curl --retry 3 -fsSL 'https://go.dev/dl/?mode=json&include=all' |
      jq -r --arg f "$file" '.[].files[] | select(.filename == $f) | .sha256')
    [[ -n "$want" ]] || { echo "no published checksum for $file" >&2; exit 1; }
    archive="$BUILD_ROOT/tmp/$file"
    curl --retry 3 -fsSL "https://go.dev/dl/$file" -o "$archive"
    [[ $(sha256 "$archive") == "$want" ]] || { echo "checksum mismatch for $file (preserved at $archive)" >&2; exit 1; }
    mkdir -p "$toolchain"
    tar -xzf "$archive" -C "$toolchain" --strip-components=1
  fi
  GO="$toolchain/bin/go"
fi
[[ $("$GO" env GOVERSION) == "$GO_VERSION" ]] || { echo "Go version mismatch: want $GO_VERSION" >&2; exit 1; }

# tailcat ships the build tags that omit every Tailscale feature it does not
# need. Tailcraft only uses host/join, so also drop SSH (and its c2n/dbus
# dependencies), which no helper path reaches. Read tailcat's list from the
# resolved module so it stays aligned across tailcat upgrades.
TAILCAT_DIR=$(cd "$ROOT/helper" && "$GO" list -m -f '{{.Dir}}' github.com/tailscale/tailcat)
[[ -f "$TAILCAT_DIR/build-tags.txt" ]] || { echo "tailcat build-tags.txt missing" >&2; exit 1; }
TAGS="$(cat "$TAILCAT_DIR/build-tags.txt"),ts_omit_ssh,ts_omit_c2n,ts_omit_dbus"
LDFLAGS='-s -w -buildid='

targets=(windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64)
for target in "${targets[@]}"; do
  os=${target%/*}
  arch=${target#*/}
  dir="$os-$arch"
  name=tailcraft-helper
  [[ "$os" == windows ]] && name=tailcraft-helper.exe
  mkdir -p "$OUT/$dir" "$RES/$dir"
  (cd "$ROOT/helper" && GOOS="$os" GOARCH="$arch" "$GO" build -buildvcs=false -tags="$TAGS" -trimpath -ldflags="$LDFLAGS" -o "$OUT/$dir/$name" ./cmd/tailcraft-helper)
  cp "$OUT/$dir/$name" "$RES/$dir/$name"
done

# checksums.json maps "<os>-<arch>/<binary>" to its SHA-256.
{
  echo "{"
  first=1
  for p in $(cd "$RES" && ls -d */tailcraft-helper* | sort); do
    [[ $first == 1 ]] || echo ","
    printf '  "%s": "%s"' "$p" "$(sha256 "$RES/$p")"
    first=0
  done
  echo
  echo "}"
} > "$RES/checksums.json"

# Include the license and notice files from the Go toolchain and every linked module.
# Look along package paths too: some packages carry separate third-party licenses.
GOROOT=$("$GO" env GOROOT)
modcache=$("$GO" env GOMODCACHE)
mkdir -p "$BUILD_ROOT/native-resources/META-INF"
{
  for target in "${targets[@]}"; do
    (cd "$ROOT/helper" && GOOS="${target%/*}" GOARCH="${target#*/}" "$GO" list \
      -deps -tags="$TAGS" -f '{{ $pkg := .Dir }}{{with .Module}}{{if not .Main}}{{.Dir}}{{"\t"}}{{$pkg}}{{end}}{{end}}' ./cmd/tailcraft-helper)
  done
} | awk 'NF' | sort -u | (
  printf '%s\n' "$GOROOT/LICENSE" "$GOROOT/PATENTS"
  find "$GOROOT/src/vendor" -type f \( -name LICENSE -o -name PATENTS \)
  while IFS=$'\t' read -r module dir; do
    while :; do
      find "$dir" -maxdepth 1 -type f \( -iname 'license*' -o -iname 'notice*' -o -iname 'copying*' -o -name PATENTS \) ! -name '*.go'
      [[ "$dir" != "$module" ]] || break
      dir=${dir%/*}
    done
  done
) | sort -u | while IFS= read -r file; do
  label=${file#"$modcache/"}
  [[ "$label" != "$file" ]] || label="$GO_VERSION/${file#"$GOROOT/"}"
  printf '\n===== %s =====\n\n' "$label"
  cat "$file"
done > "$BUILD_ROOT/native-resources/META-INF/TAILCRAFT-NOTICES.txt"
