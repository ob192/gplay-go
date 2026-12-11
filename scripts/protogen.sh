#!/usr/bin/env bash
# Regenerates internal/pb from proto/ using the pinned tools in ./.tools.
# Run scripts/install-tools.sh first.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tools="$root/.tools/bin"
module="$(cd "$root" && GOTOOLCHAIN=local go list -m)"

for tool in protoc protoc-gen-go; do
  [[ -x "$tools/$tool" ]] || { echo "missing $tools/$tool; run scripts/install-tools.sh" >&2; exit 1; }
done

# The upstream .proto has no go_package option and must stay byte-identical,
# so the Go import path is given here with an M mapping.
PATH="$tools:$PATH" protoc \
  --proto_path="$root/proto" \
  --go_out="$root/internal/pb" \
  --go_opt=paths=source_relative \
  --go_opt="MGooglePlay.proto=${module}/internal/pb;pb" \
  GooglePlay.proto
