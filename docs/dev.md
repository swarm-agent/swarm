# Dev mode

A Swarm with dev mode on keeps itself at the newest commit of the branch `dev` of its own
repository, without help and while agents work. It is for people who test Swarm,
and off unless somebody turns it on:

    swarm dev on        # or off; without either it says how it is

It counts for that one Swarm, so on a server it is turned on there. The same is one line in the app's settings, for each
computer in its part, and the setting `dev` in the [API](api.md#dev-mode). While it is
off, nothing is looked up, fetched or built, except [releases](updates.md) for a Swarm that was installed ready-built. It works on Linux.

`swarm status` and the app say which commit runs, whether a newer one is being built, and why one was not taken.
The person also gets a notification when a commit was not taken, if Swarm runs with `--notify`.

## What happens

1. Every minute Swarm looks at `dev` on GitHub (`swarm-agent/swarm`, without a login) and in the repository
   folder on this computer.
2. If there is a newer commit, it builds that beside the agents, in a copy of its own, `~/.swarm/dev/source`.
   The first time takes minutes and about 2 GB, later ones seconds. This needs `go`, and `cargo` for the app. A
   `go` that is older than `go.mod` asks for fetches that version by itself, unless `GOTOOLCHAIN=local` is set: then the build says which one it needs. The
   app is built only if there is one beside the program. The build takes a turn like a command of an agent, but waits for it no longer than 10 seconds.
3. The new Swarm [updates a copy of the database](#the-try-on-a-copy).
4. From now on no step of a model and no command begins. What runs has 10 seconds to end by itself. Then Swarm ends
   the rest and becomes the new program.
5. If the new Swarm answers within 30 seconds and goes on for three more, the new programs get the place of the old
   ones, and the agents go on. If not, the old one comes back, and they go on in that.

The programs from before stay in `~/.swarm/dev/old` until the next time, and the database from before too if it was updated.
An app that runs on the same computer sees its new program by itself and [offers to open it](../app/README.md#a-newer-build).

## The try on a copy

The new Swarm gets a copy of the database in `~/.swarm/dev/trial`, looks for damage in it, updates it, and looks again. It is refused only if it
cannot update or read it, or if something is broken that was not before. Damage from before is in the old Swarm too, and a newer one can be what
repairs it. What cannot be compared does not count: a question that the old database has no answer to, such as one about a new column,
and what cannot be read before either because the file of the database is damaged.

Files, their versions, pictures, PDFs, sound and videos are not copied, as they can be many gigabytes, and not looked for. `swarm check` does look for them, and says all
that is wrong. The new program does this because of the folder it is given, so an older Swarm, which only calls `swarm check`, gets it too.

## What becomes of the work

An update waits for no agent, no check and no push. Each task, each chat and the companion goes on by itself where it was, and nobody has to do anything:

- **A step of a model** that is cut off is made again. What the service said it used until then counts too, as a step with the `result` `stopped`
  and a number below zero.
- **A command that ran** is cut off, and not run again. Its agent hears that an update did it, that it is not known how far it got, and what it
  wrote until then if it waited for it. The same goes for a tool that was just changing something. Calls after it in the same step had not begun, and are answered so.
- **A command that waits for its turn** keeps its number and its place, and begins by itself afterwards. One that waits for a setup that was
  cut off does not: the agent hears both.
- **A command that waits for the person's OK** waits on, and an answer that was given just before holds.
- **A check of a commit** is cut off and made again. **A push** is safe: the next Swarm [asks the remote](delivering.md#if-swarm-is-ended-halfway) what arrived.
- **Work that goes into a branch** just then is finished first. It is quick.
- **Hearing and speaking** ends, and has to be started again.

[If Swarm is killed](agents.md#if-swarm-is-killed) says how it knows what had begun.

Every newer commit is an update. If they come one after the other, a command that takes longer than the time between two of them is cut off each time.

## Which commit

- Newer is only what has all of the commit that runs. If `dev` does not have that commit, nothing happens and Swarm says
  so: going over would take something away. The way on is to bring it into `dev`, or to build `dev` once by hand.
- If GitHub and the folder both have a newer one, the one that has all of the other counts. If they have gone different
  ways, nothing happens until one of them has both.
- If GitHub cannot be reached, the folder still counts, with what was last seen on GitHub.
- The folder is the repository that the running program lies in, such as `~/swarm` for
  `~/swarm/app/target/release/swarm`, or the `folder` in the setting. If there is none, only GitHub counts.
- Swarm knows its commit if `go build` made it in a normal clone, or dev mode did. Otherwise dev mode says that it does not.
- If it was built with changes that were not committed, they are not in the next one. The files stay as they are.

The folder is only read. No file, branch, setting or open change in it is touched, except for the programs, if that is where they run.

## When a commit does not work

A commit that does not build, whose database update fails, that crashes at the start or does not answer is not tried again,
also not after a restart. The next newer one is. Turning dev mode off and on forgets that, for when the commit was not to
blame: a library that could not be fetched, or somebody who killed the new Swarm in its first seconds, which looks like a crash.

What is in the way of every commit, such as a full disk or a missing `cargo`, is no failure of the commit: Swarm says it and tries again a minute later.

If the new Swarm had updated the database, the one from before comes back with the old program, which refuses a
newer one. No agent went on in between. If something else was saved in those seconds, such as a message, Swarm does not show it, says so, and
keeps that database in `~/.swarm/dev/failed-...`.

## Why nothing gets lost halfway

- Swarm stays the same process, so it is still the one that systemd, the app or a terminal started.
- The new program runs from beside the old one. Whoever starts Swarm in the normal way meanwhile gets the old one,
  and that finds `plan.json` and puts everything back. So it does not matter what is killed when.
- A second process, `swarm dev-watch`, looks at the new Swarm from outside. If that does not answer, it ends it.
- Then somebody has to start the old one. For a service that is systemd, five seconds later with the one that
  `swarm autostart on` makes. A service without `Restart=on-failure` or `always` cannot do that, so there dev mode does nothing and says
  so. Otherwise it is the second process. A Swarm that was started in a terminal then goes on in the background.
- If the second process is killed, the new Swarm starts another one.
- Ending Swarm in the normal way ends it, also in the middle of this. The next start tries the commit again.

## What it does not do

- It runs no benchmarks. A commit that starts and answers is taken, whatever else is broken in it.
- One that breaks only later, or when an agent begins, is not undone. The way back by hand: end Swarm, put
  `~/.swarm/dev/old/swarm` in place, and start it. If there is an `old/swarm.db`, the old program needs that too, and what
  happened since is not in it.
- Without systemd, if Swarm and the second process are killed at once, nobody starts it again. The next start puts all right.
- For about a second Swarm does not answer. A message sent in that moment is refused, and has to be sent again.

| File | What it does |
| --- | --- |
| `internal/dev/dev.go` | the loop: looks, builds, hands over |
| `internal/dev/source.go` | the newest commit, and which one counts |
| `internal/dev/build.go` | builds and tries it |
| `internal/dev/plan.go`, `arrive.go` | going over and back, also when it was cut off |
| `internal/dev/watch.go` | the process that looks from outside |
| `internal/dev/database.go` | the copy to try, and the way back |
| `internal/core/trial.go` | what the new Swarm does with that copy |
| `internal/dev/release.go` | the same for a ready-built Swarm, with a release in place of a commit: [updates.md](updates.md) |
| `internal/core/hold.go` | nothing begins any more, and what runs has a moment to end |
