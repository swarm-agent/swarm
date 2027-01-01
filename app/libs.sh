#!/usr/bin/env bash
# Puts the libraries of the app, already built, into the target folder beside this file,
# so that Cargo builds only the app itself. For fresh copies; see "In a fresh copy" in
# README.md. It empties that target folder first, and can be run again at any time.
#
# The libraries are built once and kept in ~/.cache/swarm-app-libs, one folder for each
# state of Cargo.lock, Cargo.toml, patches, compiler and build settings. Copies
# share the big files there as hard links: they take no room, and stay when the shared
# folder goes. Who builds one again puts a new file in its place, so the others keep
# theirs. What Cargo writes to in place is copied. The app itself is never shared.
set -euo pipefail
shopt -s inherit_errexit
cd "$(dirname "$0")"

if [ -n "${CARGO_TARGET_DIR:-}${CARGO_BUILD_TARGET_DIR:-}${CARGO_BUILD_BUILD_DIR:-}" ]; then
	echo "Cargo is told to build elsewhere, where copies would get each other's app: unset CARGO_TARGET_DIR, CARGO_BUILD_TARGET_DIR and CARGO_BUILD_BUILD_DIR" >&2
	exit 1
fi

if [ -z "${SWARM_BASE:-}" ] && [ -e target ]; then
	echo "this is not the copy of an agent, and $PWD/target would be emptied: remove it first if you want that" >&2
	exit 1
fi

# Only what is committed is shared, never what somebody is trying out in this copy.
base=${SWARM_BASE:-HEAD}
key=$({
	git rev-parse "$base:./Cargo.lock" "$base:./Cargo.toml" "$base:./patches"
	cargo -vV
	rustc -vV
	env | grep -E '^(CARGO_(PROFILE_|BUILD_|INCREMENTAL|ENCODED_RUSTFLAGS)|RUSTFLAGS|CC|CXX|CFLAGS|CXXFLAGS|PKG_CONFIG_)' | LC_ALL=C sort || true
	cat libs.sh
} | sha256sum | cut -c1-16)
all=${XDG_CACHE_HOME:-$HOME/.cache}/swarm-app-libs
libs=$all/$key
mkdir -p "$all"

# Cargo builds a patch again if a file in it is newer than what was built from it, and
# in a fresh copy every file is new.
old() { find "$1" -type f -exec touch -d 2001-01-01 {} +; }

big() { find . -type f \( -name '*.rlib' -o -name '*.rmeta' -o -name '*.so' -o -name 'build[-_]script[-_]*' ! -name '*.d' \) "$@"; }

# list says what the big files in this folder are. If it says something else later, a
# program wrote into one of them, and nobody may build with them any more.
list() { big -printf '%p %s %T@\n' | LC_ALL=C sort; }
whole() { [ -d "$libs" ] && (cd "$libs" && list | cmp -s - libs.list); }

build() {
	local new=$libs.new part # stays if this is cut off, and the next one goes on with it
	mkdir -p "$new/src"
	git archive "$base" Cargo.toml Cargo.lock patches | tar -x -C "$new"
	old "$new/patches"
	: >"$new/src/lib.rs" # in place of the app
	echo "building the libraries of the app, once for all copies: this takes minutes"
	for part in "build --release" build check; do
		(cd "$new" && cargo $part --quiet)
	done
	find "$new/target" -depth \( -name 'swarm-app-*' -o -name 'swarm_app-*' -o -name 'libswarm_app*' \) -exec rm -rf {} +
	rm -rf "$new"/target/*/incremental
	(cd "$new/target" && list >libs.list)
	rm -rf "$libs"
	mv "$new/target" "$libs"
	rm -rf "$new"
}

# clean removes what no copy has asked for in a week.
clean() {
	local one
	for one in $(find "$all" -mindepth 1 -maxdepth 1 -type d -mtime +7); do
		(flock -n 8 && rm -rf "$one") 8>>"$all/$(basename "$one" .new).lock" || true
	done
}

exec 9>>"$libs.lock"
flock 9 # one builds, the others wait for it
if ! whole; then
	build
	clean
fi
touch "$libs"
flock -s 9

rm -rf target target.new
if cp -al "$libs" target.new 2>/dev/null; then
	here=$PWD
	(cd "$libs" && LC_ALL=C comm -z -23 <(find . -type f -print0 | LC_ALL=C sort -z) <(big -print0 | LC_ALL=C sort -z) | xargs -0 cp -a --parents --remove-destination -t "$here/target.new")
else # another disk
	rm -rf target.new
	cp -a "$libs" target.new
fi
old patches
git diff --name-only --relative -z "$base" -- patches | xargs -0r touch -c
mv target.new target
