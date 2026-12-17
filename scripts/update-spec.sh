#!/usr/bin/env bash
# scripts/update-spec.sh
#
# Download Apple's App Store Connect OpenAPI spec, verify the SHA256,
# and copy the JSON payload into internal/cmd/gen-asc/spec/.
#
# Usage:
#   scripts/update-spec.sh              # download, extract, verify
#   scripts/update-spec.sh --url=URL    # override the download URL
#
# After running, manually update the constants in
# internal/cmd/gen-asc/spec/version.go so SpecSHA256 matches what the
# script prints.
set -euo pipefail

DEFAULT_URL="https://developer.apple.com/sample-code/app-store-connect/app-store-connect-openapi-specification.zip"
URL="${1:-$DEFAULT_URL}"
URL="${URL#--url=}"

DEST_DIR="internal/cmd/gen-asc/spec"
DEST_FILE="$DEST_DIR/app_store_connect_api_openapi.json"

if [[ ! -d internal/cmd/gen-asc ]]; then
  echo "Run from repo root (internal/cmd/gen-asc directory not found)." >&2
  exit 1
fi

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

echo "Downloading: $URL"
curl -fsSL -o "$WORK_DIR/download" "$URL"

# Detect payload: ZIP archive (PK\x03\x04) or raw JSON (starts with '{' after optional whitespace).
PAYLOAD_KIND="$(python3 - "$WORK_DIR/download" <<'PY'
import sys
with open(sys.argv[1], "rb") as f:
    head = f.read(256)
if head.startswith(b"PK"):
    print("zip")
elif head.lstrip().startswith(b"{"):
    print("json")
else:
    print("unknown")
PY
)"

if [[ "$PAYLOAD_KIND" == "zip" ]]; then
  echo "Payload is a ZIP; extracting..."
  mkdir -p "$WORK_DIR/extract"
  unzip -q "$WORK_DIR/download" -d "$WORK_DIR/extract"
  # Pick the LARGEST .json file outside __MACOSX/. macOS-zipped archives
  # contain a tiny resource-fork sidecar (e.g. __MACOSX/._spec.json) that
  # would otherwise be selected first by find -name '*.json'.
  JSON_PATH="$(python3 - "$WORK_DIR/extract" <<'PY'
import os, sys
root = sys.argv[1]
best_path, best_size = "", 0
for dirpath, dirnames, filenames in os.walk(root):
    dirnames[:] = [d for d in dirnames if d != "__MACOSX"]
    for fn in filenames:
        if fn.endswith(".json") and not fn.startswith("._"):
            full = os.path.join(dirpath, fn)
            if os.path.islink(full) or not os.path.isfile(full):
                continue
            sz = os.path.getsize(full)
            if sz > best_size:
                best_size, best_path = sz, full
print(best_path)
PY
)"
  if [[ -z "$JSON_PATH" || ! -f "$JSON_PATH" ]]; then
    echo "ERROR: no usable .json file inside the ZIP" >&2
    echo "ZIP contents:" >&2
    unzip -l "$WORK_DIR/download" >&2
    exit 1
  fi
  echo "Selected: $JSON_PATH"
elif [[ "$PAYLOAD_KIND" == "json" ]]; then
  echo "Payload is raw JSON."
  JSON_PATH="$WORK_DIR/download"
else
  echo "ERROR: unknown payload format" >&2
  echo "First 200 bytes:" >&2
  head -c 200 "$WORK_DIR/download" >&2
  exit 1
fi

python3 - "$JSON_PATH" <<'PY'
import json, sys
with open(sys.argv[1], "rb") as f:
    doc = json.load(f)
if not isinstance(doc, dict) or not doc.get("openapi") or not isinstance(doc.get("paths"), dict) or not doc["paths"]:
    sys.exit("ERROR: downloaded JSON is not a valid non-empty OpenAPI specification")
PY

SHA="$(shasum -a 256 "$JSON_PATH" | awk '{print $1}')"
BYTES="$(wc -c < "$JSON_PATH" | tr -d ' ')"

mkdir -p "$DEST_DIR"
cp "$JSON_PATH" "$DEST_FILE"

echo
echo "Vendor file:  $DEST_FILE"
echo "Size (bytes): $BYTES"
echo "SHA256:       $SHA"
echo
echo "Next: paste the SHA256 into internal/cmd/gen-asc/spec/version.go"
