#!/bin/sh
# Prints the Homebrew formula for a release, from the template next to this
# script and the release's SHA256SUMS.
# Usage: packaging/homebrew/render.sh <version> <SHA256SUMS>
set -eu

main() {
	version=${1:?usage: render.sh <version> <SHA256SUMS>}
	sums=${2:?usage: render.sh <version> <SHA256SUMS>}
	script="s/@@VERSION@@/$version/g"
	for t in darwin_arm64 darwin_amd64 linux_arm64 linux_amd64; do
		sum=$(awk -v f="redpencil_$t.tar.gz" '$2 == f || $2 == "*" f { print $1 }' "$sums")
		if [ -z "$sum" ]; then
			echo "error: no checksum for redpencil_$t.tar.gz in $sums" >&2
			exit 1
		fi
		script="$script;s/@@SHA256_$t@@/$sum/g"
	done
	sed "$script" "$(dirname "$0")/redpencil.rb"
}

main "$@"
