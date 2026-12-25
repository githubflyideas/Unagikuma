#!/bin/sh
# Builds release archives for every supported platform into dist/:
#   unagikuma-<version>-<os>-<arch>.tar.gz (.zip for Windows) and SHA256SUMS.
# Usage: scripts/dist.sh <version>
set -eu
cd "$(dirname "$0")/.."
version=${1:?usage: scripts/dist.sh <version>}
platforms="linux/amd64 linux/arm64 linux/arm linux/386 linux/riscv64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64 freebsd/amd64"

rm -rf dist
mkdir -p dist/stage
scripts/licenses.sh >dist/THIRD_PARTY_LICENSES.txt

for p in $platforms; do
	os=${p%/*}
	arch=${p#*/}
	name="unagikuma-$version-$os-$arch"
	dir="dist/stage/$name"
	exe=unagikuma
	[ "$os" = windows ] && exe=unagikuma.exe
	echo "building $p"
	mkdir -p "$dir"
	# Windows uses the GUI subsystem: double-clicking opens no console
	# window and the server runs behind a tray icon. Started from a
	# terminal it attaches to that console and is the CLI as before.
	ldflags="-s -w -X main.version=$version"
	[ "$os" = windows ] && ldflags="$ldflags -H=windowsgui"
	# Pin the amd64 baseline explicitly: the archives must run on any
	# x86-64 machine, whatever GOAMD64 the build environment carries.
	if [ "$arch" = amd64 ]; then
		GOAMD64=v1
		export GOAMD64
	else
		unset GOAMD64
	fi
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOARM=7 go build -trimpath \
		-ldflags "$ldflags" -o "$dir/$exe" ./cmd/unagikuma
	# With MACOS_SIGN=1 (the release workflow sets it when the Apple
	# secrets exist) the darwin binaries are signed with a Developer ID
	# and notarized before they are archived. Otherwise they ship as the
	# Go linker leaves them: arm64 ad-hoc signed, amd64 unsigned. Signing
	# adds a timestamped signature, so a signed binary is no longer
	# byte-for-byte reproducible from the source alone.
	if [ "$os" = darwin ] && [ "${MACOS_SIGN:-0}" = 1 ]; then
		scripts/macos-sign.sh "$dir/$exe"
	fi
	cp LICENSE README*.md dist/THIRD_PARTY_LICENSES.txt "$dir/"
	mkdir -p "$dir/docs/spec" && cp docs/manual.md docs/value-types.md "$dir/docs/" && cp docs/spec/monitors-conf.md "$dir/docs/spec/" && cp internal/server/openapi.json "$dir/docs/"
	if [ "$os" = windows ]; then
		(cd dist/stage && zip -qr "../$name.zip" "$name")
	else
		tar -C dist/stage -czf "dist/$name.tar.gz" "$name"
	fi
done

rm -rf dist/stage dist/THIRD_PARTY_LICENSES.txt
(cd dist && sha256sum unagikuma-* >SHA256SUMS)
ls -l dist
