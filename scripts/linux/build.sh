#!/usr/bin/env bash
set -euo pipefail

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
bin="$root/bin"
programs=(crawler gentoken server)
targets=(windows linux)

[[ $# -eq 0 ]] || { echo 'Usage: build.sh' >&2; exit 1; }
command -v go >/dev/null || { echo 'Go is not installed or is not in PATH.' >&2; exit 1; }

# Build all programs outside the existing output directories first.
mkdir -p "$bin"
stage=$(mktemp -d "$bin/.build-XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
cd "$root"

for os in "${targets[@]}"; do
    target_dir="$stage/$os-amd64"
    mkdir -p "$target_dir"

    for program in "${programs[@]}"; do
        name=$program
        [[ $os != windows ]] || name+=.exe

        printf 'Building %s for %s/amd64...\n' "$program" "$os"
        if ! GOOS="$os" GOARCH=amd64 CGO_ENABLED=0 go build \
            -trimpath -o "$target_dir/$name" "./cmd/$program"; then
            printf 'Build failed: %s (%s/amd64).\n' "$program" "$os" >&2
            exit 1
        fi
    done
done

# Replace the old binaries only after all six builds have succeeded.
for os in "${targets[@]}"; do
    mkdir -p "$bin/$os-amd64"
    for program in "${programs[@]}"; do
        name=$program
        [[ $os != windows ]] || name+=.exe
        mv -f -- "$stage/$os-amd64/$name" "$bin/$os-amd64/$name"
    done
done

printf 'Build complete: %s\n' "$bin"
