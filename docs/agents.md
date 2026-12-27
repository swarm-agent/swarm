# Where agents work

An agent that is given a folder works in its own copy of that repository, so many can
work on it at the same time. What an agent did is on one branch, `swarm/...`, and the finished work of a task goes from there into the
person's branch: see [merging](merging.md).

## The copy

`internal/repo` makes it: a Git worktree in `~/.swarm/work/copies`.

- It starts from the newest commit of the branch that its work goes into, usually the one
  that is open in the person's folder. Changes that are not
  committed are not in it.
- At first only the top files are on the disk. Reading and searching cover the whole
  repository all the same: the rest comes from Git.
- Before a command runs, every file is put there. The copies that were not used for
  the longest time are made small again, so only a few are ever full: four for each command that
  always can run, or more if more commands run. A copy whose files are still being deleted counts
  too. If too many are, which happens when the disk is busy, a command waits for one of them, but
  not longer than 30 seconds, and never for the copy of a command that runs.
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

## Commands

A command runs on this computer as the person: with their programs, logins and home
folder, and with the internet. It begins in the agent's copy. What it may do is one
choice, made at the first start and in the app's settings, as the setting `permissions`:

| | |
| --- | --- |
| **Auto**, unless something else is chosen | commands that are clearly harmless run at once; a model looks at the others; a risky one waits for the person |
| **Bypass** | every command runs, and nothing is looked at |

With Auto, `internal/permit` decides in this order:

1. **Rules**, in no time: commands that only look, or that change only the agent's copy
   and its scratch folder, and the usual ones that build and test. Only what is
   understood completely counts; everything else goes on to the next step.
2. **A model**: the one for tasks, or else the one that the [provider in use](providers.md#the-provider-in-use) recommends, on its lowest thinking level. It gets the command, the task's title and
   the folders, and answers `low`, or `high` with the reason. This takes one to two seconds and is
   counted in the usage of the agent, with the result `check`. A command that was
   found harmless is not asked about again. The setting `checks`, a `{model, effort}`, names another model.
3. **The person**, if it is risky: something outside the copy is deleted or changed, something leaves
   this computer, such as a push or an upload, keys are read, money is spent, or
   the computer itself is changed. The app shows the command and why, with Allow and Don't allow;
   `swarm allow` and `swarm refuse` do the same.

Whatever is chosen here, a command of an agent cannot change what Swarm [delivers](delivering.md#who-can-change-it)
through its API or the command `swarm`, nor allow a command that waits or choose Bypass. That stops mistakes, not an agent that wants to get around it.

A command that is being checked when Swarm restarts has not begun, so it is checked again and then
runs. While a command waits, all other agents go on, and so does Swarm: it also waits after a restart. A
refused agent is told, and goes on without it or says what it needs. If the check
does not work, the person decides. Choosing Bypass lets everything run that waits.

- Commands leave a quarter of the processors to the person.
- A command gets a quarter of the memory, at least 2 GB, and lower priority than the
  person's programs. This needs systemd; without it Swarm's log says so.
- A quarter as many commands as the computer has threads, at least two, can always run at once.
  More begin one after another while a quarter of the memory is free, up to four for each thread:
  at once if the processors are under 60 %, and after 3 seconds if they are busy. So neither one
  that only waits, such as for a server, nor a long build holds up the others.
  The others wait for their turn. All wait while a commit is [checked alone](delivering.md#while-agents-work).
- What a command starts ends with it, and all of it ends with Swarm.
- `$TMPDIR` is a scratch folder of the agent, deleted when it ends.
- Reading, searching and changing files with the other tools stays inside the copy and
  that folder, also through links.

Git runs programs that settings in a repository can name. Swarm turns these off
whenever it looks at files that an agent can change.

## Testing

An agent is told to test what it changed once, with the quickest thing that really shows that it works, and to fix the
cause of what fails instead of getting around it. If Swarm [delivers](delivering.md) the branch that its work goes into, it also gets the
check command and is told not to run all of it: Swarm does that once, before it pushes.

## What it does not do

- Auto is a judgement and not a wall. A model can be wrong, and a script that an agent
  wrote is judged by the command that starts it. `bench/permit` says how often it is wrong on a
  list of commands.
- Two agents that start a server on the same port get in each other's way.
- An agent can commit by itself. Its commits and the rest of its work go to its branch
  together.
- Files are safe when Swarm or a program crashes. If the power fails, changes that
  commands made in the last seconds before it can be lost.
- A copy that could not be made small keeps its files and does not count any more. Swarm's log says
  so. The same goes for copies that were full when Swarm was killed, until their agent runs a command.
- Nothing limits how much disk space one command fills. No new command starts with
  less than 2 GB free.
- On a Mac some of this is missing; see below.
- Repositories that keep branches in Git's newer `reftable` format are refused.
- Submodules are empty, and files in Git LFS are only their pointers.

## On a Mac

`GOOS=darwin go build ./cmd/swarm` makes the program, for `GOARCH=arm64` and `amd64`. It was only
built and checked with `go vet`, never run on a Mac. From the code, this is different there:

- Commands have no limit on memory or on how many programs they start, and no lower priority.
- A command is ended together with its process group. A program that left the group, such as one
  started with `setsid` or by a shell with job control, goes on.
- If Swarm is killed, commands that were running go on, and the next Swarm neither finds nor ends
  them. They can still change a copy that an agent works in again.
- Swarm does not know how busy the processors and the memory are. So only the commands that can
  always run do, a quarter as many as the computer has threads and at least two, and the others
  wait even if the computer is idle.
- `swarm autostart on` does not keep your `PATH` there, so Swarm may not find `claude`, or a `git` that
  is not the system's. After a crash Swarm is not started again.

[Providers](providers.md) says what Claude Code does when Swarm is killed.

## Adding a tool

Write one file in `internal/tools`, make the tool with `New`, and add it to the list
`Task` in `tools.go`. A tool does nothing by itself: it asks its `Place`, which knows the agent's folders. If it runs something, `Judged` in
`internal/work` has to say so. Then add a call of it to `bench/work`.
