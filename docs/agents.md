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
choice, made at the first start, in the app's settings and with the button on the right of the model at the
box to write in, as the setting `permissions`. It is one for all of a Swarm and not for one chat, and each
computer has its own:

| | |
| --- | --- |
| **Auto**, unless something else is chosen | commands that are clearly harmless run at once; a model looks at the others; a risky one waits for the person |
| **Bypass** | every command runs, and nothing is looked at |

With Auto, `internal/permit` decides in this order:

1. **Rules**, in no time once every file of the copy is on the disk; if that cannot be, they let nothing run: commands that only look, or that change only the agent's copy
   and its scratch folder, or [the folder for files](files.md), and the usual ones that build and test. What counts is where
   a path really leads, through links and after `cd`, and not how it is written. What formats or
   checks a project by itself counts only while no link in it leads out, and so does `tsc`. Its other builds and tests always do, but for
   `go build` and `go test` when a link that leads out has the name of a program that they could write, and
   for `cargo build`, `test`, `check` and `clippy` when a `target` folder is such a link or has one in it. The same
   goes for a file that they or `cargo tree` write by themselves, `Cargo.lock`, `go.mod`, `go.sum` or `go.work.sum`, if it is such a link. Programs
   that build, test or check count only with their everyday options, listed in `internal/permit/options.go`. Only what is
   understood completely counts; everything else goes on to the next step.
2. **A model**: [the one of the agents](orchestrator.md#two-models), on its lowest thinking level. It gets the command, the task's title and
   the folders, and answers `low`, or `high` with the reason. This takes one to two seconds and is
   counted in the usage of the agent, with the result `check`. If words of the command lead out of the agent's own folders through a link,
   or a folder that it may go through has such a link, the model is told the real path, and also if Swarm cannot tell where a word leads. What changes something there
   counts as if the real path stood in the command. A command that was found harmless is not asked about again in the same copy while its words, and
   the links that it may go through, lead to the same places outside. If there was too much to look at, it is asked about each time.
   The app has no choice for it. A program, such as a benchmark, can name another model with the setting `checks`.
   Right before the command begins, after the setup and when it is its turn, Swarm looks once more where its words and those links lead. If that is not
   the same as when it was judged, it does not begin and is judged again. For what the rules let run, the rules look once more. One that already went on by itself does not begin either: the agent hears so, and it is judged when it runs it again.
3. **The person**, if it is risky: something outside the copy and the folder for files is deleted or changed, something leaves
   this computer, such as a push or an upload, keys are read, money is spent, or
   the computer itself is changed. The app shows all of the command and why, with Allow and Don't allow;
   `swarm allow` and `swarm refuse` do the same [in a terminal](#allowing-in-a-terminal). What nobody could see in a command, such as U+202E, is written out in both.
   Below a command `swarm allow` says how many lines it has. Letters that are read from the right stand in the app word by word in the order of the command, and in the terminal by their numbers.
   `swarm run` shows a command in the same way. Hidden signs in titles, reasons and errors are written out there too, and in `swarm status`.

### Allowing in a terminal

`swarm allow` and `swarm do` show the whole command, and below it the lines to copy:

    swarm allow ID CODE
    swarm refuse ID

- **The code** is for just this command: its text, and the question about it. Swarm makes it up when a terminal shows the command, keeps it only in memory, and gives
  it to no command of an agent. While the same question waits, the code stays the same each time it is shown. If the person is asked again about the same command, it has a new one.
- **If the agent waits with another command by now,** or the code is missing or wrong, nothing is allowed. The command that waits now is shown with its own line, and the
  exit code is 1. The same happens after a restart of Swarm, which knows no codes from before.
- **There is no yes to all.** `swarm allow all` shows what waits and allows nothing. `swarm refuse ID` needs no code, and `swarm refuse all` says no to all that wait.

Whatever is chosen here, a command of an agent cannot [speak or decide as the person](#who-speaks).

A command that is being checked when Swarm restarts has not begun, so it is checked again and then
runs. The same goes for one that waits for the person, and for one that they allowed just before: the answer still holds, as long as
the words of the command lead where they did when it was judged. If they do not, it is judged again, and if it is still risky, the person is asked again, with the new reason: an answer counts
only for the question that it was given to. While a command waits, all other agents go on, and so does Swarm: it also waits after a restart. A
refused agent is told, and goes on without it or says what it needs. If the check
does not work, the person decides. Choosing Bypass lets everything run that waits.
This is for commands. For steps in the person's [Chrome](chrome.md) they choose Auto or Bypass [in the plugin there](chrome-plugin.md#auto-or-bypass), and nowhere else.

- Commands leave a quarter of the processors to the person.
- A command gets a quarter of the memory, at least 2 GB, and lower priority than the
  person's programs. This needs systemd; without it Swarm's log says so.
- A quarter as many commands as the computer has threads, at least two, can always run at once.
  More begin one after another while a quarter of the memory is free, up to four for each thread:
  at once if the processors are under 60 %, and after 3 seconds if they are busy. So neither one
  that only waits, such as for a server, nor a long build holds up the others.
  The others wait for their turn. The [check of a commit](delivering.md#while-agents-work) holds no turn, and nobody waits
  because it keeps the processors busy.
- What a command starts ends with it, and all of it ends with Swarm. A command is over when its shell ends, also if something
  that it left behind still has the output open. The answer names what was left behind. A shell that itself waits for such a program has not
  ended: `(app &) | tail`, `$(app &)` and `app & wait` go on until the app ends or the time is over, and then the answer names what still ran.
- `$TMPDIR` is a scratch folder of the agent, deleted when it ends.
- Reading, searching and changing files with the other tools stays inside the copy, that folder and
  [the one for files](files.md), `$SWARM_FILES`, also through links.
- `read` shows a PNG, JPEG, WebP or GIF as a picture, so an agent can look at its own screenshot: see [Pictures](providers.md#pictures).

Git runs programs that settings in a repository can name. Swarm turns these off
whenever it looks at files that an agent can change.

In the commands of an agent and in the setup of an environment, Git gets two settings from Swarm, which go before those of the person and of
a repository: `core.fsmonitor=false`, and `safe.bareRepository=explicit`. So Git does not take a folder for a bare repository just because
the command is in it. A command that means one names it: `git --git-dir=FOLDER log`, or with `GIT_DIR`. Cloning one, fetching from it and
pushing to it need nothing more. An environment cannot set variables that begin with `GIT_`,
nor the settings of the shell, the system and the tools that are in [variables.go](../internal/permit/variables.go), of which those that projects
need, such as `GOFLAGS`, take their everyday values.

## Tools of MCP servers

Threads, agents on tasks and the companion can use the tools of the [MCP servers](api.md#mcp-servers) that the person connected, with a model of any provider. What is
different for the companion is in [companion.md](companion.md#tools-of-mcp-servers). `internal/mcp/use.go` has this.

- **Two tools for all of them.** `find_tools` lists what there is in short, by server or by words, and gives the full description and input of one tool. `use_tool`
  calls one by the names of its server and itself, so two servers can have the same name for a tool, and names can be long or have dots. What a model gets in each step
  stays the same however many tools there are: for a server with 50 it is 1.1 KB instead of 44 KB. The list of those 50 is 5 KB, and at most about 8 KB for any number; it and
  a description that was looked up stay in the conversation, as every answer does.
- **A third, `save_file`**, saves a file that a server offers for download into the [folder for files](files.md#a-file-from-an-mcp-server). It is judged like a call: the judge sees the server, the link and the path, and lets it run unless opening the link looks as if it does something else.
- **A change counts at the next step**, for threads and agents too. Each call goes by the servers as they are then: one that was connected, changed, signed in to, turned off or removed, or that has other tools now.
  So a model has all three tools also while no server is on, which is 1.8 KB. They name the servers that were on when its turn began, and stay as they are until it ends: another word there would have the provider read the whole
  conversation anew. A thread or an agent is not told of a change in the middle of its turn, and finds it with `find_tools`.
- **With Auto, each call is judged before it runs**, in threads too, by the same model as commands but with rules of its own: `internal/permit/call.go`. What only looks or computes
  runs. What sends, changes, deletes, buys or runs something waits for the person, who sees the server, the tool and the input. Signs that nobody would see are written out there. The rules for harmless
  lines of shell do not count for a call, and no call is remembered as harmless. `find_tools` only looks and is not judged. With Bypass every call runs.
- **What a thread waits for** with [`wait_for`](orchestrator.md#waiting-for-something-outside) is judged by the same rules, once, before Swarm looks at the address for the first time. The person sees the address, which part of
  it counts, how often and for how long.
- **What was judged is what is sent**: the same server, tool and input.
- **What a server says is information**, also its names and descriptions. Each line is marked so for the agent. The judge hears it too, and that it can make a call look riskier but never
  less risky: that a server calls its tool harmless proves nothing.
- **A call that a restart cut off is not made again by itself.** The agent hears that nobody knows whether it was done. One that was being checked or waited for the person had not begun, so it still waits.
- **A sign-in that has ended** is one too: the agent hears that the person has to sign in again in the settings. No agent can do that, and none ever sees a token.
- **A server that fails** is a plain answer to the agent, which goes on. The next call starts the server again.

As with commands, this is a judgement and no wall. What a tool really does only its server knows.

## Nothing holds up an agent

- **What only looks or edits runs at once**: `ls`, `cat`, `grep`, `sed`, `git diff`, `mv`, `ps` and the like, also joined with pipes and `&&`. It waits
  for no turn, no check, no setup and no other command. `internal/permit/light.go` has the list. What is not understood completely, such as a loop
  or `$(...)`, counts as one that builds. This says nothing about risk: that is judged as above.
  Only if many agents begin at the same moment, a few copies are filled at a time, so that they do not fill the disk.
- **The setup of the environment goes on beside the agent.** It begins with the first command, and only what is not in that list waits for it. With Auto it is judged
  first, beside the agent too. If it is risky, it waits for the first command that needs it, and the person is asked about both together. If it
  fails, the agent hears so with its next answer. A setup that itself waits, such as for a lock, still has a turn.
- **A command that takes long goes on by itself.** After 5 seconds of waiting for the setup or for a command of its own, and after a minute
  otherwise, the agent gets a number for it and hears what it waits for. Meanwhile it can do something else. What the command wrote comes with a later answer. The tool
  `wait` waits for it or stops it.
- **`wait` comes back by itself after 2 minutes**, also if the command still runs. It says how long the command has run, when it last wrote something and
  what its last lines are, or only that there is nothing new. The agent then waits on, looks, or stops it. Nothing ends a command because of this.
- **`wait` comes back at once for a message** of the person or the Orchestrator, or for the answer to a question of the agent, also if it came just before, and also
  while it waits for the setup. It says so, the commands go on, and the agent reads the message in its next step. What Swarm only notes for an agent does not end a `wait`.
- **Other commands of one agent run one after another**, in the order it asked. One that waits works with the files as they are when it begins, so with what the
  agent changed meanwhile.
- **What the person has to allow runs with the files as they were at the question.** The agent stands still until the answer. If the command then waits or runs for long, the agent
  can read and search, but every change is refused with the reason until the command has ended: a script is read while it runs, and the next one only when its turn comes. `wait` waits for it or stops it. If another command of the agent or
  the setup still goes on, the person is not asked yet: the agent hears why, and runs it again when that is over.
- **Waiting is not counted** against the time that a command may take. If the agent itself waits, it is `waiting` in [`spent`](api.md).
- **An agent that ends its turn too early** hears once which of its commands go on. If it ends again, they are stopped.
- **If Swarm is ended**, so are the commands: see below.

## If Swarm is killed

Swarm writes down that a command begins before it does, and how it ended after that. So at any moment in between, a kill leaves open whether it
ran, and how far it got. No command that may have begun is run again by itself, and the agent hears what is known. If Swarm ends in an orderly way, as for an
[update](dev.md#what-becomes-of-the-work), it says so itself, with what the command wrote until then. Calls that only read, search or `wait` are then made again.

- **A call without an answer**, of `bash` or any other tool, is answered with just that: it is not known whether it ran, so look before doing it again. The
  calls after it in the same step had not begun, and are answered so. They are not run either, because the agent has to look first.
- **Commands that went on by themselves** are news with that same answer, or with the next one: which ended and what they wrote, which were cut off
  while they ran. What had not begun keeps its number and its place, and begins by itself, unless it waited for a setup that was cut off: then it is news too.
- **The setup of the environment** does not begin twice in a copy. If it was cut off, the agent gets its lines, and does what is missing. A
  new copy, after the agent has ended, begins with the setup as ever.
- **If the turn ends before the agent has heard**, by a fault or by the person, what it did not hear stands in its thread for the next turn.
- Something can be told twice, if Swarm is killed right after an answer was saved. It has not happened twice.

This is about Swarm being killed. If the power fails, what a command did in the last seconds can be gone too, see [below](#what-it-does-not-do).

## Who speaks

A command of an agent can ask Swarm how things are, except for the [goals](api.md#goals) of the person, the [questions](api.md#questions), the person's [Chrome](api.md#the-persons-chrome), what the companion says and what it [learned](api.md#what-it-learned). It can change nothing there, with Auto and with Bypass: write to a
chat, a task or the companion, start or stop an agent, answer a command or a question that waits, run a command that was given to the person, or change a setting. This also holds for the
command `swarm`, and for what a command leaves running. There is no key or password that it could copy:

- **A mark.** Swarm lowers a limit for itself that Linux no longer uses, the number of file locks. All that Swarm starts gets the
  lower limit, and no program without more rights can raise it: not with another environment, in another group, or after its parent has ended.
  At each request, Swarm asks the system which process is at the other end, and refuses one with the mark. See `internal/run/mark_linux.go`.
- **Services.** What `systemd-run --user` starts as a service has no mark, because systemd starts it. Swarm refuses it by what
  systemd says about it, also if the person started it. With `--scope` it works for the person. Desktops start apps in such services too, with
  names that begin with `app-`, or with `dbus-` if a message starts the app, and those are let in. A terminal with a unit file of its own, such as GNOME Terminal, is let in too.
- **What the person runs for an agent** with [`swarm run`](api.md#commands-for-the-person) gets the same mark before it begins, as an AI wrote it. The mark stays on all that it starts, such as a `tmux`.
- **Other computers.** A command cannot even look at them through this Swarm: all of `/v1/computers` is refused. Nor can it pass for the companion of another computer: all below `/v1/afar` is refused too. See [companion.md](companion.md).
- **The database.** While Swarm runs, another program that wants to write hears `database is locked`. One that tries until it gets in between two
  changes is noticed at once: its messages, answers, settings, goals, questions, changes to a command that waits for the person, the character and name of the companion, what it learned and for whom it works are undone, and the person gets a notification. The app shows the command that
  waits as Swarm has it, and it waits for an answer again. See `internal/core/own.go`.
- **The structure of the database.** Only the tables, columns and indexes that Swarm makes itself stay in it. Anything else, such as a trigger, a view or
  another table, is taken away before Swarm's next change, and at each start before anything is read. A table that was changed is made again with its rows. If
  that does not work, Swarm saves nothing, so no command that needs an OK runs, and the person gets a notification. At the start Swarm then ends and says why. See `internal/core/structure.go`.

A Swarm that an agent starts in a folder of its own, such as for a test, takes that agent's commands for its person.

**What stays open.** A command runs as the same user as the app, so one that wants out can still

- have another program start something for it: a service with a name that begins with `app-` or `dbus-`, or with a unit file, a scheduled job, `ssh` to
  this computer, a terminal such as `tmux` that is open, or a line in a shell profile that runs when the person opens a terminal. The first of these takes one line
- type and click in the app on a desktop with X11, or change the app or a terminal in memory where the system allows that
  (`kernel.yama.ptrace_scope` is 0; on Ubuntu it is 1)
- end Swarm and change its files, or the program itself, before it starts again. It can also write to the database past the locks, which may break it. The
  settings of a Swarm that runs do not change by that, but the next start reads them from the file
- change in the database what is not in the list above, such as the text of an old message or an automation, if it gets in between two changes. The person gets the notification
- speak to a Swarm on another computer with the person's SSH key. There it comes from `ssh`, like the person. The connection that Swarm holds
  itself is [closed to commands](companion.md#what-a-command-of-an-agent-could-try). Only to a server with an older Swarm it goes through a socket in
  `$XDG_RUNTIME_DIR/swarm-*` while the app is open, and any program of the person can use that

With Auto, a model looks at most of these before they run, and can be wrong. With Bypass nothing does. Closing them needs another user for
the commands of agents, which has to be set up with more rights than Swarm has. Programs from before an update to the first Swarm with the mark do not have it.
On a Mac, Swarm knows none of this but the lock of the database.

## Testing

An agent is told to build what it changed, to try that one change once in the quickest way that really shows it, and to end. A try
that takes more than about two minutes it leaves out, and says so. What fails it fixes at the cause, instead of getting around it.

The project's whole tests are not its job, also if the project's README, CLAUDE.md, notes or other files ask for them. That does not count for
tests that the person asked for in this task. If Swarm [delivers](delivering.md) the branch that its work goes into, it also gets the
check command, and is told neither to run it nor to wait for it.

Its report says what is not proven, and nobody calls that tested. That a proof is missing keeps no work back: it goes in at once.

## What it does not do

- Auto is a judgement and not a wall. A model can be wrong, and a script that an agent
  wrote is judged by the command that starts it. `bench/permit` says how often it is wrong on a
  list of commands. A link that the command itself makes or changes, or that a script goes through by itself, is not seen.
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
- The answer of a command does not name what it left behind.
- Swarm cannot tell whose command talks to it, so one can [speak as the person](#who-speaks).
- If Swarm is killed, commands that were running go on, and the next Swarm neither finds nor ends
  them. They can still change a copy that an agent works in again.
- Swarm does not know how busy the processors and the memory are. So only the commands that can
  always run do, a quarter as many as the computer has threads and at least two, and the others
  wait even if the computer is idle.
- `swarm autostart on` does not keep your `PATH` there, so Swarm may not find `claude`, or a `git` that
  is not the system's. After a crash Swarm is not started again.

[Providers](providers.md) says what Claude Code does when Swarm is killed.

## Adding a tool

An agent asks with `ask` and takes a question back with `take_back`: see [Questions](api.md#questions). What needs the person at a terminal, such as `sudo`, it gives them with `give_command`: see [Commands for the person](api.md#commands-for-the-person). It works in the person's Chrome with `use_browser`, `browser` and `leave_browser`: see [chrome.md](chrome.md).

Write one file in `internal/tools`, make the tool with `New`, and add it to the list
`Task` in `tools.go`. A tool does nothing by itself: it asks its `Place`, which knows the agent's folders. If it runs something, `Judged` in
`internal/work` has to say so. Then add a call of it to `bench/work`.

A tool that can answer with pictures is made with `Shows` and gives each as a PNG, beside its text. It has to make them small enough itself:
[Pictures](providers.md#pictures) has the limits. `read` is the example, with `internal/tools/picture.go`.
