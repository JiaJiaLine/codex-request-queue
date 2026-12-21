#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p dist
if [[ -n "$(ls -A dist)" ]]; then
  echo 'Use a clean dist directory to avoid publishing stale files.' >&2
  exit 1
fi
export CGO_ENABLED=0
for os in darwin windows linux; do
  for arch in amd64 arm64; do
    name="codex-request-queue-$os-$arch"
    dir="dist/$name"
    mkdir "$dir"
    exe=codex-request-queue
    if [[ $os == windows ]]; then exe+=.exe; fi
    GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$dir/$exe" .
    cp LICENSE THIRD_PARTY_NOTICES README.md README.zh-CN.md "$dir/"
    if [[ $os == windows ]]; then
      (cd dist && zip -qr "$name.zip" "$name")
    else
      tar -C dist -czf "dist/$name.tar.gz" "$name"
    fi
    unlink "$dir/$exe"
    for file in LICENSE THIRD_PARTY_NOTICES README.md README.zh-CN.md; do unlink "$dir/$file"; done
    rmdir "$dir"
  done
done
(cd dist && shasum -a 256 *.tar.gz *.zip > SHA256SUMS)
