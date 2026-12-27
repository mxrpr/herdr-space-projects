#!/bin/sh
# Herdr runs this to install the plugin. It builds herdr-projects with Go when it can, else it downloads the
# ready-built program of this version from GitHub Releases and checks its SHA-256 before installing it.
set -eu
cd "$(dirname "$0")"

if command -v go >/dev/null 2>&1; then
	if go build -trimpath -ldflags="-s -w" -o herdr-projects .; then
		exit 0
	fi
	echo "build.sh: go build failed, downloading the ready-built program instead" >&2
else
	echo "build.sh: Go not found, downloading the ready-built program" >&2
fi

fail() {
	echo "build.sh: $*" >&2
	exit 1
}

version=$(sed -n 's/^version = "\(.*\)"$/\1/p' herdr-plugin.toml | head -n 1)
case $version in
'' | *[!0-9A-Za-z.-]*) fail "no valid version in herdr-plugin.toml" ;;
esac
case $(uname -s) in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "no ready-built program for $(uname -s); install Go 1.25 or later and install the plugin again" ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "no ready-built program for $(uname -m); install Go 1.25 or later and install the plugin again" ;;
esac
asset="herdr-projects_${os}_${arch}"
url="https://github.com/mxrpr/herdr-mxr-project-plugin/releases/download/v$version"

# The names match /herdr-projects.* in .gitignore.
bin="herdr-projects.download.$$"
sums="herdr-projects.checksums.$$"
trap 'rm -f "$bin" "$sums"' EXIT
trap 'exit 1' HUP INT TERM

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl --proto =https --proto-redir =https -fsSL --connect-timeout 20 --max-time 300 --retry 2 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -T 30 -O "$2" "$1"
	else
		fail "neither curl nor wget found; install one of them, or Go 1.25 or later"
	fi
}

fetch "$url/$asset" "$bin" || fail "could not download $url/$asset; check the network and that release v$version exists, or install Go 1.25 or later"
fetch "$url/checksums.txt" "$sums" || fail "could not download $url/checksums.txt; check the network"

expected=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1; exit }' "$sums")
[ -n "$expected" ] || fail "checksums.txt has no entry for $asset"
if command -v sha256sum >/dev/null 2>&1; then
	actual=$(sha256sum "$bin" | cut -d ' ' -f 1)
elif command -v shasum >/dev/null 2>&1; then
	actual=$(shasum -a 256 "$bin" | cut -d ' ' -f 1)
else
	fail "neither sha256sum nor shasum found, so the download cannot be checked; install Go 1.25 or later"
fi
[ "$actual" = "$expected" ] || fail "checksum of $asset does not match checksums.txt; nothing installed, try again"

chmod +x "$bin"
mv -f "$bin" herdr-projects
