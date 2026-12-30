#!/usr/bin/env bash
# Puts the release that people have before this one into a folder, as release.sh makes it:
#
#   bash bench/release/before.sh VERSION FOLDER
#
# That is the latest one on GitHub. Until there is one of the new Swarm, it is an earlier commit, built as 0.1.60, which
# is kept in ~/.cache/swarm-release. It ends with 1 if nobody would get VERSION as an update, and with 2 if there is nothing to try with.
set -euo pipefail
shopt -s inherit_errexit

version=$1 to=$2
file=swarm-linux-x86_64.tar.gz
releases=https://github.com/swarm-agent/swarm/releases
earlier=2487bad8cec2257cee65caab5796410c081c2b6c # the first commit with release.sh
number=0.1.60 # above 0.1.59, the last of the old Swarm

cannot() {
	echo "$*" >&2
	exit 2
}
higher() { [ "$1" != "$2" ] && [ "$(printf '%s\n' "$1" "$2" | sort -V | tail -n 1)" = "$1" ]; }

last=$(curl -fsSI "$releases/latest" | tr -d '\r' | sed -n 's|^[Ll]ocation: .*/tag/v||p') || cannot "the last release cannot be looked up"
[ -n "$last" ] || cannot "GitHub names no last release"
if higher "$last" 0.1.59; then
	higher "$version" "$last" || { echo "$last is published already, so nobody would get $version as an update" >&2 && exit 1; }
	for f in "$file" "$file.sha256"; do
		curl -fsSL -o "$to/$f" "$releases/download/v$last/$f" || cannot "release $last cannot be loaded"
	done
	(cd "$to" && sha256sum -c --quiet "$file.sha256") || cannot "release $last did not arrive whole"
	echo "  the release before is $last"
	exit
fi

echo "  there is no release of the new Swarm yet, so the one before is commit ${earlier:0:9}, called $number"
kept=${XDG_CACHE_HOME:-$HOME/.cache}/swarm-release/$earlier
if [ ! -e "$kept/release/$file.sha256" ]; then # one makes it, and another run waits for it
	mkdir -p "${kept%/*}"
	exec 9>"$kept.lock"
	flock 9
fi
if [ ! -e "$kept/release/$file.sha256" ]; then
	if [ "$(git -C "$kept" log -1 --format=%s 2>/dev/null)" != "$number" ]; then # else one that was cut off goes on
		git cat-file -e "$earlier^{tree}" 2>/dev/null || git fetch --quiet --depth 1 origin "$earlier" || cannot "commit $earlier cannot be loaded"
		rm -rf "$kept" && mkdir -p "$kept"
		git archive "$earlier" | tar -x -C "$kept"
		echo "$number" >"$kept/internal/api/version.txt"
		git -C "$kept" init -q
		git -C "$kept" add -A
		git -C "$kept" -c user.name=release -c user.email=release@example.com commit -q -m "$number"
	fi
	# Other tests run beside it.
	nice bash "$kept/release.sh" >"$kept.log" 2>&1 9>&- || cannot "commit $earlier does not build: $(tail -n 5 "$kept.log")"
fi
cp "$kept/release/$file" "$kept/release/$file.sha256" "$to/"
