#!/usr/bin/env sh
# Cross-compiles kube for every supported OS/arch into dist/. Pure Go, no cgo.
set -eu
cd "$(dirname "$0")/.."
VERSION="${VERSION:-0.1.0-dev}"
mkdir -p dist
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  ext=""; [ "$os" = windows ] && ext=".exe"
  out="dist/kube-${os}-${arch}${ext}"
  # Windows builds keep their symbol table: stripped, unsigned Go binaries trip antivirus heuristics more often.
  strip="-s -w"; [ "$os" = windows ] && strip=""
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$strip -X main.version=${VERSION}" -o "$out" ./cmd/kube
  echo "built $out"
done
( cd dist && sha256sum kube-* > SHA256SUMS )
