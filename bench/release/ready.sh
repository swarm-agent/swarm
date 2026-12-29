#!/usr/bin/env bash
# Puts all that the tests of a release need onto a fresh Ubuntu 24.04. It asks for sudo where it needs it:
#
#   bash bench/release/ready.sh
#   go run ./bench/release swarm-linux-x86_64.tar.gz     # without sudo
#
# A Go and a Rust that are there stay. Rust and what the app is built with are only for the release before this one, as
# long as that has to be built: see before.sh.
set -euo pipefail
shopt -s inherit_errexit
cd "$(dirname "$0")/../.."

rust=1.94.1
proot=90375de3807212b8f948ff98ed66020f7c9cf7ea447c8734f1af02a2643c8d26 # of proot 5.4: that of Ubuntu 24.04 is too old
go=$(sed -n 's/^go //p' go.mod)

as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo "$@"; fi; }
as_root apt-get -qq update
as_root env DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends ca-certificates curl git python3 xz-utils \
	xvfb i3-wm xdotool libvulkan1 mesa-vulkan-drivers fonts-dejavu-core libasound2t64 openssh-client openssh-server \
	build-essential clang cmake pkg-config libfontconfig-dev libwayland-dev libasound2-dev \
	libxcb1-dev libxcb-xkb-dev libxkbcommon-dev libxkbcommon-x11-dev

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fetch() { # address, and the checksum that it must have
	curl -fsSL --retry 3 -o "$tmp/file" "$1"
	echo "$2  $tmp/file" | sha256sum -c --quiet
}

if ! command -v go >/dev/null; then # one that is there gets the version in go.mod by itself
	at=https://dl.google.com/go/go$go.linux-amd64.tar.gz
	fetch "$at" "$(curl -fsSL "$at.sha256")"
	as_root tar -xzf "$tmp/file" -C /usr/local
	as_root ln -sf /usr/local/go/bin/go /usr/local/go/bin/gofmt /usr/local/bin/
fi
if ! cargo --version >/dev/null 2>&1; then
	name=rust-$rust-x86_64-unknown-linux-gnu
	fetch "https://static.rust-lang.org/dist/$name.tar.xz" "$(curl -fsSL "https://static.rust-lang.org/dist/$name.tar.xz.sha256" | cut -d' ' -f1)"
	mkdir "$tmp/rust"
	tar -xJf "$tmp/file" -C "$tmp/rust" --strip-components=1
	as_root bash "$tmp/rust/install.sh" --prefix=/usr/local --components=rustc,cargo,rust-std-x86_64-unknown-linux-gnu >/dev/null
fi
fetch https://proot.gitlab.io/proot/bin/proot "$proot"
as_root install -m 755 "$tmp/file" /usr/local/bin/proot
echo "All that the tests need is here."
