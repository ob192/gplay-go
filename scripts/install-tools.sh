#!/usr/bin/env bash
# Installs the pinned code-generation tools into ./.tools (git-ignored).
# Only needed to regenerate internal/pb; building and testing do not need it.
set -euo pipefail

PROTOC_VERSION="37.0"
PROTOC_GEN_GO_VERSION="v1.36.12"

# Published digests from the protocolbuffers/protobuf GitHub release.
declare -A PROTOC_SHA256=(
  [linux-x86_64]="afa8f4004b4c8f446c03359258f6819d57bf061e6a92d5d52b42949a28c6ba88"
)

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tools="$root/.tools"
mkdir -p "$tools/bin"

case "$(uname -s)-$(uname -m)" in
  Linux-x86_64) platform="linux-x86_64" ;;
  *) echo "No pinned protoc digest for $(uname -s)-$(uname -m); add one to ${BASH_SOURCE[0]}" >&2; exit 1 ;;
esac

if [[ "$("$tools/bin/protoc" --version 2>/dev/null || true)" != "libprotoc $PROTOC_VERSION" ]]; then
  zip="protoc-${PROTOC_VERSION}-${platform}.zip"
  tmp="$(mktemp -d)"
  trap 'rm -r -- "$tmp"' EXIT
  curl -fsSL -o "$tmp/$zip" \
    "https://github.com/protocolbuffers/protobuf/releases/download/v${PROTOC_VERSION}/${zip}"
  echo "${PROTOC_SHA256[$platform]}  $tmp/$zip" | sha256sum -c -
  unzip -q -o "$tmp/$zip" -d "$tmp/protoc"
  install -m 0755 "$tmp/protoc/bin/protoc" "$tools/bin/protoc"
fi

GOBIN="$tools/bin" GOTOOLCHAIN=local \
  go install "google.golang.org/protobuf/cmd/protoc-gen-go@${PROTOC_GEN_GO_VERSION}"

"$tools/bin/protoc" --version
"$tools/bin/protoc-gen-go" --version
