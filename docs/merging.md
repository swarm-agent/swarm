# How finished work gets into your branch

By itself. When a task is finished, Swarm brings its work into the branch that was open
in your folder when the task started, usually `main`. Nobody has to say "merge", and a
task counts as done only when its work is in. All of this happens on your computer. Nothing is
pushed, unless you turn on that Swarm [delivers checked work](delivering.md) of a project.

`internal/repo/land.go` does it with Git, `internal/core/land.go` decides what happens next.

- The work of one task is one commit on top of your branch, in your name. Afterwards the
  task's own branch is deleted. Its conversation stays.
- Work is brought in one after the other in each repository, so the branch only moves ahead.
- If your folder has the branch open, its files change too. If it does not, only the branch
  moves.
- Hooks of the repository do not run. To do something with work that is in, such as deploying it,
  let an [automation](orchestrator.md#after-work-went-in) start after it.

## What is yours is safe

Swarm never overwrites a change that you have not committed, nor a file that Git does not
know or ignores. If a task changed the same file, its work waits, the Orchestrator tells
you which file is in the way, and it goes in within seconds once that is committed or gone.
The same goes for a rebase or merge that you are in the middle of.

## Work that does not fit

Two agents can change the same lines. The first to finish gets in. The second gets its work
back, on top of the newest state and with both sides of each clash, settles it, tests again,
and ends again. You see nothing of that but a task that takes a little longer.

- While one agent settles a file, finished work that changes the same file waits for it. Of
  50 agents that change one line, each settles once, and not 50 times. All others go on.
- After three times in a row the task fails and says which files are open. Nothing of it is in
  your branch. A message to the task lets it try again.

## Work that the quick part of a check refuses

If Swarm [delivers](delivering.md#the-quick-part) the branch and its check has a quick part, that looks at the commit before it goes in. If it says
no, nothing goes in, and the agent gets its work back at once, with why. This and work that does not fit count together: after three
times in a row the task fails.

## When work stays out

Its branch, `swarm/...`, keeps it, and a message to the task or `merge_task` brings it in.

- The agent has asked [a question](api.md#questions) that is still open, or given you [a command](api.md#commands-for-the-person) that has not run. The answer, or its end, lets it go on.
- The agent says that it could not make it work. It has the tool `not_done` for that.
- The task failed or was stopped.
- No branch was open in the folder.
- The project says so.

## Settings of a project

Tell the Orchestrator. On the card they are:

| | |
| --- | --- |
| `into` | the branch that finished work goes into, such as `dev`; empty for the one that is open |
| `by_hand` | finished work stays on its branch until you ask for it |

## What it does not do

- Swarm does not test the branch after merging. Each agent tests its own work, but two changes
  that fit as text can still break each other. Your own check does, if you let Swarm [deliver](delivering.md).
- Commits that an agent makes in its copy count only as files, also merges. The one exception is a merge of
  what a remote [has and you do not](delivering.md#the-remote-has-something-new).
- It does not open pull requests.
- It needs Git 2.38 or newer. An empty file `swarm.lock` in the repository's `.git` keeps two
  Swarms from merging at the same time.
- Merge drivers and filters that you have set up in Git run as they do when you merge yourself.

`go run ./bench/merge` checks all of this with a script instead of an AI: your open changes, a
rebase, clashes, 160 tasks at once, and Swarm killed 20 times while work goes in.
