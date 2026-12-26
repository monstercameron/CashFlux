#!/usr/bin/env sh
set -eu

# Example backend release helper. Run from the repository root.
# The output is deterministic for a fixed source tree, Go toolchain, GOOS/GOARCH,
# and dependency cache. Signing and upload remain operator-controlled.

version="${CASHFLUX_RELEASE_VERSION:-$(git rev-parse --short=12 HEAD)}"
out_dir="${CASHFLUX_RELEASE_OUT_DIR:-dist/server}"
goos="${GOOS:-linux}"
goarch="${GOARCH:-amd64}"

mkdir -p "$out_dir"

# Build the primary web app served from web/. Its compiled .wasm is git-ignored,
# so a fresh checkout has none — this step is what makes a release bundle
# actually contain it, along with the Go wasm runtime glue (wasm_exec.js).
if [ -f "$(go env GOROOT)/lib/wasm/wasm_exec.js" ]; then
  wasm_exec="$(go env GOROOT)/lib/wasm/wasm_exec.js"   # Go 1.24+
else
  wasm_exec="$(go env GOROOT)/misc/wasm/wasm_exec.js"  # older layout
fi
mkdir -p web/bin
env -u GOOS -u GOARCH go run ./tools/stampbuild -out web/build.json -ldflags-out web/bin/ldflags.txt
app_ldflags="-s -w -buildid= $(cat web/bin/ldflags.txt)"
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build \
  -trimpath \
  -ldflags="$app_ldflags" \
  -o web/bin/main.wasm \
  ./cmd/cashflux-web
cp "$wasm_exec" web/wasm_exec.js

artifact="$out_dir/cashflux-server_${version}_${goos}_${goarch}"
sbom="$artifact.cdx.json"
checksums="$out_dir/SHA256SUMS"

GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 go build \
  -trimpath \
  -buildvcs=true \
  -ldflags="-s -w -buildid=" \
  -o "$artifact" \
  ./cmd/cashflux-server

sha256sum "$artifact" > "$checksums"

go run github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@latest app \
  -json \
  -output "$sbom" \
  -main ./cmd/cashflux-server

cosign sign-blob --yes --output-signature "$artifact.sig" "$artifact"
cosign sign-blob --yes --output-signature "$sbom.sig" "$sbom"

echo "wrote $artifact"
echo "wrote $sbom"
echo "wrote $checksums"
