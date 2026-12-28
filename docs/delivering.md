# Checked work goes to a remote

Swarm can put the work of a project on a branch of a remote, such as GitHub, by itself, and only
commits that your own check found good. It is off until you turn it on for a project, in the
app's settings under **Projects** or with

    swarm deliver on --project shop --check "make test" \
        --remote git@github.com:me/shop.git --branch main --key ~/.ssh/shop
    swarm deliver        # how it is; so does swarm status
    swarm deliver off

| | |
| --- | --- |
| `--check` | a line of shell. It runs in a fresh folder with the commit; the code 0 is good, and nothing else |
| `--remote` | the full address, not a name such as `origin`. One with a login in it is refused |
| `--branch` | the branch there. If there is none yet, it is made |
| `--key` | the path of an SSH key without a passphrase. Swarm only looks whether the file is there; `ssh` reads it. Without one, `ssh` takes what it always does |
| `--from` | the branch here. Without it: the one that finished work of the project goes into, or else the one with the same name as there |
| `--folder` | which repository, if the project has several |
| `--minutes` | the most that a check may take, 60 if you do not say |

What you leave out stays as it was. Each Swarm has its own setting, so turn it on in one computer only for
the same branch. While it is off everywhere, there is no process, no folder and no request to the network.

`internal/deliver` does it: `step.go` decides what comes next, `check.go` finds out whether a commit is good.
`internal/repo/remote.go` is all that talks to a remote.

## What happens

1. After work went in, and every 30 seconds for commits of your own, Swarm looks at the newest commit of the branch here.
2. It asks the remote what its branch has. If that has something that is not here, nothing is pushed, see below.
3. It runs the check on that commit. Work that goes in meanwhile does not end the check: the newest commit is next.
4. If the commit is good, Swarm asks the remote once more, and pushes exactly this commit. Only forward, never with
   force, and no other branch or tag.
5. The hooks of your repository run for the push, such as `pre-push`. It is the only thing that Swarm does with them on.

The check gets a repository of its own, which reads the objects of yours and cannot change them. It is on the branch
`--from`, and `@{upstream}` is what the remote has, so `git log @{upstream}..` is what is new. `$TMPDIR` is deleted
with it. Submodules and files of Git LFS are not there; a check that needs them can fetch them.

## Good, bad, and no answer

**Only the code 0 is good.** Nothing is ever pushed after another one. But a commit is only called bad
if its check came to its own end. These say nothing about the commit, and no agent is sent to fix it:

- the command, or something it calls, is not there or cannot be run (126, 127)
- it was killed, for example for its memory (137, 143, or a last line that says so)
- the disk: less than 2 GB free before, less than 1 GB during the check, or a program in it said that there was no room
- the check says so itself: it writes why into the file that `$SWARM_NOT_CHECKED` names. The code cannot say
  it, because `go run`, `npm` and `make` turn every code into their own. `cmd/check` does this for NOT CHECKED

What can pass by itself is tried three times, over about six minutes. Then, or at once if trying again changes
nothing, you get a notification, and Swarm waits for a newer commit or for you.

**A bad commit** goes to the Orchestrator chat whose work went in last, with the end of the output and a list of what is
new. It has it fixed. Without such a chat you get a notification. The same commit is not checked again.

**A check that takes too long** is ended. That is not called bad, because it can have other reasons; the chat and you
are told. It counts among the three.

**After three commits in a row** that were not good or took too long, Swarm stops, and you get a notification with the reason. It goes on
when you say so: **Try again** in the app, or `swarm deliver on`.

## While agents work

Commands of agents can make a check late, and one that measures time then fails for nothing. So:

- The first try runs beside them, and holds none of their turns. On Linux it gets half of the processors, and the disk only when no
  other program wants it. Swarm runs one check at a time, for all projects. If it is good, it is good.
- If it is not, there may be newer work by then. That is checked instead, as it has the same fault in it, or the repair. This happens at most
  twice in a row. If the newer one is bad too, its message also names the first commit that failed.
- Otherwise it is done once more, with all processors that commands get, and only this second answer counts. It takes a moment in
  which no command of an agent runs, and new ones wait until it is over.
- **Nobody waits before that moment.** The check looks for it as long as the first try took, but at least 10 seconds and at most 10 minutes. If some
  command always runs, the second try runs beside them and counts too. So there is always an answer. A good commit can then be
  called bad because it was late, and the message says that commands ran beside it. A bad one is never pushed.

**The second try can do less than the first.** Both have the same folder `$SWARM_AGAIN`, which is empty at first and gone after the second. A check
that writes there what was good, and keeps there what it has built, only has to repeat what was not good. `cmd/check` does that: see
`cmd/check/again.go`. One that does not know the folder does everything twice.

Nothing is cut off, and the time that a command may take begins with its turn. A second try alone costs the agents one
wait for commands that build or test, as long as that try takes, at most `--minutes`. They are [told so and go on](agents.md#nothing-holds-up-an-agent): thinking,
reading, editing and commands that only look or edit go on as always.

What this cannot see: programs that are not commands of this Swarm, such as yours, or another Swarm.

## The remote has something new

Then the chat is told once, with the number of the commit. That is already in your repository, under
`refs/swarm/remote/`, so an agent can run `git merge` in its copy without a network or a key. This is the only merge that Swarm keeps
as one: the result has both as parents. When it is in, it is checked like everything else, and pushed.

Swarm looks again after 15 minutes, or when something new went in.

## When the remote does not take it

- **It cannot be reached:** tried again after 15 seconds, 1, 4 and then every 15 minutes. After the fourth time you get a notification.
- **It lets nobody in** (the key is wrong, the server is unknown to `ssh`, the repository is not there): you get a
  notification. Tried again with a newer commit, or when you say so.
- **It refuses the push**, or your hook does: the same.
- **The key file is gone:** you get a notification, and it goes on when the file is back.

## If Swarm is ended halfway

What was found out is saved before anything is done with it. The next Swarm asks the remote what it has: a commit that
arrived is noted, one that was good and did not arrive is pushed without another check, and a check that was cut off
is made again. A check or a push that runs also keeps [dev mode](dev.md) waiting. **Stop all** stops agents, not this.

## Who can change it

Only you. The setting is not on the project's card, and no tool of the Orchestrator reaches it. Swarm refuses a change that comes
from a command of an agent or from a check, with Auto and with Bypass, by any way that [Who speaks](agents.md#who-speaks) does not list as open.

**This is no wall.** Commands of agents run as you, on your computer, and nothing here keeps in one that wants out:

- With **Auto**, a model looks at each command that is not plainly harmless, and lets a push, a change of how Swarm delivers, or one of your
  hooks and Git settings wait for your OK. It can be wrong, and it does not see what a script of the project does.
- With **Bypass**, nothing looks. An agent could have another program, such as `cron`, change the setting for it, end Swarm and
  change its database, read a key that you can read, or push with your own logins.
- In both, **the check is part of what is checked**. It runs unseen as you, and an agent that weakens it, or the tests that it runs, gets anything
  through as good. Swarm does nothing about that.

If that matters, protect the branch on the server, and use a key that can write to this one repository only.

## What it does not do

- It delivers one branch to one branch for a project, and opens no pull requests.
- It does not take back what was pushed.
- It checks the newest commit, not each one. What is pushed was checked; commits below it may have been bad.
- If somebody moves the branch of the remote back, the next good commit brings all of it there again.
- On a Mac, Swarm cannot tell whose command wants to change the setting.
