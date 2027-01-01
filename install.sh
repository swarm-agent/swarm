#!/bin/sh
# Installs the ready-built Swarm for the person who runs it, on Ubuntu 24.04 or newer with x86-64:
#
#   wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh | sh
#
# Again is an update. With "| sh -s -- --remove" it takes away what it made, and with
# "| sh -s -- --from ADDRESS" it takes the files from a copy of the releases. It needs no sudo:
#
#   ~/.local/lib/swarm-agents                   the programs swarm and swarm-app
#   ~/.local/bin/swarm                          leads there, for a terminal
#   ~/.local/share/applications/swarm.desktop   the app among the programs, with a picture in ~/.local/share/icons
#   ~/.bashrc                                   one line, if your shell is bash and does not look into ~/.local/bin yet
#
# ~/.swarm, where Swarm keeps everything, is never touched, and neither are the app's own settings in
# ~/.config/swarm-app.json. Both stay after --remove, and a new install finds them again. See docs/releasing.md.
# All of it is in functions and the last line calls them, so half a download of this file does nothing.
set -eu
umask 022

lib=$HOME/.local/lib/swarm-agents
link=$HOME/.local/bin/swarm
entry=${XDG_DATA_HOME:-$HOME/.local/share}/applications/swarm.desktop
picture=${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/128x128/apps/swarm-agents.png
unit=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/swarm-agents.service
settings=${XDG_CONFIG_HOME:-$HOME/.config}/swarm-app.json # see app/src/place.rs
line='export PATH="$HOME/.local/bin:$PATH" # made by the installer of Swarm'
made='# Made by the installer of Swarm'
file=swarm-linux-x86_64.tar.gz
from=https://github.com/swarm-agent/swarm/releases
again='wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh | sh'
new=
fresh=

say() { printf '%s\n' "$*"; }

stop() {
	printf 'Swarm: %s\n' "$*" >&2
	exit 1
}

# clean leaves nothing half done, however this ends.
clean() {
	code=$?
	trap - EXIT
	if [ -n "$new" ]; then rm -rf "$new"; fi
	if [ -n "$fresh" ]; then take_away; fi
	rmdir "$lib" 2>/dev/null || true
	exit $code
}

ours() { [ "$(readlink "$link" 2>/dev/null)" = "$lib/swarm" ]; }

# left says whether the link is one of the old Swarm, which is gone: it leads into its folder, and nothing is there.
left() {
	[ -L "$link" ] && [ ! -e "$link" ] || return 1
	case $(readlink -m "$link") in /usr/local/share/swarm/*) ;; *) return 1 ;; esac
}

# take_away removes only what this script made.
take_away() {
	if ours; then rm -f "$link"; fi
	if grep -qsF "$made" "$entry"; then rm -f "$entry" "$picture"; fi
	if grep -qsxF "$line" "$HOME/.bashrc"; then
		sed -i --follow-symlinks '\|# made by the installer of Swarm$|d' "$HOME/.bashrc"
	fi
	rm -rf "$lib"
}

# running prints the number of each Swarm in the background that was started from here.
running() {
	for p in /proc/[0-9]*; do
		case $(readlink "$p/exe" 2>/dev/null) in
		"$lib"/*) case $(tr '\0' ' ' <"$p/cmdline" 2>/dev/null) in *" daemon "*) say "${p#/proc/}" ;; esac ;;
		esac
	done
}

# another prints what to do about a Swarm from somewhere else, such as one that the person built, that runs as the
# service with the same ~/.swarm. It changes nothing.
another() {
	systemctl --user --quiet is-active swarm-agents.service 2>/dev/null || return 0
	pid=$(systemctl --user show swarm-agents.service -p MainPID --value 2>/dev/null) || return 0
	other=$(readlink "/proc/$pid/exe" 2>/dev/null) || return 0
	other=${other% (deleted)}
	case $other in "$lib"/*) return 0 ;; esac
	case "$(tr '\0' ' ' <"/proc/$pid/cmdline" 2>/dev/null)" in
	*" --dir $HOME/.swarm "*) ;;
	*" --dir"* | *" -dir"*) return 0 ;; # they share nothing
	esac
	say ""
	is="The app will show the Swarm that runs now as the service swarm-agents, $other, which gets no releases and starts again when you sign in: unless that one is newer than this release,"
	mine='~/.local/lib/swarm-agents/swarm'
	# swarm autostart writes the file anew, so what somebody changed in it would be lost.
	if grep -qs '^# Made by swarm autostart$' "$unit" && [ "$(grep -c '^Environment' "$unit")" = 1 ] &&
		grep -qE '^ExecStart="[^"]*" "daemon" "--notify" "--dir" "[^"]*"$' "$unit"; then
		say "$is go over with this line, which keeps ~/.swarm and turns dev mode off:"
		say ""
		say "  $mine autostart on && $mine dev off && systemctl --user restart swarm-agents"
	else
		say "$is put $lib/swarm in its place in the file that systemctl --user cat swarm-agents shows, and go over with this line, which keeps ~/.swarm and turns dev mode off:"
		say ""
		say "  systemctl --user daemon-reload && $mine dev off && systemctl --user restart swarm-agents"
	fi
	say ""
}

fits() {
	[ "$(uname -s)" = Linux ] || stop "this is for Linux, and this computer has $(uname -s). Nothing was changed."
	[ "$(uname -m)" = x86_64 ] || stop "this is for x86-64 processors, and this computer has $(uname -m). Nothing was changed."
	system=$(. /etc/os-release 2>/dev/null && printf '%s %s' "${ID:-}" "${VERSION_ID:-}") || system=
	name=$(. /etc/os-release 2>/dev/null && printf '%s' "${PRETTY_NAME:-}") || name=
	case $system in
	"ubuntu 24.04") ;;
	"ubuntu 2"[4-9].* | "ubuntu "[3-9][0-9].*)
		say "This is ${name}. Swarm was only tried on Ubuntu 24.04, so something may not work."
		;;
	*) stop "this is for Ubuntu 24.04 or newer, and this computer has ${name:-another system}. Nothing was changed. How to build Swarm yourself: https://github.com/swarm-agent/swarm" ;;
	esac
	for p in tar gzip sha256sum; do
		command -v $p >/dev/null || stop "the program $p is missing. Nothing was changed."
	done
}

# alone stops if something else has the names that this needs.
alone() {
	if [ -e /usr/local/share/swarm ] || [ -e /usr/local/bin/swarmdev ]; then
		stop 'the old Swarm (up to v0.1.59) is on this computer, and its command is called swarm too. Nothing was changed.
Remove it first, which it does itself, with sudo:

  /usr/local/bin/swarm uninstall

Its settings and data stay in /etc/swarmd and /var/lib/swarmd. The new Swarm does not read them. Then run this again.'
	fi
	if [ -e "$link" ] || [ -L "$link" ]; then
		ours || left || stop "there is another $link, which this did not make. Nothing was changed. Move it away if you do not need it, and run this again."
	fi
	at=$(command -v swarm || true)
	case $at in
	"" | "$link" | "$lib"/*) ;;
	*) stop "there is another program called swarm: $at. Nothing was changed. Remove it if you do not need it, and run this again." ;;
	esac
	if [ -e "$entry" ] && ! grep -qsF "$made" "$entry"; then
		stop "there is another $entry, which this did not make. Nothing was changed."
	fi
	if [ -e /opt/swarm ] || [ -e /var/lib/swarm-headless ]; then
		say "The old Swarm without a window (up to v0.1.59) is here too. It stays as it is and goes on: the two share nothing."
	fi
}

# screen says whether somebody can sign in to a desktop here. Over SSH that cannot be seen from what is set.
screen() { ls /usr/share/xsessions/*.desktop /usr/share/wayland-sessions/*.desktop 2>/dev/null | grep -q .; }

get() {
	if command -v wget >/dev/null; then
		wget -q $([ -t 2 ] && echo --show-progress) --tries=3 --timeout=30 -O "$2" "$1"
	elif command -v curl >/dev/null; then
		curl -fsSL --retry 3 --connect-timeout 30 --speed-limit 1 --speed-time 30 -o "$2" "$1"
	else
		stop "wget is missing. Nothing was changed. Install it with: sudo apt install wget"
	fi
}

# number says which version a program is, or nothing if it does not start.
number() { "$1" "$2" 2>/dev/null | sed -n 's/^swarm[-a-z]* \([0-9][0-9.]*\).*/\1/p' | head -n 1; }

libraries() {
	missing=$(LC_ALL=C ldd "$1" 2>&1 | sed -n 's/^[[:space:]]*\([^ ]*\) => not found$/\1/p' | tr '\n' ' ')
	/sbin/ldconfig -p 2>/dev/null | grep -q 'libvulkan\.so\.1 .*x86-64' || missing="${missing}libvulkan.so.1"
	[ -z "$missing" ] || stop "the app needs libraries that are missing: $missing
Nothing was changed. This installs them, with sudo because they are for the whole computer. Then run the installer again:

  sudo apt install libxcb1 libxkbcommon0 libxkbcommon-x11-0 libvulkan1 mesa-vulkan-drivers"
}

install() {
	fits
	alone
	before=
	if [ -x "$lib/swarm" ]; then before=$(number "$lib/swarm" version); fi
	trap clean EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM HUP
	mkdir -p "$lib"
	new=$(mktemp -d "$lib/new.XXXXXX")

	say "Getting Swarm ..."
	get "$from/latest/download/$file.sha256" "$new/$file.sha256" && get "$from/latest/download/$file" "$new/$file" ||
		stop "it could not be downloaded from $from. Nothing was changed. Is this computer online, and is there room on the disk? Run this again later."
	want=$(sed -n '1s/^\([0-9a-f]\{64\}\) .*/\1/p' "$new/$file.sha256")
	is=$(sha256sum <"$new/$file")
	[ -n "$want" ] && [ "${is%% *}" = "$want" ] || stop "the download is damaged or not complete, so it was thrown away. Nothing was changed. Run this again."
	mkdir "$new/files"
	tar -xzf "$new/$file" -C "$new/files" --no-same-owner || stop "the download could not be unpacked. Nothing was changed. Is there room on the disk?"
	version=$(number "$new/files/swarm" version)
	[ -n "$version" ] || stop "the new Swarm does not start on this computer. Nothing was changed."
	app=
	if screen; then
		app=yes
		libraries "$new/files/swarm-app"
		[ "$(number "$new/files/swarm-app" --version)" = "$version" ] || stop "the new app does not start on this computer. Nothing was changed."
	fi

	# All of it is here and works. From now on it only gets its place.
	mkdir -p "$(dirname "$link")"
	if [ ! -e "$lib/swarm" ]; then fresh=yes; fi
	mv -f "$new/files/swarm" "$lib/swarm"
	old=
	if left; then old=$(readlink "$link"); fi
	ln -sfn "$lib/swarm" "$link"
	if [ -n "$app" ]; then
		mkdir -p "$(dirname "$entry")" "$(dirname "$picture")"
		mv -f "$new/files/swarm-app" "$lib/swarm-app"
		cp "$new/files/swarm.png" "$picture"
		cat >"$new/entry" <<-END
			$made
			[Desktop Entry]
			Type=Application
			Name=Swarm
			Comment=Many AI agents at work for you
			Exec="$lib/swarm-app"
			Icon=$picture
			Categories=Development;
			StartupWMClass=swarm
		END
		mv -f "$new/entry" "$entry"
	fi
	mv -f "$new/files/LICENSE" "$new/files/LICENSES.txt" "$lib/"
	# What a new terminal finds depends on the person's shell. The line in .bashrc is only for bash.
	in=yes
	case :$PATH: in *:"$HOME/.local/bin":*) ;; *) in= ;; esac
	where="In a terminal"
	command=swarm
	person=${SHELL:-$(getent passwd "$(id -u)" | cut -d: -f7)}
	case ${person##*/} in
	bash)
		if [ -z "$in" ]; then
			where="In a new terminal"
			grep -qsxF "$line" "$HOME/.bashrc" || printf '%s\n' "$line" >>"$HOME/.bashrc"
		fi
		;;
	*) if [ -z "$in" ] || grep -qsxF "$line" "$HOME/.bashrc"; then command=$link; fi ;;
	esac
	fresh=

	say ""
	if [ -z "$before" ]; then
		say "Swarm $version is installed."
	elif [ "$before" = "$version" ]; then
		say "Swarm $version was here already, and is installed anew."
	else
		say "Swarm is updated from $before to $version."
	fi
	if [ -n "$app" ]; then
		say "Open Swarm among your programs. $where the command is $command."
	else
		say "This computer has no desktop, so only the command swarm was installed, without the app."
		say "$where, $command daemon starts it and $command says what else there is."
	fi
	if [ -n "$old" ]; then say "The link $link was left from the old Swarm and led to $old, which is gone, so it was replaced."; fi
	command -v git >/dev/null || say "Swarm needs git, which is missing. This installs it, with sudo because it is for the whole computer: sudo apt install git"
	on=$(running | head -n 1)
	if [ -n "$on" ]; then
		say ""
		say "The Swarm that runs in the background was not stopped, so it is still the one from before. The new one comes when it starts the next time, such as with the computer."
		if systemctl --user --quiet is-active swarm-agents.service 2>/dev/null; then
			say "If you want it now: systemctl --user restart swarm-agents"
		elif [ -n "$app" ]; then
			say "If you want it now: close the app, run kill $on, and open the app again."
		else
			say "If you want it now: run kill $on, and then $command daemon."
		fi
		say "What is being worked on then goes on by itself."
	fi
	another
	say "Again is an update. To remove it: $again -s -- --remove"
}

remove() {
	if [ ! -e "$lib" ] && ! ours; then
		say "There is no Swarm here that this installer made. Nothing was changed."
		return
	fi
	on=$(running | tr '\n' ' ')
	[ -z "$on" ] || stop "Swarm is still running in the background. Nothing was changed. Close the app, end Swarm with: kill $on
Then run this again."
	if grep -qsF "$lib/" "$unit"; then
		"$lib/swarm" autostart off >/dev/null || stop "it could not be ended that Swarm starts when you sign in. Nothing else was changed."
	fi
	if grep -qsF "$lib/" "$HOME/.swarm/chrome-helper"; then
		"$lib/swarm" chrome off || stop "the plugin for Chrome could not be taken away. Nothing else was changed."
	fi
	take_away
	# Without the app, such as on a server, there are no settings of it.
	if [ -e "$settings" ]; then
		say "Swarm is removed. What it kept is still in $HOME/.swarm, and the app's own settings are in $settings. A new install finds both again. If you want nothing left, delete both yourself."
	else
		say "Swarm is removed. What it kept is still in $HOME/.swarm, and a new install finds it again. If you want nothing left, delete that folder yourself."
	fi
}

main() {
	if [ "$(id -u)" = 0 ]; then
		stop "this is the new Swarm. It is for one person and runs commands as you, so it is not installed with sudo or as root. Nothing was changed. As yourself, run:

  $again

If you have the old Swarm (up to v0.1.59), it stays as it is, but gets no updates any more. To remove the one that was installed with sudo bash:

  wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/v0.1.59/containers/headless/app/install.sh | sudo bash -s -- uninstall"
	fi
	what=install
	while [ $# -gt 0 ]; do
		case $1 in
		--remove) what=remove ;;
		--from)
			[ -n "${2:-}" ] || stop "--from needs an address. Nothing was changed."
			from=${2%/}
			shift
			;;
		*) stop "$1 is not known. This is the new Swarm: without anything it installs or updates, --remove removes it, and --from ADDRESS takes the files from a copy of the releases. Nothing was changed." ;;
		esac
		shift
	done
	$what
}

main "$@"
