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
| `--quick` | a line of shell for what no later commit can repair, before work goes in: see [The quick part](#the-quick-part). Without it, or with `""`, there is none |
| `--remote` | the full address, not a name such as `origin`. One with a login in it is refused |
| `--branch` | the branch there. If there is none yet, it is made |
| `--key` | the path of an SSH key without a passphrase. Swarm only looks whether the file is there; `ssh` reads it. Without one, `ssh` takes what it always does |
| `--from` | the branch here. Without it: the one that finished work of the project goes into, or else the one with the same name as there |
| `--folder` | which repository, if the project has several |
| `--minutes` | the most that a check may take, 60 if you do not say |

What you leave out stays as it was. Each Swarm has its own setting, so turn it on in one computer only for
the same branch. While it is off everywhere, there is no process, no folder and no request to the network.

`internal/deliver` does it: `step.go` decides what comes next, `check.go` finds out whether a commit is good, `mend.go` has a bad one repaired,
`search.go` finds the one that broke it, `quick.go` runs the quick part.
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
if its check came to its own end. These say nothing about the commit, and no repair begins:

- the command, or something it calls, is not there or cannot be run (126, 127)
- it was killed, for example for its memory (137, 143, or a last line that says so)
- the disk: less than 2 GB free before, less than 1 GB during the check, or a program in it said that there was no room
- the check says so itself: it writes why into the file that `$SWARM_NOT_CHECKED` names. The code cannot say
  it, because `go run`, `npm` and `make` turn every code into their own. `cmd/check` does this for NOT CHECKED

What can pass by itself is tried three times, over about six minutes. Then, or at once if trying again changes
nothing, you get a notification, and Swarm waits for a newer commit or for you.

**A bad commit** is repaired by itself, see below. The same commit is not checked again.

**A check that takes too long** is ended. That is not called bad, because it can have other reasons, so nothing repairs it: you get a
notification, and Swarm goes on with the next commit.

## The quick part

Every new commit is pushed, not only the newest. So a key in a new line stays public, also if the next commit removes it, and a check
that refuses that can never be good again once the commit is in your branch. No repair helps then, and taking the work out does not either.

`--quick` is for exactly that. It is a line of shell of its own, and `--check` should look for the same.

    swarm deliver on --quick 'sh keys.sh'

- **When:** after a task is finished, before its work goes into the branch, on exactly the commit and the message that would go in.
- **What it gets:** `$SWARM_COMMIT` is that commit. It looks at this one alone, such as with `git show "$SWARM_COMMIT"`; if it is a merge of what the
  remote has, only at what the merge itself changes. The files around it are **those of the branch before the work**, not those of the commit. So
  work that changes the rule is judged by the old one.
- **How it says no:** it writes why into the file that `$SWARM_REFUSED` names. **A code alone is not a no**, because `make`, `go run` and `npm`
  give the same one if the rule is missing or does not build. With a tool that only has a code, such as gitleaks:

      gitleaks git --exit-code 3 --log-opts="-1 $SWARM_COMMIT"; [ $? != 3 ] || echo "gitleaks found a key" > "$SWARM_REFUSED"

- **What is shown** is only that file, never what the command prints. Swarm leaves out what `internal/keys` knows: keys, passwords, mail addresses and
  home folders. It cannot know what else is private for you, so the rule should write the file and the line, and not what it found.

**If it says no**, nothing goes in. The agent hears why at once, and goes on in its copy. Its work goes in as one new commit, so its earlier
one never comes in below that. After three times in a row, together with work that did not fit, the task fails and its work stays on its own
branch. If only the title of the task is refused, which the agent cannot change, the message is "Finished work".

**No answer is not a no.** If it is not there, was killed, takes more than 30 seconds, or ends with another code than 0 without a reason, the
work goes in, and the whole check decides. You get one notification about that, not one for each work.
If it takes too long twice in a row, no work waits for it in the next 10 minutes.

**If such a commit is in the branch all the same**, such as one of your own, Swarm finds it before it runs the whole check: it runs the quick part on
each new commit that the remote does not have, with the files of the newest one. Then it begins no repair and no search, takes nothing out, and pushes
nothing. One message says which commit it is and why: to the chat whose work it is, which asks you, or else to you as a notification. It does not come
again for newer commits. `swarm deliver` and the settings go on showing it. The history of the branch has to be rewritten without it, and only you decide
that. Once the commit is gone, Swarm goes on by itself. If a changed rule no longer refuses it, that counts too.

If there is no branch on the remote yet, it looks only at the newest commit.

### For this repository

`go run ./cmd/check -quick` looks at the new lines and the message of one commit with the same list as the whole check. The person turns it on once,
when a Swarm with this runs and the branch has this commit:

    swarm deliver on --quick 'go run -trimpath ./cmd/check -quick "$SWARM_COMMIT"'

With several projects that deliver, `--project` says which.

## A bad commit repairs itself

Swarm starts a task on top of the newest commit, with the end of the output, the commits that are new and the check command. It belongs
to no chat, and neither you nor a chat has anything to do. `internal/deliver/mend.go` decides this, `internal/core/repair.go` saves it.

- **One repair at a time** for each project. Nobody else stops: newer commits go on being checked, and one that is good is
  pushed, also while the repair still works.
- **If the repair asks you something**, it goes on with your answer. Until then no other begins, also not with **Try again**, and no work is taken
  out. The line of the delivery names the task that waits. If its question ends without an answer, also because you stop the task
  while it waits, it counts as a repair that did not finish, see the next point.
- **If its work is in and the check is still bad**, or it failed, changed nothing or did not finish, a second task gets the newest output and the
  report of the first.
- **If that does not help either**, the work that broke it is taken out: one new commit undoes it, together with the repairs that did not help.
  History stays as it is, and what came after stays too. The agent that made the work gets it back, with the output and the command that puts it into its
  copy again. Its chat finds a line but does not start to work, and you get one notification. After the third time for the same
  task its agent does not go on by itself.

**Which work broke it** is clear if it was the only new commit since the last one that the check found good. If several were new, Swarm
searches once both repairs did not help: it runs the check on the commit in the middle, then in the middle of the half that is left, until a bad
commit stands right on a good one. That takes 2 checks for 4 commits and 5 for 32. Only that work is taken out, all other stays.

- **The newest commit goes on being checked.** The search and the newest commit take turns at the one check, so a newer commit waits for one
  check of the search at most, and for those of other projects as always. If it is good, it is pushed and the search is over.
- **A commit between without an answer is not called bad.** It is tried three times, as above. After that, or if it is out of time, the search
  ends without an answer.
- **It finds one.** If two pieces of work broke the check, each for itself, it takes out one of them. If the check is still bad then, two repairs
  begin again, but Swarm does not search a second time before a commit was good.

**Nothing is guessed.** Nothing is taken out if the quick part refuses the commit that would do it, as that can bring a removed line back. The same if the search came to no answer, if no commit was found good before, or if the commit that was found is yours, or
its task has put in more work since. The same goes if it cannot be undone cleanly, because newer work changed the same lines, or if it is a merge of what the
remote has. Then you get one notification, with the commit if one was found, nothing is pushed, and Swarm goes on with the next
commit: if that is bad too, two repairs begin again. **Try again** in the app, or `swarm deliver on`, does the same at once.

If files that you have not committed are in the way of taking it out, you get a notification, and Swarm tries again every 30 seconds.

**A repair is a task like any other.** Risky commands wait for your OK, and in a project that keeps finished work on its
branch it waits there for you. As nobody asked for it, it begins only when an [automation](orchestrator.md) could: not while all are paused, and not
when it would cost money although you have a plan. You get a notification then. If you stop it, no other begins before a newer commit is bad. **Stop all** also pauses
automations if there are any, and with them new repairs.

## While agents work

**Nobody waits for a check.** It runs beside the commands of agents and holds none of their turns. It has the same
share of the processors and the disk as one command of an agent. So it also comes to an end while many agents work, and
slows their commands as one more command would. Swarm runs one check at a time, for all projects. It only waits itself,
for up to 2 minutes, until there is memory.

It runs once, and its answer counts. So the check should not measure time: other programs can make it late, and then
a good commit is called bad. A check that takes too long for that reason is ended after `--minutes`.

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
is made again. An update by [dev mode](dev.md) does not wait for either. **Stop all** stops agents, not this.

A repair is saved together with the note that it began, so there is never a second one for the same, and it goes on like every task.
The commit that takes work out is noted before the branch moves; the next Swarm looks whether it is there, and only then gives the work back, once.
Each answer of a search is saved too, so the search goes on from there, and only the check that was cut off is made again.

## Who can change it

Only you. The setting is not on the project's card, and no tool of the Orchestrator reaches it. Swarm refuses a change that comes
from a command of an agent or from a check, with Auto and with Bypass, by any way that [Who speaks](agents.md#who-speaks) does not list as open.

**This is no wall.** Commands of agents run as you, on your computer, and nothing here keeps in one that wants out:

- With **Auto**, a model looks at each command that is not plainly harmless, and lets a push, a change of how Swarm delivers, or one of your
  hooks and Git settings wait for your OK. It can be wrong, and it does not see what a script of the project does.
- With **Bypass**, nothing looks. An agent could have another program, such as `cron`, change the setting for it, end Swarm and
  change its database, read a key that you can read, or push with your own logins.
- In both, **the check is part of what is checked**. It runs unseen as you, and an agent that weakens it, or the tests that it runs, gets anything
  through as good. Swarm does nothing about that. The same goes for the quick part once a weaker rule is in the branch; only the work that brings it
  is still judged by the old one.

If that matters, protect the branch on the server, and use a key that can write to this one repository only.

## What it does not do

- It delivers one branch to one branch for a project, and opens no pull requests.
- It does not take back what was pushed.
- It never rewrites the history of your branch.
- It checks the newest commit, and others only to find the one that broke it. What is pushed was checked; commits below it may have been bad.
- If somebody moves the branch of the remote back, the next good commit brings all of it there again.
- On a Mac, Swarm cannot tell whose command wants to change the setting.
