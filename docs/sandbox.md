# Where agents work

An agent that is given a folder works in its own copy of that repository, behind a
fence. No agent can reach the person's folder, branches or Git settings. What an agent did is on
one branch, `swarm/...`, and the finished work of a task goes from there into the
person's branch: see [merging](merging.md).

## The copy

`internal/repo` makes it: a Git worktree in `~/.swarm/work/copies`.

- It starts from the newest commit of the branch that its work goes into, usually the one
  that is open in the person's folder. Changes that are not
  committed are not in it.
- At first only the top files are on the disk. Reading and searching cover the whole
  repository all the same: the rest comes from Git.
- Before a command runs, every file is put there. The copies that were not used for
  the longest time are made small again, so only a few are ever full.
- When the agent ends, fails or is stopped, everything is committed to its branch,
  except what Git ignores, and the copy is deleted. A new message makes it again.
- If the work cannot be saved, the copy stays and the session says why. The next
  message, or the next start of Swarm, tries again.
- If Swarm dies while Git puts files on the disk or takes them off, a note says what
  Git was doing, and the next start repairs the copy before anything is saved.
- A repository that an agent makes inside its copy becomes a plain folder, because
  Git would save only its name.

`git worktree list` shows the copies while agents work. Swarm adds and removes them
itself, because `git worktree add` can leave the repository broken when many start at
once or one is cut off.

## The fence

`internal/fence` runs every command with bubblewrap. A command sees only what it is
given:

| | |
| --- | --- |
| Can change | its copy, `/tmp` (its own), and a home folder that all agents on this repository share, for packages and build results |
| Can read | installed programs, `/etc`, and this repository's history |
| Can reach | the internet, through a proxy inside Swarm |
| Is not there | the person's home folder with its keys and logins, other projects, Swarm itself, other programs, and every address on this computer or its network |

- Git is read-only inside: an agent cannot commit, move a branch, or set a hook. It
  sees Git's settings without addresses, because those can hold passwords.
- Every command has a network of its own. Two agents can use the same port.
- A command gets a quarter of the memory, at least 2 GB, and lower priority than the
  person's programs. This needs systemd; without it Swarm's log says so.
- A quarter as many commands run at once as the computer has threads, at least two.
  The others wait for their turn.
- What a command starts ends with it, and all of it ends with Swarm.

Git runs programs that files can name. So Swarm runs it behind the same fence
whenever it looks at files an agent can change.

## What it does not do

- An agent can send this repository's code to the internet. It needs the internet to
  load packages, and nothing checks where it goes.
- A program that does not use the proxy settings has no internet. There is no SSH.
- Agents on one repository share its home folder, so one can leave something there
  that another one runs. It is still behind the fence.
- Files are safe when Swarm or a program crashes. If the power fails, changes that
  commands made in the last seconds before it can be lost.
- Commands cannot run on a Mac yet, so agents there cannot work in a folder.
- Your router's outside address counts as the internet, so an agent can reach what
  the router shows there.
- Nothing limits how much disk space one command fills. No new command starts with
  less than 2 GB free.
- Repositories that keep branches in Git's newer `reftable` format are refused.
- Submodules are empty, and files in Git LFS are only their pointers.

## If the sandbox does not start

Swarm needs bubblewrap:

    sudo apt install bubblewrap

Some versions of Ubuntu also keep it from working until it is allowed once. Make the
file `/etc/apparmor.d/bwrap` with

    abi <abi/4.0>,
    include <tunables/global>
    profile bwrap /usr/bin/bwrap flags=(unconfined) {
      userns,
    }

and run `sudo systemctl reload apparmor`.

## Adding a tool

Write one file in `internal/tools`, make the tool with `New`, and add it to the list
`Task` in `tools.go`. A tool does nothing by itself: it asks its `Place`, which knows what the agent may reach. Then
add a call of it to `bench/work`.
