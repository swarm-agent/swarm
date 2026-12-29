# Installing and releasing

`install.sh` puts the ready-built Swarm on a PC, and `release.sh` makes the files that it takes. A workflow on GitHub makes and
tests them when the person starts it, and one click publishes them: [see below](#a-release-for-the-person).

## What the installer does

It is for one person, on Ubuntu 24.04 or newer with x86-64, and needs no sudo. On a newer Ubuntu it says that Swarm was only tried on 24.04.

| Where | What |
| --- | --- |
| `~/.local/lib/swarm-agents` | `swarm`, `swarm-app` and the licenses. Whoever updates them by itself puts both there |
| `~/.local/bin/swarm` | leads to `swarm` there |
| `~/.local/share/applications/swarm.desktop` | the app among the programs, with a picture in `~/.local/share/icons` |
| `~/.bashrc` | one line, only if the person's shell is bash and does not look into `~/.local/bin`. With another shell the installer names the command with its full path |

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
  how to remove it. Nothing of it is changed. Once it is gone, a link `~/.local/bin/swarm` that still leads into that folder is
  replaced, and the installer says so. Any other file or link there stops it.
- **On a server**, in `/opt/swarm`: both can be there at once. It has no command `swarm`, other names for its services, and nothing in `~/.swarm`.
- **Its updates** do not take a new release, because they look for `swarm-v0.2.0-linux-amd64.tar.gz`, which must never be in one. The one with a window
  will offer the update and then say that this file is missing. The one on a server says that it cannot read which release is
  newest, and goes on. For that, the release has to be made for a branch and not for the number of a commit: the workflow and the steps by hand do so.
- **Its command** `curl -fsSL https://swarmagent.dev/install | sudo bash` leads to `containers/headless/app/install.sh` on `main`.
  There is now a text that says how the new one is installed.

## A Swarm that you built, as the service

It can run as `swarm-agents` with the same `~/.swarm` when the ready-built one is installed. Nothing of it is changed or stopped, and until you go over:

- The installed app and the command talk to the one that runs, because only one can use the folder.
- It is no release, so the app offers no **Update** and `swarm update` says no.
- At the next sign-in it is the one that starts.

The installer says so, with the line that goes over. It is for a service from `swarm autostart on`; for one that was changed by hand the installer says what to put into its file:

    ~/.local/lib/swarm-agents/swarm autostart on && ~/.local/lib/swarm-agents/swarm dev off && systemctl --user restart swarm-agents

- Threads, settings and all else in `~/.swarm` stay, and work goes on as [after an update](dev.md#what-becomes-of-the-work). Dev mode has to be off, or it would
  put its own builds in the place of the release.
- **From an older one** the database is updated at the start. Unlike with **Update** it is not tried on a copy before, and no copy is
  kept, so the older one cannot open it any more.
- **From a newer one** do not go over: wait for a release that has its commit. If its database is newer, `swarm autostart on` refuses before
  anything has changed. If only its code is newer, nothing notices that. `swarm status` says which commit runs.

## Making the files

    bash release.sh

- It takes the last commit and puts `swarm-linux-x86_64.tar.gz` and its `.sha256` into the folder `release`. It publishes nothing. The names have no version, so
  the address of the newest ones stays the same.
- The version is in `internal/api/version.txt` and nowhere else. `swarm version` from the archive has to say `swarm 0.2.0 (release)`, and `release.sh` makes nothing if it does not.
- It needs Go, Rust and what the app is built with. Built on a system that is newer than Ubuntu 24.04, the app may not start
  there: then `release.sh` says so and makes nothing. So use Ubuntu 24.04.
- `bash bench/install/try.sh BEFORE release` tries installing, updating and removing on a fresh Ubuntu 24.04. `BEFORE` is the folder of a build with an older version.

## A release, for the person

### Once, before 0.2.0

GitHub shows the button that starts the workflow only if its file is on `main`. It also refuses the draft if a file in
`.github/workflows` is not the same on `main` and in the commit that is released. So the folder `.github` goes to `main` first, and
the workflows of the old Swarm go away with that. `install.sh` on `main` stays the old one until there is a release.

    git fetch origin
    git switch -c release-workflow origin/main
    git rm -rq .github
    git checkout origin/dev -- .github
    git commit -m "Releases are prepared by a workflow"
    git push origin release-workflow
    gh pr create --base main --head release-workflow --fill
    gh pr merge release-workflow --merge

The same again whenever the workflow has changed on `dev`. If you forget it, the workflow says so before it builds anything.

### Each release, also 0.2.0

1. The number in `internal/api/version.txt` on `dev` has to be the new one. For 0.2.0 it is.
2. Start it: on GitHub **Actions**, **release**, **Run workflow**, choose the branch **dev**, **Run workflow**. It takes the last
   commit that `dev` has at that moment. Work can go on.
3. If it ends green, its page has the link **Open the draft**. Change the text if you like, but leave the tag, the target and **Set as
   the latest release** as they are. Then click **Publish release**. Only now GitHub makes the tag and everybody can see the files. Nobody can move
   or remove the tag after that.
   If it ends red, its page says why, and there is nothing to publish.
4. Bring what was released into `main`, because the command in README.md takes `install.sh` from there. Take the branch of the
   release and not `dev`, which may have gone on:

       gh pr create --base main --head release-0.2.0 --title "Swarm 0.2.0" --body "What was released."
       gh pr merge release-0.2.0 --merge

   GitHub can show the old file for up to five minutes. After that the branch `release-0.2.0` can be deleted, but never before the click in step 3.
5. Run the command in README.md on a PC, for 0.2.0 on one that never had Swarm, and open the app.
6. Only for 0.2.0: on the site, let `/install` and `/install.sh` lead to `https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh`, and
   change `curl ... | sudo bash` in its texts to `wget -qO- https://swarmagent.dev/install | sh`.

If you do not want a draft, delete it and then its branch. Until then no other one is made for this version.

### What the workflow does

- `.github/workflows/release.yml` runs `release.sh`, `bench/release/ready.sh` and `go run ./bench/release` on a fresh Ubuntu 24.04. Only if
  each ends with 0, `.github/draft.sh` makes the draft. Before, it compares the files with the SHA-256 from before the tests, and after, with the one that GitHub
  has for each file in the draft. If something is wrong there, it takes the draft away again.
- **The tag** is on the tested commit, also if `dev` goes on: the draft is for a branch `release-0.2.0` that the workflow puts at that
  commit, and GitHub makes the tag from it at the click. That is also a branch and not the number of a commit, as [the old Swarm](#the-old-swarm)
  needs it. Whoever can write to the repository could move that branch before the click.
- **Public before the click** are the run with its log and summary, which have the version, the commit and the SHA-256, and the branch, whose commit is on `dev`
  anyway. The draft and its files are shown only to who can write to the repository. Nothing is kept as an artifact or in a cache.
- **Nothing but a click starts it**, or the same over the API. Everybody who can write to the repository can do that.
- **Its rights** are `contents: write` and nothing else, because GitHub has no smaller one for a draft. It uses no key of ours. The one action in it is
  pinned to a commit. The build and the tests are not given the token, but they run on the same computer.

## By hand, if the workflow cannot run

If there is a draft or a branch `release-0.2.0` from the workflow, delete both first.

1. Make and test the files, on Ubuntu 24.04. `ready.sh` installs with `sudo` what the tests need. Go on only if the last command says that it is safe:

       git switch dev && git pull
       bash release.sh
       bash bench/release/ready.sh
       go run ./bench/release release/swarm-linux-x86_64.tar.gz

2. Tag that commit. GitHub lets nobody move or remove a tag that begins with `v`, so look twice:

       git tag v0.2.0
       git push origin v0.2.0

3. Publish both files. Leave `--target` out:

       gh release create v0.2.0 release/swarm-linux-x86_64.tar.gz release/swarm-linux-x86_64.tar.gz.sha256 --verify-tag --latest --title "Swarm 0.2.0" --notes "README.md says how to install it."

4. Make the branch that step 4 above needs, and go on there:

       git push origin "v0.2.0^{commit}:refs/heads/release-0.2.0"
