#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
version="$(go run . --version)"
output="$PWD/dist"
mkdir -p "$output"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
assets=()

for target in darwin/arm64 darwin/amd64 windows/amd64 windows/arm64 linux/amd64 linux/arm64; do
  os="${target%/*}"
  arch="${target#*/}"
  name="image-compare-mcp-v${version}-${os}-${arch}"
  package="$stage/$name"
  mkdir "$package"
  binary="image-compare-mcp"
  if [[ "$os" == "windows" ]]; then
    binary="$binary.exe"
  fi

  GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$package/$binary" .
  cp README.md README.zh-CN.md LICENSE "$package/"
  mkdir -p "$package/docs/images"
  cp docs/images/split-comparison.gif "$package/docs/images/"
  mkdir -p "$package/integrations/dsh"
  cp integrations/dsh/{package.json,cordis.patch.yml,host.js,client.js} "$package/integrations/dsh/"
  if [[ "$os" == "windows" ]]; then
    asset="$name.zip"
    (cd "$stage" && zip -q -r -X "$asset" "$name")
  else
    asset="$name.tar.gz"
    COPYFILE_DISABLE=1 tar -C "$stage" -czf "$stage/$asset" "$name"
  fi
  mv "$stage/$asset" "$output/$asset"
  assets+=("$asset")
  printf '%s\n' "$output/$asset"
done

(cd "$output" && shasum -a 256 "${assets[@]}" > SHA256SUMS)
