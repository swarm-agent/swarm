#!/usr/bin/env bash
# Tries install.sh on a fresh Ubuntu 24.04, without a desktop and with one: what is really
# there afterwards, whether it runs, and whether the data stays. Nothing of this computer is touched.
#
#   bash bench/install/try.sh BEFORE FOLDER [installs|declines|updates|removes]
#
# Each is a folder "release" that release.sh made: FOLDER from the code as it is, and BEFORE with an older version, for
# the update. Without a word it does all four. It ends with 1 if something is wrong, and with 2 if it could not try.
# It needs proot 5.4 (that of Ubuntu 24.04 is too old: https://proot.gitlab.io/proot/bin/proot), curl and python3, no sudo. The systems are kept in ~/.cache/swarm-install, or
# in $SWARM_INSTALL. proot is no real container: there is no systemd in it and no graphics card.
set -euo pipefail
shopt -s inherit_errexit

here=$(cd "$(dirname "$0")/../.." && pwd)
old=$(realpath "$1") newer=$(realpath "$2")
all=${SWARM_INSTALL:-$HOME/.cache/swarm-install}
file=swarm-linux-x86_64.tar.gz
mkdir -p "$all"

good() { echo "  good: $*"; }
bad() {
	echo "  BAD: $*" >&2
	exit 1
}

# root and me run a command in the system $sys, as its administrator or as its person.
binds=(-b /proc -b /dev -b /sys -b /etc/resolv.conf)
path=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
root() { proot -0 -r "$sys" "${binds[@]}" -w / /usr/bin/env -i PATH=$path HOME=/root DEBIAN_FRONTEND=noninteractive "$@"; }
# All that the person does goes to one shell that stays open, or proot would not know which program a process of
# another one is. on opens it in $sys, and what me leaves open ends with it.
on() {
	off
	jobs=$sys/tmp/jobs
	rm -rf "$jobs" && mkdir -p "$jobs" && mkfifo "$jobs/next"
	proot -r "$sys" "${binds[@]}" -w /home/me /usr/bin/env -i PATH=$path HOME=/home/me USER=me SHELL=/bin/bash LANG=C.UTF-8 \
		bash -c 'exec 3<>/tmp/jobs/next; while read -r n <&3; do (exec 3>&-; bash /tmp/jobs/$n </dev/null >/tmp/jobs/$n.out 2>&1; echo $? >/tmp/jobs/$n.ends; mv /tmp/jobs/$n.ends /tmp/jobs/$n.code) & done' >"$all/shell.log" 2>&1 &
}
off() {
	local p
	for p in $(pgrep -u "$(id -u)"); do # only what runs in the systems made here
		if [[ $(readlink "/proc/$p/root" 2>/dev/null) == / ]] && grep -qsF " $all/" "/proc/$p/maps"; then kill -9 "$p" 2>/dev/null || true; fi
	done
}
count=0
start() { # like me, but does not wait for the end
	count=$((count + 1))
	{ echo "export DISPLAY=${DISPLAY_IN:-}" && printf '%q ' "$@"; } >"$jobs/$BASHPID.$count"
	echo "$BASHPID.$count" >"$jobs/next"
}
me() {
	start "$@"
	local n=$BASHPID.$count
	while [ ! -e "$jobs/$n.code" ]; do sleep 0.05; done
	cat "$jobs/$n.out"
	return "$(cat "$jobs/$n.code")"
}
terminal() { me bash -ic "$1"; } # a new one
installer() { me sh -c 'wget -qO- "$0/install.sh" | sh -s -- "$@"' "$at" --from "$at/releases" "$@"; }

cannot() {
	echo "  it could not be tried: $*" >&2
	exit 2
}
add() { root apt-get -o APT::Sandbox::User=root -qq "$@" >>"$all/apt.log" 2>&1 || cannot "apt: $(tail -n 3 "$all/apt.log")"; }
make_systems() {
	if [ ! -e "$all/server.done" ]; then
		echo "making a server"
		sys=$all/server
		rm -rf "$sys" && mkdir -p "$sys"
		local base=https://cdimage.ubuntu.com/ubuntu-base/releases/24.04/release name
		name=$(curl -fsS $base/SHA256SUMS | grep -oE 'ubuntu-base-24.04[.0-9]*-base-amd64.tar.gz' | sort -V | tail -n 1) || cannot "no Ubuntu from $base"
		curl -fsS -o "$all/$name" "$base/$name" || cannot "no Ubuntu from $base"
		(cd "$all" && curl -fsS $base/SHA256SUMS | grep "$name" | sha256sum -c --quiet)
		tar -xzf "$all/$name" -C "$sys" --exclude='dev/*'
		add update
		add install -y --no-install-recommends wget ca-certificates git
		echo "me:x:$(id -u):$(id -g):me:/home/me:/bin/bash" >>"$sys/etc/passwd"
		cp -r "$sys/etc/skel" "$sys/home/me"
		touch "$all/server.done"
	fi
	if [ ! -e "$all/desktop.done" ]; then
		echo "making a desktop"
		sys=$all/desktop
		rm -rf "$sys" && cp -a "$all/server" "$sys"
		# As on the desktop of Ubuntu, which has no git; and what this script looks with.
		add remove -y git
		add install -y --no-install-recommends libxcb1 libxkbcommon0 libxkbcommon-x11-0 libvulkan1 mesa-vulkan-drivers libasound2t64 \
			fonts-dejavu-core i3-wm desktop-file-utils libglib2.0-bin xvfb xdotool x11-apps
		touch "$all/desktop.done"
	fi
}

# serve gives out a folder like the page of the releases; what is in it can change.
serve() {
	web=$(mktemp -d)
	mkdir -p "$web/releases/latest/download"
	cp "$here/install.sh" "$web/"
	port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
	python3 -I -m http.server --bind 127.0.0.1 --directory "$web" "$port" >"$all/web.log" 2>&1 &
	server=$!
	at=http://127.0.0.1:$port
	curl -fs --retry 20 --retry-connrefused --retry-delay 1 -o /dev/null "$at/install.sh"
}
offer() { cp "$1/$file" "$1/$file.sha256" "$web/releases/latest/download/"; }
# change makes it another one that would work, so that only the checksum can tell.
change() {
	local files
	files=$(mktemp -d)
	tar -xzf "$web/releases/latest/download/$file" -C "$files"
	echo changed >>"$files/swarm"
	tar -czf "$web/releases/latest/download/$file" -C "$files" .
	rm -r "$files"
}
halve() { truncate -s $(($(stat -c %s "$web/releases/latest/download/$file") / 2)) "$web/releases/latest/download/$file"; }

end() {
	off
	[ -z "${server:-}" ] || kill "$server" 2>/dev/null || true
	rm -rf "${web:-}"
}
trap end EXIT

# state is every file of the person but the data of Swarm and the cache of the graphics driver, with what is in it.
state() { (cd "$sys/home/me" && find . \( -path ./.swarm -o -path ./.cache \) -prune -o \( -type f -o -type l \) -printf '%p %l\n' | LC_ALL=C sort && find . \( -path ./.swarm -o -path ./.cache \) -prune -o -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum); }
fresh() { # a person who was never here
	rm -rf "$sys/home/me" && cp -r "$sys/etc/skel" "$sys/home/me"
	clean=$(state)
}
refuses() { # what, and the arguments of the installer
	local what=$1 before
	shift
	before=$(state)
	if installer "$@" >"$all/said" 2>&1; then bad "$what: it did not refuse"; fi
	[ "$(state)" = "$before" ] || bad "$what: something changed"
	good "$what is refused and changes nothing: $(grep -m 1 "^Swarm: " "$all/said")"
}
sum() { sha256sum "$1" | cut -d' ' -f1; }
of() { tar -xzOf "$1/$file" "$2" | sha256sum | cut -d' ' -f1; }
lib() { echo "$sys/home/me/.local/lib/swarm-agents/$1"; }
has() { # the programs of this release, and no more in that folder than what belongs there
	local p
	for p in "${@:2}"; do [ "$(sum "$(lib "$p")")" = "$(of "$1" "$p")" ] || bad "$p is not that of $1"; done
	! ls -d "$(lib 'new.')"* 2>/dev/null || bad "something half done was left"
}
wait_for() {
	local i
	for i in $(seq 150); do
		if "$@" >/dev/null 2>&1; then return; fi
		sleep 0.2
	done
	bad "waited in vain for: $*"
}
# daemon is the number of the Swarm that runs in this system.
daemon() {
	local all_pids
	all_pids=$(pgrep -u "$(id -u)" -f 'swarm daemon') || return 1
	# shellcheck disable=SC2086
	me sh -c 'for p; do case $(readlink /proc/$p/exe) in /home/me/.local/lib/swarm-agents/*) echo $p ;; esac; done | grep .' sh $all_pids
}
gone() { ! daemon >/dev/null; }
runs_installed() { awk '{print $5}' "/proc/$(daemon)/maps" | grep -qx "$(stat -c %i "$(lib swarm)")"; } # that very file

# data is all that Swarm keeps for the person.
data() { (cd "$sys/home/me/.swarm" && find . ! -type f -printf '%p %l\n' | LC_ALL=C sort && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum); }
says() { grep -qwF "$version" <<<"$1" || bad "$2 does not say that it is $version: $1"; }
begin() { # in which system
	sys=$all/$1
	fresh
	on
}
takes() { # it installs this release
	offer "$1"
	installer >"$all/said" 2>&1 || bad "it does not install: $(cat "$all/said")"
}
ends() { # Swarm in the background
	kill "$(daemon)"
	wait_for gone
}

entry=/home/me/.local/share/applications/swarm.desktop
opens() { start gio launch $entry; }
window() { me xdotool search --onlyvisible --class '^swarm$'; }
drawn() { me xwd -root -silent >"$all/app.xwd" && python3 -I "$here/bench/install/picture.py" "$all/app.xwd" "$all/app.png" "$@"; }
# connected says whether Swarm itself counts a client that follows it, which the app does once it has read everything.
connected() { (cd "$sys/home/me/.swarm" && curl -fs --max-time 5 --unix-socket swarm.sock http://swarm/v1/status) | python3 -I -c 'import json, sys; sys.exit(json.load(sys.stdin)["clients"] < 1)'; }
# starting keeps what the app shows while it starts: one of another home, whose Swarm never answers.
starting() {
	local app
	printf '#!/bin/sh\nexec sleep 60\n' >"$sys/tmp/never" && chmod +x "$sys/tmp/never"
	rm -rf "$sys/tmp/starting" && mkdir "$sys/tmp/starting"
	start env HOME=/tmp/starting SWARM_BIN=/tmp/never /home/me/.local/lib/swarm-agents/swarm-app
	wait_for window
	wait_for drawn
	mv "$all/app.xwd" "$all/starting.xwd"
	mv "$all/app.png" "$all/starting.png"
	app=$(me xdotool getwindowpid "$(window)")
	kill "$app"
	while window >/dev/null; do sleep 0.2; done
}
past_start() { connected && drawn "$all/starting.xwd"; }
opens_app() { # on a new screen
	DISPLAY_IN=:$((RANDOM % 1000 + 1000))
	start Xvfb $DISPLAY_IN -screen 0 1280x860x24 -nolisten tcp
	wait_for me xdotool getdisplaygeometry
	echo '# i3 config file (v4)' >"$sys/tmp/i3"
	start i3 -c /tmp/i3
	starting
	opens
	wait_for window
	wait_for daemon
	wait_for me /home/me/.local/bin/swarm status
	wait_for past_start
}

installs() {
	version=$(cat "$here/internal/api/version.txt")
	begin server
	takes "$newer"
	has "$newer" swarm
	[ ! -e "$(lib swarm-app)" ] || bad "the app is there without a desktop"
	says "$(terminal 'swarm version')" "swarm in a new terminal"
	start /home/me/.local/bin/swarm daemon
	wait_for me /home/me/.local/bin/swarm status
	runs_installed || bad "another Swarm runs"
	good "without a desktop: a new terminal finds swarm $version, and it runs"

	begin desktop
	takes "$newer"
	has "$newer" swarm swarm-app
	says "$(terminal 'swarm version')" "swarm in a new terminal"
	says "$(me /home/me/.local/lib/swarm-agents/swarm-app --version)" "the app"
	me desktop-file-validate $entry || bad "the entry among the programs is wrong"
	opens_app
	runs_installed || bad "the app started another Swarm"
	good "with a desktop: the app $version opens from the entry, starts Swarm and gets past the start; a picture is in $all/app.png"
}

broken() { # downloads of the newer one
	offer "$newer"
	halve
	refuses "half a download"
	offer "$newer"
	change
	refuses "a changed download"
	rm "$web/releases/latest/download/$file"
	refuses "a download that is not there"
}

declines() {
	begin desktop
	broken
	offer "$newer"
	mv "$sys"/usr/lib/x86_64-linux-gnu/libxkbcommon-x11.so.0 "$all/library"
	refuses "a missing library"
	mv "$all/library" "$sys"/usr/lib/x86_64-linux-gnu/libxkbcommon-x11.so.0
	mv "$sys/usr/lib/os-release" "$all/os-release"
	printf 'ID=debian\nVERSION_ID="12"\nPRETTY_NAME="Debian 12"\n' >"$sys/usr/lib/os-release"
	refuses "another system"
	mv "$all/os-release" "$sys/usr/lib/os-release"
	mkdir -p "$sys/usr/local/share/swarm" # where the old Swarm with a window is
	printf '#!/bin/sh\n' >"$sys/usr/local/bin/swarm" && chmod +x "$sys/usr/local/bin/swarm"
	refuses "an old Swarm"
	[ -x "$sys/usr/local/bin/swarm" ] && [ -d "$sys/usr/local/share/swarm" ] || bad "the old Swarm was touched"
	rm -r "$sys/usr/local/bin/swarm" "$sys/usr/local/share/swarm"
	if root sh -c 'wget -qO- "$0/install.sh" | sh' "$at" >"$all/said" 2>&1 || [ "$(state)" != "$clean" ]; then bad "it installs as root"; fi
	good "root is refused: $(grep -m 1 "^Swarm: " "$all/said")"

	takes "$old"
	has "$old" swarm swarm-app
	opens_app
	ends
	local kept
	kept=$(data)
	broken
	has "$old" swarm swarm-app
	[ "$(data)" = "$kept" ] || bad "a refused update changed the data"
	takes "$newer" # so it was only what was broken that was refused
	has "$newer" swarm swarm-app
	[ "$(data)" = "$kept" ] || bad "the installer changed the data"
	good "the same over an installed one, and the whole download is then taken"
}

updates() {
	begin desktop
	takes "$old"
	opens_app
	echo mine >"$sys/home/me/.swarm/mine"
	local was
	was=$(daemon)
	takes "$newer"
	has "$newer" swarm swarm-app
	[ "$(daemon)" = "$was" ] && ! runs_installed || bad "the update ended the Swarm that ran"
	ends
	kill "$(me xdotool getwindowpid "$(window)")"
	while window >/dev/null; do sleep 0.2; done
	opens
	wait_for daemon
	wait_for me /home/me/.local/bin/swarm status
	runs_installed || bad "the old one still runs"
	wait_for past_start
	[ "$(cat "$sys/home/me/.swarm/mine")" = mine ] || bad "the data is gone"
	good "updated: what ran was left alone, the new one starts, and the data is still there"

	ends
	# Another program may put the two there by itself, and leave something beside them.
	local p
	for p in swarm swarm-app; do
		tar -xzOf "$old/$file" $p >"$(lib $p.next)"
		chmod +x "$(lib $p.next)"
		mv "$(lib $p.next)" "$(lib $p)"
	done
	echo x >"$(lib before)"
	takes "$newer"
	has "$newer" swarm swarm-app
	good "installed over programs that something else put there"
}

removes() {
	local kept one
	for one in server desktop; do
		begin $one
		takes "$newer"
		if [ $one = desktop ]; then
			opens_app
		else
			start /home/me/.local/bin/swarm daemon
			wait_for me /home/me/.local/bin/swarm status
		fi
		echo mine >"$sys/home/me/.swarm/mine"
		refuses "removing while Swarm runs" --remove
		ends
		[ -s "$sys/home/me/.swarm/swarm.db" ] || bad "Swarm kept nothing, so there is nothing to lose"
		kept=$(data)
		installer --remove >"$all/said" 2>&1 || bad "it cannot be removed: $(cat "$all/said")"
		[ "$(state)" = "$clean" ] || bad "removing left something: $(diff <(echo "$clean") <(state))"
		[ "$(data)" = "$kept" ] || bad "removing changed the data: $(diff <(echo "$kept") <(data))"
		good "removed from the $one, and all data is as it was"
	done
}

make_systems
serve
for part in ${3:-installs declines updates removes}; do
	echo "$part"
	$part
done
echo GOOD
