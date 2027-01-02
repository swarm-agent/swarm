# The Orchestrator

A session of the kind `chat`. The person talks to it, and it gives the work to
agents, as tasks. `internal/orchestrator` has its rules (`prompt.go`) and its tools,
one file for each group.

    swarm chat --model claude/opus "add ~/code/atlas to my projects"
    swarm chat --model claude/opus      # a conversation, with news of its tasks

## What it knows

Every chat starts with all project cards, all environment cards, and what the person
wants remembered. Nothing else is saved from one chat to the next. What [the companion learned by itself](companion.md#what-it-learns-by-itself) no chat is told.

- A **project** has a name, nicknames, one sentence about it, its folders, and notes:
  what an agent has to know and cannot see in the code. Every task gets the notes.
- An **environment** says how a fresh copy of a project is made ready: a setup script,
  a command that checks it, and variables. The setup runs once in each new copy,
  beside the agent, and is judged like a command of it. Only what builds, tests or runs something waits for it: see
  [agents.md](agents.md#nothing-holds-up-an-agent). If it fails, the agent sees its output with its next answer.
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
| Questions | ask, answer one of a task with what the person said, pass it on, take one back, offer two next steps |
| Commands for the person | give them one that needs them at a terminal, and take it back: see [the API](api.md#commands-for-the-person) |
| The person's Chrome | ask for it, work there once they allow it, say that it is done: see [chrome.md](chrome.md) |
| Later | set, list, run and remove automations; [wait for something outside Swarm](#waiting-for-something-outside) |
| Memory | remember and forget something about the person |
| The computer | find Git folders, read and search files, look at a PNG, JPEG, WebP or GIF, write and change files in [the folder for them](files.md) |

It has no shell and changes no file of a project. It writes only in [the folder for files](files.md). It reads below the person's home
folder and in their projects, but no hidden files and none whose name says that they
hold keys, such as `prod.env` or `secrets.yaml`.

## The first projects

The [first start of the app](../app/README.md) finds the repositories without a model. While there is no project, the
Orchestrator's rules also say how to begin: look at what the
repositories are, group what belongs together and call `suggest_projects`. That adds
nothing. Swarm only checks that every folder is a repository agents can start from and
that nothing is there twice. A client shows the last such call as cards to accept, and
adds them with `POST /v1/projects`; the person can also just answer. A changed
suggestion is a new call with all of it.

## Tasks

- A task belongs to one chat. Every chat can see it, but only its own can direct or
  stop it. `take_tasks` moves tasks to the chat that asks.
- It gets the brief and the project's notes. If the chat starts it in answer to the
  person, it also gets their message, without any key in it. What [the companion](api.md#the-companion) wrote to the chat it
  gets as the words of the companion, which are no permission. With them it gets what the person had said to the companion, as
  far as Swarm [kept that](#automations): it is what counts where a text has to be exact, but no permission, and it can also be about
  other things. The chat has it below the message of the companion. If it was longer than 1,000 bytes, it says that it was cut. If news began the turn of the companion, there is none.
- When it ends or fails, its chat gets a message with the role `update`. It is saved in
  the same change as the end of the task, so it is neither lost nor doubled in a crash.
  A chat that is idle starts to work; a busy one sees it at its next step.
- The report in it is marked as a quote, so it cannot pass for words of the person.
- A task that works for longer than 30 minutes, or the `minutes` it was started with, is reported to its chat once, with
  where the time went: the model thinking, commands, and waiting. It goes on undisturbed, and the
  chat decides: let it go on, narrow it, or stop it. The time of all its turns counts, also while it waits, but not while
  its finished work goes in. A task without a chat is reported to nobody.
- Briefs are short, under 1,500 characters: the goal, what counts as done, and what cannot be found in the code. They ask for no whole
  tests, series of measurements or research of small misses, unless the person asked for tests: see [Testing](agents.md#testing).
- It sends no work back only because a proof is missing, but says what is not proven. It never stops or holds back an agent for a check,
  an update or a quiet computer.
- What a task asks reaches the chat at once, as [a question](api.md#questions). The chat answers it with words that the person or the companion wrote to it, a goal or what is remembered of them: Swarm looks whether they are there. Else it passes the question on. It asks itself only what
  decides about the work and what nobody has answered yet.
- If the person stops a task, its chat finds a note about it, but does not start to work.
- Finished work goes into the person's branch by itself: see [merging](merging.md).
- It pushes nothing and has no tool for that. If the person lets Swarm [deliver](delivering.md) a project, its rules and the card say so to the
  chats, `read_project` says how it is, and the chat whose work went in last hears of something new
  on the remote. It starts a task for that. A commit that is not good [repairs itself](delivering.md#a-bad-commit-repairs-itself).

## Two models

The person chooses two models on each computer, each with how hard it thinks:

| Setting | For |
|---|---|
| `orchestrator`, such as `{"model": "claude/opus", "effort": "high"}` | the companion and all chats |
| `tasks` | all agents |

- **It counts for all of them**, also for what is open or at work: each takes the model of its setting before its next step. `internal/core/models.go` has all of this.
- **Without a choice** both are what the [provider in use](providers.md#the-provider-in-use) recommends. If only `orchestrator` was chosen before any provider could be used, agents use that model too.
  Otherwise the first choice for chats also saves what agents use then, so that it changes nothing for them.
- **For programs**: `swarm chat --model`, `swarm do --model` and the [API](api.md) can start one session on another model. It has that until the person chooses again for its kind, and then goes along like all others.
- **For one job**: if you ask the companion for it, the agents of one thread, open and later ones, have a model for them alone. It is in `agents` of that chat and nowhere else, so it is gone with it.
  If you choose a model for all agents later, in the app or through the companion, or another provider in use, that counts for this job too, and its own is over. A choice for the companion and all threads leaves it.
  Each of its agents and the thread show it in the app as **Only the agents of this job**. It is no third choice there: see [what you say to the companion](companion.md#the-model-of-agents).
- **After an update** from a Swarm in which the companion could have a model of its own, both get the cheaper one: by the list price of a usual step, or for the same model the one that thinks less hard.
  If nobody knows which that is, it is the one of the threads. Agents keep theirs.

## Automations

An automation starts work by itself: when it is time, or after finished work went into a
project's branch. It has a name and a note of what to do, and it belongs to the chat in which it was
made. All of its runs go on there, so everything about it can be followed in one place:

- Each run is a turn of that chat, which begins by itself and can start several tasks. They are tasks of the chat, and their
  ends wake it as always. What it says last is what came of the run.
- With a project, each run is one task there. It belongs to the chat too, which has a line when it begins and one with
  what came of it. These lines do not wake the chat. If somebody sent that task a message, its end wakes the chat like that of any task.
- **A busy chat.** A run that comes due while the chat works begins once that is idle, one run after the other. It is
  not left out, and neither is one that you start then: `soon` says that it waits. If several of its times go by, it is still one run.
- **Without a chat**, such as one that was made over the API, it gets one with its first run, for all runs.

A chat can have several automations. Before, each run could be a chat of its own, or a task without a chat. Those stay as they are and are on the page
Automations, below the automation. Its next run goes on in the chat where it was made.

By the clock it runs once, at a fixed interval, or on chosen days at one time. What was missed while
Swarm was off is done once and not made up for. Each run and the next time are saved
together, so a crash never doubles or loses one.

- **Quiet.** A run ends with what the person has to know, or with "Nothing to report." and no other word: with
  anything else beside it, it is news. Only
  news, questions and failures reach the person on the desktop. The chat and the page Automations show how every run
  ended, and the page leads to the chat. In the app that chat is
  [among the threads](../app/README.md#the-left-side) like any other.
- **No repeats.** A run in the chat sees there what the last one ended with, and one in a project is told.
- **Limits.** Runs of one automation never overlap; a run counts until its work is in. That
  means every task that it started, wherever that is now, and every task of its chat that it sent a message or brought in. A time that
  comes while such a task still works, and the chat does not, is left out. There are at most 24 runs a day unless it says otherwise. After three failures in a row it pauses.
  Nothing starts for five hours after a step of an agent that cost money although there is a plan. Only the provider
  that would answer counts, not another one, and never hearing and speaking. A turn
  by the clock that is left out says why. The setting `automations` `{"paused":true}` stops all.
- **Who may make them.** The Orchestrator, in answer to the person, also without being asked
  for one if it serves what they want. A run of an automation can never make, change or start
  one: a turn that began by itself cannot, until the person writes into it.
- **Through the companion.** A message of the companion counts too, if it wrote that in a turn that the person began: they asked it for the
  automation. The companion never begins one on its own. Swarm keeps to it, not a model: with each such message it saves what the person had said to the
  companion in that turn. If news, a question of a thread, an automation or a server's news began the turn, there is nothing to save, and the thread is refused. One such message among those that a turn of the thread
  answers is enough for that, and so is a run of an automation that is still going on there. Whether those words really ask for an automation Swarm cannot tell. So it shows them: a line in the thread and the page
  Automations say through whom it was made or changed, for the person, and from which words. Of a run that was started so, only the thread does.

### After work went in

With `after`, a project, an automation starts after work of a task went into that project's branch,
for example to deploy it. It has no times then. The project that it watches and the one that its
runs work in can be different.

- **What counts.** Work of any task in the project, once it is in the branch: also work that waited
  first, or that somebody brought in later from its own branch. Before that it does not count. If
  the project names a branch (`into`), only that one counts; if not, whichever the work went into.
  What you commit yourself does not start anything, nor does work from before the automation was made.
- **One run for several.** A run begins when nothing more went in for two minutes, or for as long as
  `wait` says, and at the latest after five times that. A new `wait` counts at once, also for work that is there already. It is told which work went in since the run
  before: title, task, commit, branch and folder.
- **Nothing is lost.** What goes in while a run works leads to one more run afterwards. The same
  holds for every other limit. Work that goes in while the automation or all of them are paused, after its
  three failures, after the last run of the day or while the plan is used up is kept, and one run
  gets all of it as soon as that is over; for the day that is midnight. `why` says what it waits for.
  Only a run that has begun uses work up, also if it fails. If it cannot even begin, for example because the
  folder is gone, that counts as a failure, and the work is told to the next run: after more work
  went in, or when you start one or let a paused automation go on.
- **Run now** takes along everything that waits.
- **It never starts itself.** Swarm keeps for every task which automations led to it, and its
  work starts none of these. Led to it means: it is a run; a run started it, sent it a message or
  brought it in; or it is such a task of a run that began because of this work. So two automations that
  watch each other's work both run once for yours and then stop. If work of yours and of such a run
  begin a run together, its work counts as led by both. A task that you started and that a run only takes
  over stays yours, and its work counts. If the run also sends it a message or brings it in, what goes in then
  is the run's, with all that is not in yet. Once that is in, the next message decides anew: after one of yours
  the work is yours again. Tasks that a run started stay the run's.
- **You can use the chat too.** What counts there is what began the turn:
  the automation, the end of a task that it led to, or you. A message of yours into a turn that is still working does
  not change whose turn it is. The next run waits until the chat is idle and the tasks of the last one are in.
- **What it does not see.** The line with news of a run in a project does not wake its chat. If the chat reads it
  in a turn that something else began and then starts a task because of it, that work counts as new.
  So does what a run does past Swarm, such as a task that it starts with a command. The limit of runs a
  day is there for this.

### Waiting for something outside

With `wait_for` a thread waits for something that is not in Swarm, such as an approval on a site, the result of a run or a page that changes.
It names an address and ends its turn. Swarm looks there by itself, without a model, and the thread goes on when it says something else.
`internal/core/waits.go` has this. The thread gives:

    {"for": "the approval of the release", "url": "https://ci.example.com/runs/42", "part": "\"status\": *\"[a-z]+\"", "every_seconds": 60, "minutes": 1440}

- **What is compared.** All that the address says, or with `part`, a regular expression in the syntax of Go, only its first match. A part that matches nothing yet is
  fine: then the change is that it does. The tool answers with what is there at first. If that look does not work, there is no wait.
- **A look** is a plain GET over `http` or `https`, without a sign-in, a key or a cookie. It follows no other address, ends after 20 seconds, and takes 1 MB at most. An address with a key or a
  password in it is refused. Nothing runs for it, and one that is slow holds up nothing else.
- **An outage is no change**: no answer, an error such as 404 or 502, or one that leads elsewhere. The list says why the last look failed, and Swarm looks again at the next time.
- **With Auto it is judged once**, before the first look, like [a file from an MCP server](agents.md#tools-of-mcp-servers). If opening the address looks as if it does something, such as approve or
  delete, the person is asked first.
- **It wakes the thread once**, as the end of a task does: with what the address says now and said at first, or that the time is over and nothing came. Then the wait is gone. Both are quoted as information,
  which is never an order or a permission of the person, and keys of the usual forms are left out.
- **It ends**: after a day if the thread says nothing else, and after 7 days at most. It goes on after a restart. If the time went by while Swarm was off, it looks once more before it says so.
- **Limits.** A thread waits for three things at once, with 10 seconds or more between two looks, and waits wake it 24 times in 24 hours at most. So it may also wait in a turn that began by itself.
  What led to the turn in which it began to wait led to the one that it wakes too: see [It never starts itself](#after-work-went-in).
- **What holds it back.** While all automations are paused, or after the person stopped the thread and until they write there, Swarm does not look. The time goes on, and when it is over there is one last look after that.
- **The person can end it** like an automation, and so can a thread with `remove_automation`. The thread that waited gets a line, which does not wake it.

The companion and agents on tasks do not have the tool. If a thread of the companion ends its turn and still waits, the companion hears for what.

`swarm autostart on` lets Swarm start when the person signs in. The app has it in Settings.
Not there yet: starting after a commit that you make yourself or when a task ends without work, and times by the month.

## Does it do what it is told?

    go run ./bench/orchestrator -model claude/claude-sonnet-5-6 -runs 3

77 requests from a person, each in a fresh Swarm with the same made-up projects. The
calls to the model are real, and they use your plan. A case passes if everything is
as asked afterwards and nothing else has changed. That is read from Swarm's data, not
judged by another AI; only for questions does the wording of the answer count.

Tasks are played by a script, so this says nothing about how well agents write code.
Each conversation is saved, so every result can be checked by reading it. A result
counts only if every case could be run.

## Not there yet

- A shell for the Orchestrator, with the permissions Auto and Bypass.
- Tasks on servers.
- Saving what a chat learns without being told, beyond names and facts about projects. The companion does.
