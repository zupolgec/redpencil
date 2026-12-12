#!/bin/sh
# Installs redpencil, the helper of the redpencil Chrome extension, and
# connects it to your browsers. No sudo needed.
#
#   curl -fsSL https://raw.githubusercontent.com/zupolgec/redpencil/main/install.sh | sh
#
# Or download it, read it, then run it: sh install.sh [--prefix DIR]
#
# Options and environment:
#   --prefix DIR            install into DIR/bin (default: ~/.local/bin)
#   REDPENCIL_INSTALL_DIR   install into this folder
#   REDPENCIL_VERSION       a release (e.g. 0.3.14) instead of the latest
#   REDPENCIL_DOWNLOAD_BASE where releases are (for tests; the checksum is
#                           always verified)
set -eu

REPO_RELEASES="https://github.com/zupolgec/redpencil/releases"

say() { printf '%s\n' "$*" >&2; }
fail() {
	say "error: $*"
	exit 1
}

has() { command -v "$1" >/dev/null 2>&1; }

# fetch URL FILE: downloads URL into FILE.
fetch() {
	case $1 in
	https://*) proto="--proto =https --tlsv1.2" ;;
	*) proto="" ;; # a local test server
	esac
	if has curl; then
		# shellcheck disable=SC2086
		curl $proto -fsSL -o "$2" "$1"
	else
		wget -q -O "$2" "$1"
	fi
}

# latest_tag prints the tag the releases/latest page redirects to.
latest_tag() {
	if has curl; then
		url=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$BASE/latest")
	else
		url=$(wget -q -O /dev/null --server-response "$BASE/latest" 2>&1 |
			sed -n 's/^ *[Ll]ocation: *//p' | tail -n 1 | tr -d '\r')
	fi
	case $url in
	*/releases/tag/* | */tag/*) printf '%s\n' "${url##*/tag/}" ;;
	*) return 1 ;;
	esac
}

sha256() {
	if has sha256sum; then
		sha256sum "$1" | awk '{print $1}'
	elif has shasum; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		fail "neither sha256sum nor shasum found: install one and run this again"
	fi
}

main() {
	install_dir=${REDPENCIL_INSTALL_DIR:-$HOME/.local/bin}
	while [ $# -gt 0 ]; do
		case $1 in
		--prefix)
			[ $# -ge 2 ] || fail "--prefix needs a folder: sh install.sh --prefix ~/.local"
			install_dir=$2/bin
			shift 2
			;;
		--prefix=*)
			install_dir=${1#--prefix=}/bin
			shift
			;;
		-h | --help)
			sed -n '2,14p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//'
			exit 0
			;;
		*) fail "unknown option $1 (valid: --prefix DIR)" ;;
		esac
	done

	BASE=${REDPENCIL_DOWNLOAD_BASE:-$REPO_RELEASES}
	has curl || has wget || fail "curl or wget is needed"
	has tar || fail "tar is needed"

	os=$(uname -s)
	case $os in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	MINGW* | MSYS* | CYGWIN* | Windows_NT)
		fail "on Windows use PowerShell: irm https://raw.githubusercontent.com/zupolgec/redpencil/main/install.ps1 | iex"
		;;
	*) fail "redpencil has no build for $os (macOS, Linux and Windows only)" ;;
	esac
	arch=$(uname -m)
	case $arch in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "redpencil has no build for $arch (amd64 and arm64 only)" ;;
	esac
	# a shell under Rosetta reports x86_64 on an Apple Silicon Mac
	if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
		arch=arm64
	fi

	if [ -n "${REDPENCIL_VERSION:-}" ]; then
		tag=v${REDPENCIL_VERSION#v}
	else
		tag=$(latest_tag) || fail "can't find the latest release at $BASE/latest (set REDPENCIL_VERSION to pick one)"
	fi
	asset=redpencil_${os}_${arch}.tar.gz

	tmp=$(mktemp -d)
	part=""
	trap 'rm -rf "$tmp" ${part:+"$part"}' EXIT INT TERM
	say "Downloading redpencil ${tag#v} for $os/$arch"
	fetch "$BASE/download/$tag/$asset" "$tmp/$asset" || fail "can't download $BASE/download/$tag/$asset: is $tag a release?"
	fetch "$BASE/download/$tag/SHA256SUMS" "$tmp/SHA256SUMS" || fail "can't download the checksums of $tag"
	want=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")
	[ -n "$want" ] || fail "$asset is not in the checksums of $tag"
	got=$(sha256 "$tmp/$asset")
	[ "$got" = "$want" ] || fail "checksum mismatch for $asset (expected $want, got $got): not installed"

	mkdir -p "$tmp/x"
	tar -xzf "$tmp/$asset" -C "$tmp/x" redpencil || fail "$asset has no redpencil in it"
	mkdir -p "$install_dir"
	dest=$install_dir/redpencil
	part=$(mktemp "$install_dir/.redpencil.XXXXXX")
	cp "$tmp/x/redpencil" "$part"
	chmod 755 "$part"
	mv -f "$part" "$dest"
	part=""
	say "Installed $dest ($("$dest" --version))"

	"$dest" install >&2 || say "warning: connecting to the browsers failed: run '$dest install' once a Chrome-family browser has been opened"

	case ":$PATH:" in
	*":$install_dir:"*) ;;
	*)
		say ""
		say "$install_dir is not in your PATH. Add it, e.g.:"
		say "  echo 'export PATH=\"$install_dir:\$PATH\"' >> ~/.profile"
		;;
	esac
	say ""
	say "Next: install the redpencil extension from the Chrome Web Store, then click its icon on a page."
}

main "$@"
