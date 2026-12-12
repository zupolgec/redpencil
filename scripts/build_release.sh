#!/bin/sh
# Builds the release assets of redpencil into OUT (default dist/release):
# redpencil_<os>_<arch>.tar.gz (.zip on Windows) with the binary, README and
# LICENSE, the extension zip, and SHA256SUMS of all of them.
# Usage: scripts/build_release.sh <version> [out dir]
set -eu

main() {
	version=${1:?usage: scripts/build_release.sh <version> [out dir]}
	root=$(cd "$(dirname "$0")/.." && pwd)
	out=${2:-$root/dist/release}
	case $out in /*) ;; *) out=$(pwd)/$out ;; esac

	manifest=$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' "$root/extension/manifest.json" | head -n 1)
	hostv=$(sed -n 's/^var version = "\([^"]*\)".*/\1/p' "$root/host/host.go")
	if [ "$version" != "$manifest" ] || [ "$version" != "$hostv" ]; then
		echo "error: version $version, but extension/manifest.json says $manifest and host/host.go says $hostv" >&2
		exit 1
	fi

	rm -rf "$out"
	mkdir -p "$out"
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT INT TERM

	for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/amd64 windows/arm64; do
		os=${target%/*}
		arch=${target#*/}
		name=redpencil_${os}_${arch}
		dir=$work/$name
		mkdir -p "$dir"
		exe=redpencil
		[ "$os" = windows ] && exe=redpencil.exe
		(cd "$root/host" && GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath \
			-ldflags "-s -w -X main.version=$version" -o "$dir/$exe" .)
		cp "$root/README.md" "$root/LICENSE" "$dir/"
		if [ "$os" = windows ]; then
			(cd "$dir" && zip -q -X "$out/$name.zip" "$exe" README.md LICENSE)
		else
			(cd "$dir" && tar -czf "$out/$name.tar.gz" "$exe" README.md LICENSE)
		fi
		echo "$out/$name"
	done

	python3 -I "$root/scripts/build_extension.py" "$out"

	(cd "$out" && if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -- * >SHA256SUMS
	else
		shasum -a 256 -- * >SHA256SUMS
	fi)
	echo "$out/SHA256SUMS"
}

main "$@"
