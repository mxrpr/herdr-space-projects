#!/bin/sh
# Installs or updates the Projects mod of the Herdr desktop app (herdr-app):
#   curl -fsSL https://raw.githubusercontent.com/mxrpr/herdr-mxr-project-plugin/main/app/install.sh | sh
# Run as `sh app/install.sh` in a clone, it installs the clone's version. It checks the mod with `herdr-app check`
# and decides everything before it changes anything. On the first install it copies the layout main to a new layout
# projects with the mod in place of the Spaces list. It never changes any other layout or shared.json.
# All code is in functions and main runs on the last line, so a script cut off in the download does nothing.
set -eu

tarball=https://codeload.github.com/mxrpr/herdr-mxr-project-plugin/tar.gz/refs/heads/main
first='// Projects: spaces grouped into named projects' # first line of our main.js
spaces='"mod":\s*"sheet-side",\s*"props":\s*\{\s*"part":\s*"spaces"\s*\}' # perl regex
ours='"mod":[[:space:]]*"projects"'

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

# source_dir prints the mod folder: the one beside this script in a clone, else one downloaded to $tmp. Through a pipe
# $0 is the shell's name, so the current folder is never used.
source_dir() {
	case /$0 in
	*/install.sh)
		dir=$(dirname "$0")/mods/projects
		if [ -f "$dir/main.js" ]; then
			echo "$dir"
			return
		fi
		;;
	esac
	# A file, not a pipe into tar, so a failed download is seen.
	curl --proto =https --proto-redir =https -fsSL --connect-timeout 20 --max-time 300 --retry 2 \
		-o "$tmp/main.tar.gz" "$tarball" || fail "could not download $tarball; check the network"
	mkdir "$tmp/src"
	tar -xzf "$tmp/main.tar.gz" -C "$tmp/src" || fail "could not unpack $tarball"
	set -- "$tmp"/src/*/app/mods/projects
	[ -f "$1/main.js" ] || fail "$tarball has no app/mods/projects"
	echo "$1"
}

# has_spaces tells if the layout file $1 has the sheet-side Spaces block.
has_spaces() {
	SPACES=$spaces perl -0777 -e '$_ = <STDIN> // ""; exit(/$ENV{SPACES}/ ? 0 : 1)' <"$1"
}

# need_layout sets new if no layout has the mod yet, after checking that one can be made; it stops if not.
need_layout() {
	new=
	if grep -qE "$ours" "$home"/layouts/*.json 2>/dev/null; then
		return
	fi
	command -v perl >/dev/null 2>&1 || fail "perl not found; install it and run this again"
	layout=$home/layouts/projects.json
	if [ -e "$layout" ] || [ -L "$layout" ]; then
		fail "$layout exists without the Projects mod; nothing changed. Put the mod in it (see README.md) or delete it, then run this again"
	fi
	main=$home/layouts/main.json
	has_spaces "$main" 2>/dev/null ||
		fail "$main has no Spaces block; this app version has another layout, see README.md. Nothing changed"
	"$app" status >/dev/null 2>&1 || fail "the Herdr desktop app is closed; open it and run this again. Nothing changed"
	new=1
}

# make_layout copies main to projects, which also shows it, and puts the mod in place of the Spaces block.
make_layout() {
	out=$("$app" do layout.clone '{"name":"main","as":"projects"}' 2>&1) || fail "could not copy the layout main: $out"
	# The app may write the file a moment after the command returns.
	n=0
	until [ -s "$layout" ]; do
		[ $n -lt 5 ] || fail "the app made no $layout"
		sleep 1
		n=$((n + 1))
	done
	if ! SPACES=$spaces perl -0777 -e '$_ = <STDIN> // ""; s/$ENV{SPACES}/"mod": "projects"/ or exit 1; print' \
		<"$layout" >"$layout.tmp" || ! mv -f "$layout.tmp" "$layout"; then
		rm -f "$layout.tmp"
		fail "could not put the mod in $layout; delete that file and run this again"
	fi
}

main() {
	home=${HERDR_APP_HOME:-$HOME/.config/herdr-app}
	[ -d "$home" ] || fail "$home not found; open the Herdr desktop app once first"
	app=$(command -v herdr-app) || app=$HOME/.local/bin/herdr-app
	[ -x "$app" ] || fail "herdr-app not found; install the Herdr desktop app first"

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM

	src=$(source_dir)
	# check writes gpui-kit.d.ts and jsconfig.json into the folder: only mod.json and *.js are installed.
	mkdir "$tmp/projects"
	cp "$src/mod.json" "$src"/*.js "$tmp/projects/"
	out=$("$app" check "$tmp/projects" 2>&1) || fail "the mod does not load, nothing changed: $out"

	dest=$home/mods/projects
	if [ -e "$dest" ]; then
		line=$(head -n 1 "$dest/main.js" 2>/dev/null) || line=
		case $line in
		"$first"*) ;;
		*) fail "$dest is another mod; nothing changed" ;;
		esac
	fi
	need_layout

	# The running app reloads on change, so main.js, which imports the others, comes last.
	mkdir -p "$dest"
	for f in "$tmp/projects"/*.js; do
		[ "${f##*/}" = main.js ] || cp "$f" "$dest/"
	done
	cp "$tmp/projects/mod.json" "$tmp/projects/main.js" "$dest/"

	if [ -n "$new" ]; then
		make_layout
		echo "Installed the Projects mod: the sidebar now says \"Projects\". ctrl+shift+l switches layouts."
	else
		echo "Updated the Projects mod in $dest."
	fi
}

main "$@"
