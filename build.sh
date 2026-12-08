#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

OUTPUT="${OUTPUT:-dist/sub2api-codex-candy-eval.s2plugin}"
KEY_ID="${KEY_ID:-sub2api-codex-candy-eval-v1}"
KEY_PREFIX="${KEY_PREFIX:-build/keys/publisher}"
HOST_VERSION="${HOST_VERSION:-0.2.27}"
TARGETS=("linux-amd64" "linux-arm64" "darwin-arm64" "darwin-amd64" "windows-amd64")

echo "==> Running checks and unit tests..."
node --check ui/assets/bridge-v1.js
node --check ui/assets/app.js
go vet ./...
go test ./... -count=1

mkdir -p build/tools build/keys dist/bin
go build -o build/tools/s2plugin github.com/feeeei/sub2api-plugin-framework/cmd/s2plugin

if [[ ! -f "${KEY_PREFIX}.private" ]]; then
  echo "==> Generating Ed25519 publisher keypair..."
  ./build/tools/s2plugin keygen -out "${KEY_PREFIX}"
fi

RUNTIME_ARGS=()
for target in "${TARGETS[@]}"; do
  goos="${target%-*}"
  goarch="${target#*-}"
  ext=""
  [[ "${goos}" == "windows" ]] && ext=".exe"
  bin_path="dist/bin/${target}/plugin${ext}"
  echo "==> Cross-compiling runtime ${target} -> ${bin_path}"
  CGO_ENABLED=0 GOOS="${goos}" GOARCH="${goarch}" go build -trimpath -ldflags "-s -w" -o "${bin_path}" ./cmd/plugin
  RUNTIME_ARGS+=("-runtime" "${target}=${bin_path}")
done

echo "==> Bundling UI into single-file HTML..."
go run ./cmd/bundleui -src ui -out build/ui-dist

echo "==> Packing signed .s2plugin bundle -> ${OUTPUT}"
./build/tools/s2plugin pack \
  -manifest manifest.source.json \
  -ui build/ui-dist \
  -signing-key "${KEY_PREFIX}.private" \
  -key-id "${KEY_ID}" \
  -output "${OUTPUT}" \
  "${RUNTIME_ARGS[@]}"

PUB_KEY="$(tr -d '\r\n ' < "${KEY_PREFIX}.public")"
HOST_PLATFORM="$(go env GOOS)-$(go env GOARCH)"

echo "==> Verifying package..."
./build/tools/s2plugin verify \
  -trusted "${KEY_ID}=${PUB_KEY}" \
  -host-version "${HOST_VERSION}" \
  -platform "${HOST_PLATFORM}" \
  "${OUTPUT}"

./build/tools/s2plugin pack \
  -manifest manifest.source.json \
  -ui build/ui-dist \
  -output "dist/sub2api-codex-candy-eval-unsigned.s2plugin" \
  "${RUNTIME_ARGS[@]}"

echo "Done! Public key (${KEY_ID}): ${PUB_KEY}"
