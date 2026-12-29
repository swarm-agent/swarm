# Installing and releasing

`install.sh` puts the ready-built Swarm on a PC, and `release.sh` makes the files that it takes.

## What the installer does

It is for one person, on Ubuntu 24.04 or newer with x86-64, and needs no sudo. On a newer Ubuntu it says that Swarm was only tried on 24.04.

| Where | What |
| --- | --- |
| `~/.local/lib/swarm-agents` | `swarm`, `swarm-app` and the licenses. Whoever updates them by itself puts both there |
| `~/.local/bin/swarm` | leads to `swarm` there |
| `~/.local/share/applications/swarm.desktop` | the app among the programs, with a picture in `~/.local/share/icons` |
| `~/.bashrc` | one line, only if a terminal does not look into `~/.local/bin` |

- Everything is fetched, compared with its checksum, unpacked and started once before anything gets its place. If something
  is wrong until then, nothing has changed. The checksum is from the same place as the file: it finds a damaged download, and not somebody who took over the repository.
- Without a desktop, which is a computer with nothing in `/usr/share/xsessions` and `/usr/share/wayland-sessions`, only `swarm` is installed.
- Again is an update, beside the button in the app: see [updates.md](updates.md). A Swarm that runs is not ended: it stays the one from before until it starts the next time, and the installer says how to do that at once.
- `sh -s -- --remove` takes away what is in the table, and nothing in `~/.swarm`. It also ends that Swarm starts with the computer, and takes the helper for Chrome away.
- `sh -s -- --from ADDRESS` takes the files from a copy of the releases: from `ADDRESS/latest/download`. They are checked in the same way.
- The command uses `wget`, because a fresh Ubuntu desktop has no `curl`.

## The old Swarm

That is every version up to v0.1.59.

- **With a window or in a terminal**, in `/usr/local/share/swarm`: its command is called `swarm` too, so the installer stops and says
  how to remove it. Nothing of it is changed.
- **On a server**, in `/opt/swarm`: both can be there at once. It has no command `swarm`, other names for its services, and nothing in `~/.swarm`.
- **Its updates** do not take a new release, because they look for `swarm-v0.2.0-linux-amd64.tar.gz`, which must never be in one. The one with a window
  will offer the update and then say that this file is missing. The one on a server says that it cannot read which release is
  newest, and goes on. For that, the release has to be made for a branch and not for the number of a commit: the steps below do so.
- **Its command** `curl -fsSL https://swarmagent.dev/install | sudo bash` leads to `containers/headless/app/install.sh` on `main`.
  There is now a text that says how the new one is installed.

## Making the files

    bash release.sh

- It takes the last commit and puts `swarm-linux-x86_64.tar.gz` and its `.sha256` into the folder `release`. It publishes nothing. The names have no version, so
  the address of the newest ones stays the same.
- The version is in `internal/api/version.txt` and nowhere else. `swarm version` from the archive has to say `swarm 0.2.0 (release)`, and `release.sh` makes nothing if it does not.
- It needs Go, Rust and what the app is built with. Built on a system that is newer than Ubuntu 24.04, the app may not start
  there: then `release.sh` says so and makes nothing. So use Ubuntu 24.04.
- `bash bench/install/try.sh release NEWER` tries installing, updating and removing on a fresh Ubuntu 24.04. `NEWER` is the folder of a build with another version.

## Publishing, for the person

In this order, because the installer on `main` needs the files. Only the last commit of `dev` that is meant to be released counts.

1. Make the files from it, on Ubuntu 24.04:

       git switch dev && git pull
       bash release.sh

2. Tag that commit. GitHub lets nobody move or remove a tag that begins with `v`, so look twice:

       git tag v0.2.0
       git push origin v0.2.0

3. Publish both files. Leave `--target` out:

       gh release create v0.2.0 release/swarm-linux-x86_64.tar.gz release/swarm-linux-x86_64.tar.gz.sha256 --verify-tag --latest --title "Swarm 0.2.0" --notes "The new Swarm, written from scratch. README.md says how to install it."

4. Bring `dev` into `main`. GitHub takes that only as a pull request, with a merge commit:

       gh pr create --base main --head dev --title "The new Swarm" --body "Written from scratch."
       gh pr merge dev --merge

   From now on the command in README.md works. GitHub can show the old file for up to five minutes.
5. Run that command on a PC that never had Swarm, and open the app.
6. On the site, let `/install` and `/install.sh` lead to `https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh`, and
   change `curl ... | sudo bash` in its texts to `wget -qO- https://swarmagent.dev/install | sh`.

For the next release change `internal/api/version.txt` first. The command and the site stay as they are.
