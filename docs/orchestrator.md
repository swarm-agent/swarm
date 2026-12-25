# The Orchestrator

A session of the kind `chat`. The person talks to it, and it gives the work to
agents, as tasks. `internal/orchestrator` has its rules (`prompt.go`) and its tools,
one file for each group.

    swarm chat --model claude/opus "add ~/code/atlas to my projects"
    swarm chat --model claude/opus      # a conversation, with news of its tasks

## What it knows

Every chat starts with all project cards, all environment cards, and what the person
wants remembered. Nothing else is saved from one chat to the next.

- A **project** has a name, nicknames, one sentence about it, its folders, and notes:
  what an agent has to know and cannot see in the code. Every task gets the notes.
- An **environment** says how a fresh copy of a project is made ready: a setup script,
  a command that checks it, and variables. The setup runs once in each new copy,
  before the task's first command, and is judged like a command of the agent. If it fails, the agent
  sees its output with the answer of that command.
- Removing a card never touches a file.
- Keys of the usual forms, and addresses with a password in them, are refused in cards,
  briefs and notes. This finds what looks like one, not every secret. What the person
  types into a chat is saved there as it is.

## What it can do

| | |
| --- | --- |
| Projects | read, suggest, add, change, remove; make a new repository |
| Environments | read, add, change, remove |
| Tasks | start, list, read, message, stop, take over from another chat, bring in work that stayed out |
| Later | set, list, run and remove automations |
| Memory | remember and forget something about the person |
| The computer | find Git folders, read and search files |

It has no shell and changes no file of a project. It reads below the person's home
folder and in their projects, but no hidden files and none whose name says that they
hold keys, such as `prod.env` or `secrets.yaml`.

## The first start

While there is no project, its rules also say how to begin: look at what the
repositories are, group what belongs together and call `suggest_projects`. That adds
nothing. Swarm only checks that every folder is a repository agents can start from and
that nothing is there twice. A client shows the last such call as cards to accept, and
adds them with `POST /v1/projects`; the person can also just answer. A changed
suggestion is a new call with all of it.

## Tasks

- A task belongs to one chat. Every chat can see it, but only its own can direct or
  stop it. `take_tasks` moves tasks to the chat that asks.
- It gets the brief and the project's notes. If the chat starts it in answer to the
  person, it also gets their message, without any key in it.
- When it ends or fails, its chat gets a message with the role `update`. It is saved in
  the same change as the end of the task, so it is neither lost nor doubled in a crash.
  A chat that is idle starts to work; a busy one sees it at its next step.
- The report in it is marked as a quote, so it cannot pass for words of the person.
- If the person stops a task, its chat finds a note about it, but does not start to work.
- Finished work goes into the person's branch by itself: see [merging](merging.md).

The setting `tasks`, such as `{"model": "claude/sonnet"}`, says which model tasks use.
`orchestrator` does the same for new chats. Without them, a new chat uses what its
provider recommends for `orchestrator`, and its tasks what is recommended for `tasks`.
The tasks of a chat on any other model use the model of the chat.

## Automations

An automation starts work by itself when it is time. It has a name, a note of what to do,
and one of three ways to run:

- with a project, each run is a task there;
- with `same`, its chat goes on, for a reminder or to keep an eye on something;
- otherwise each run is a new chat, which can start several tasks.

It runs once, at a fixed interval, or on chosen days at one time. What was missed while
Swarm was off is done once and not made up for. Each run and the next time are saved
together, so a crash never doubles or loses one.

- **Quiet.** A run ends with what the person has to know, or with "Nothing to report." Only
  news, questions and failures reach the person: on the desktop, on the page Automations, and
  as a line in the chat where it was made. That line does not wake the chat.
- **No repeats.** Each run is told what the last one ended with.
- **Limits.** Runs of one automation never overlap; a run counts until its work is in. There
  are at most 24 runs a day unless it says otherwise. After three failures in a row it pauses.
  Nothing starts for five hours after a step that cost money although there is a plan. A turn
  that is left out says why. The setting `automations` `{"paused":true}` stops all.
- **Who may make them.** The Orchestrator, in answer to the person, also without being asked
  for one if it serves what they want. A run of an automation can never make, change or start
  one.

`swarm autostart on` lets Swarm start when the person signs in. The app has it in Settings.
Not there yet: starting after a commit or when a task ends, and times by the month.

## Does it do what it is told?

    go run ./bench/orchestrator -model claude/claude-sonnet-5-6 -runs 3

73 requests from a person, each in a fresh Swarm with the same made-up projects. The
calls to the model are real, and they use your plan. A case passes if everything is
as asked afterwards and nothing else has changed. That is read from Swarm's data, not
judged by another AI; only for questions does the wording of the answer count.

Tasks are played by a script, so this says nothing about how well agents write code.
Each conversation is saved, so every result can be checked by reading it. A result
counts only if every case could be run.

## Not there yet

- A shell for the Orchestrator, with the permissions Auto and Bypass.
- Tasks on servers.
- Saving what it learns without being told, beyond names and facts about projects.
