#!/usr/bin/env bash
# Makes the files of a release from the last commit, in the folder release:
#
#   bash release.sh
#
# It publishes nothing: see docs/releasing.md. The version is in internal/api/version.txt.
set -euo pipefail
shopt -s inherit_errexit
cd "$(dirname "$0")"

glibc=2.39 # of Ubuntu 24.04, the oldest system it has to run on
file=swarm-linux-x86_64.tar.gz

stop() {
	echo "release.sh: $*" >&2
	exit 1
}

[ "$(uname -sm)" = "Linux x86_64" ] || stop "the files are for Linux with x86-64, so they are made there"
[ -z "$(git status --porcelain)" ] || stop "there are changes that are not committed, and a release is only what is in a commit"
version=$(cat internal/api/version.txt)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || stop "internal/api/version.txt has no version like 1.2.3"
rm -rf release
out=app/target/ready # apart from the usual builds, because the settings differ
mkdir -p "$out/files"

# The Go program and the app are built at the same time, each in a process group of its own. So whatever ends
# this script, a failure or Ctrl+C, also ends the compilers that they started.
work=$(mktemp -d)
parts=
leave() {
	local one
	for one in $parts; do kill -- "-$one" 2>/dev/null || true; done
	wait
	rm -rf "$work"
}
trap leave EXIT

# Static, so it runs with any glibc. dev.release makes it one that looks for newer releases: see docs/updates.md.
swarm() {
	export CGO_ENABLED=0 GOFLAGS= GOARCH=amd64 GOAMD64=v1
	go build -trimpath -buildvcs=false -ldflags="-s -w -X swarm/internal/dev.commit=$(git rev-parse HEAD) -X swarm/internal/dev.release=$version" -o "$out/files/swarm" ./cmd/swarm
	go build -trimpath -buildvcs=false -o "$out/licenses" ./cmd/licenses # with the same settings, so that the standard library is built once
}
# Without the folders of who builds it, and for every x86-64 processor.
app() {
	touch internal/api/version.txt # Cargo goes by the date, and one from before would keep the number of the last build
	cd app
	CARGO_TARGET_DIR=$PWD/target/ready CARGO_PROFILE_RELEASE_STRIP=true CARGO_ENCODED_RUSTFLAGS="--remap-path-prefix=$HOME=/build"$'\x1f'"--remap-path-prefix=$PWD=/build/app" \
		cargo build --release --locked
}
set -m # the groups
swarm </dev/null >"$work/swarm" 2>&1 &
swarm=$!
app </dev/null &
app=$!
parts="$swarm $app"
set +m
# Swarm is the short one. What it says comes in one piece, and not between the lines of Cargo.
wait "$swarm" || { cat "$work/swarm" >&2 && stop "swarm, the Go program, could not be built: see above. The app was stopped"; }
cat "$work/swarm"
echo "swarm is built"
wait "$app" || stop "swarm-app could not be built: see what Cargo says above"
echo "swarm-app is built"
parts=

cp "$out/release/swarm-app" "$out/files/swarm-app"
cp LICENSE "$out/files/"
"$out/licenses" "$out/files/swarm" "$out/release/swarm-app.d" >"$out/files/LICENSES.txt" # stops if one is missing
cp chrome/icon128.png "$out/files/swarm.png"

# fits stops if a program needs something that Ubuntu 24.04 does not have: a newer glibc than
# there, or a library that is not looked for by install.sh.
fits() {
	local needs lib
	needs=$(readelf -VW "$1" | { grep -oE '\bGLIBC_[A-Z0-9_.]+' || true; } | sort -Vu | { grep -vx 'GLIBC_ABI_DT_RELR' || true; })
	needs=$(printf 'GLIBC_%s\n%s\n' "$glibc" "$needs" | sort -V | tail -n 1)
	[ "$needs" = "GLIBC_$glibc" ] || stop "$1 needs $needs, and Ubuntu 24.04 has $glibc. It was built on a system that is too new: build it on Ubuntu 24.04"
	for lib in $(readelf -dW "$1" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p'); do
		case $lib in
		libc.so.6 | libm.so.6 | libgcc_s.so.1 | ld-linux-x86-64.so.2 | libxcb.so.1 | libxkbcommon.so.0 | libxkbcommon-x11.so.0) ;;
		*) stop "$1 needs $lib. If Ubuntu 24.04 has that on every desktop, add it here and to install.sh" ;;
		esac
	done
}
fits "$out/files/swarm"
fits "$out/files/swarm-app"
if grep -qaF "$HOME/" "$out/files/swarm" "$out/files/swarm-app"; then stop "the name of your home folder is in the programs"; fi

mkdir release
tar -C "$out/files" --owner=0 --group=0 --numeric-owner -c swarm swarm-app swarm.png LICENSE LICENSES.txt | gzip -9n >"release/$file"
(cd release && sha256sum "$file" >"$file.sha256")

# What is in the archive has to say what it is, or no update takes it.
packed=$work/packed
mkdir "$packed"
tar -xzf "release/$file" -C "$packed"
if [ "$("$packed/swarm" version)" != "swarm $version (release)" ] || [ "$("$packed/swarm-app" --version)" != "swarm-app $version" ]; then
	rm -rf release
	stop "the packed programs do not both say that they are $version"
fi
echo
echo "Swarm $version from $(git rev-parse --short HEAD), for the tag v$version:"
ls -lh release
