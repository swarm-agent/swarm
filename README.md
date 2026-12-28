# Swarm

Runs many AI agents in parallel, in the background. Everything it does goes
through one API; the app, the command line and other programs are all clients.

**This is a new Swarm, written from scratch and still in development.** It shares no code with the
versions up to v0.1.59, which stay under Releases and in the history of this repository.

You talk to the Orchestrator. It knows your projects, starts agents for what you ask,
and tells you when they are done.

Agents use Claude through the Claude Code program you are signed in to. Each one
works in its own copy of your repository, and its finished work goes into the branch
you have open by itself. Their commands run on your computer, as you: a risky one waits
for your OK, unless you choose Bypass.

    go build -o swarm ./cmd/swarm
    ./swarm daemon      # everything is kept in ~/.swarm
    swarm chat          # talk to the Orchestrator
    swarm do "fix the failing test"   # or one agent, in this folder
    swarm allow         # risky commands that wait for you; swarm allow ID lets one run
    swarm usage         # tokens and cost by day; --session ID shows one agent turn by turn
    swarm status
    swarm deliver       # checked work goes to a branch of a remote, if you turn it on; see docs/delivering.md
    swarm dev on        # stay at the newest commit of the branch dev; see docs/dev.md
    swarm check         # looks for damage, with Swarm stopped

The app is in [`app`](app/README.md):

    cd app && cargo build --release && go build -C .. -o app/target/release/swarm ./cmd/swarm
    ./target/release/swarm-app --try    # an empty Swarm to look at, gone when you close it

Agents that work on Swarm itself build it quickly with the environment in
[In a fresh copy](app/README.md#in-a-fresh-copy).

## Where things are

| Folder | What it does |
| --- | --- |
| `cmd/swarm` | the command: starts the daemon |
| `cmd/check` | says whether one commit is good |
| `internal/core` | storage, pictures, live text, running agents, telling clients |
| `internal/orchestrator` | the rules and tools of the chat that starts the others |
| `internal/work` | gives each agent its place, and shares out turns and disk space |
| `internal/repo` | an agent's own copy of a repository |
| `internal/run` | runs commands, with a limit on memory, and ends all that they started |
| `internal/permit` | which commands run at once, and which wait for the person |
| `internal/tools` | what an agent can do; one file for each tool |
| `internal/provider` | the one way to an AI; one folder for each provider |
| `internal/prices` | what every model costs, and the command that takes it from swarm-models |
| `internal/computer` | how busy this computer is |
| `internal/deliver` | checks the newest work of a project and pushes it if it is good; off unless the person turns it on |
| `internal/dev` | dev mode: builds the newest commit of dev, goes over to it, and back if it does not work |
| `internal/desktop` | notifications, and starting Swarm with the computer |
| `internal/api` | the HTTP API |
| `app` | the desktop app: a client like any other |
| `wire` | the JSON clients see |
| `client` | a Go client |
| `bench/core` | checks storage and streaming; results in `bench/results` |
| `bench/work` | checks copies, tools and commands, with a script instead of an AI |
| `bench/permit` | how well risky commands are told from harmless ones; with a model it uses your plan |
| `bench/chat` | checks projects, tasks, reports, automations and the companion, with a script instead of an AI |
| `bench/merge` | checks how finished work gets into the person's branch, with a script instead of an AI |
| `bench/usage` | checks cost, live totals and the speed of both, with made-up numbers |
| `bench/app` | goes through the real app like a person, from the first start to themes and panels, on a screen that nobody sees, with a script instead of an AI |
| `bench/orchestrator` | how well a real model does what a person asks |
| `bench/agents` | many real agents at the same time on one project; it uses your plan |
| `bench/provider` | checks a provider with real calls; the same checks for every one |
| `bench/services` | keys, the provider in use, tools, faults, pictures and long conversations of the services with a plain API, which a stand-in plays by their documentation |
| `bench/voice` | hearing and speaking: who does it, both streams, every fault, what it costs, that nothing is kept, and how long a word takes, with a script, a made-up service and the stand-ins of real ones |
| `bench/finished` | how often the app is wrong about whether somebody has finished speaking and whether a sound is a voice, and how long that takes, with made speech |
| `bench/claudecode` | breaks the connection of Claude Code on purpose, and looks at what the companion still knows after its conversation got too long; free |
| `docs/api.md` | the API for client authors |
| `docs/companion.md` | the design of one companion for all computers; not built yet |
| `docs/avatar.md` | how to write a character for the companion, and what is checked |
| `docs/merging.md` | how finished work gets into your branch, and when it does not |
| `docs/delivering.md` | how checked work gets to a remote, and what an agent could still do |
| `docs/orchestrator.md` | projects, environments, tasks, automations |
| `docs/dev.md` | dev mode: how Swarm keeps itself at the newest commit |
| `docs/providers.md` | how to add a provider |
| `docs/agents.md` | where agents work, Auto and Bypass, how to add a tool |

## How the core works

1. Text from a model goes into memory and to clients once per screen refresh
   (16 ms). It never waits for the disk.
2. One writer makes every change to the database. It saves whatever is waiting
   together, with one disk sync, and only then answers and tells clients. The end of
   a step waits up to 8 ms for others, unless something else is saved.
3. New text of all running steps is saved five times a second in one change, so
   a crash loses at most about 0.2 seconds of it.
4. A finished step is saved as one unit: its message, the session's state and
   its usage and cost. The pieces saved along the way are removed.
5. Every saved change has a number that goes up by one. A client that comes back
   gives its last number and gets the rest.
6. A client that is too slow is cut off. It connects again and catches up. It
   never slows the agents or other clients.
7. After a crash, a restart or an update, steps that were running are made
   again under the next try.
8. What a tool answers is saved before the next one runs. A tool that may have been running
   in a crash is not run again: the agent is told that this is not known, and looks for itself.
9. The work of a task is in the person's branch, or safe on its own, before anybody
   hears that the task is done.
10. The chat that started a task is told of its end in the same change that ends it.
11. When a plan is used up, agents wait until it has room again and make the same step
    once more. While they wait they hold no program, and a restart does not wake them.
12. Before a conversation no longer fits into the model, the model gets its beginning in short. The person
    still sees all of it: see [providers](docs/providers.md#a-conversation-that-gets-too-long).

## Is a commit good?

    go run ./cmd/check                 # the last commit of this folder
    go run ./cmd/check COMMIT          # or any other: a branch, or the start of its number
    go run ./cmd/check -keep FOLDER    # also keeps all output, and the pictures if bench/app fails
    go run ./cmd/check -part changed   # a quick look at this folder as it is, also at what is in no commit

Looks for keys, tokens and home folders in the new lines, builds the daemon and the app, and runs `go vet`
and every benchmark that uses no plan. It ends with a few lines: the commit, **GOOD**, **BAD** and why, or
**NOT CHECKED** and why. Only GOOD exits with 0.

- It takes about three and a half minutes with 8 processors, and up to a minute more for each benchmark that runs again. The first time after a
  change to the app's libraries it builds those too: eight to nine minutes more, with 6 processors. An
  agent gives the command 1800 seconds; if that is not enough for the libraries, the next run goes on
  where this one was cut off.
- Only what is in the commit is tested, in a folder of its own. With changes that are in no commit it
  does not start, unless you name the commit; then it says that they were not tested.
- First it looks at the new lines: every commit that `@{upstream}` of this folder does not have, or without an
  upstream the one commit. A private key, a token of GitHub, Anthropic, OpenAI, Google, AWS or Slack, or the
  home folder of a user is BAD, also in a commit message, and also if a later commit removes it, because every
  commit is published. It names file, line and commit, never the value, and then builds nothing. Names in
  examples, such as `/home/me` and `/home/you`, are fine: the list is in `cmd/check/lines.go`.
- What tests only correctness runs at the same time, also while the app is still being built. All that has a
  limit is measured afterwards, each alone: a benchmark says with `kit.Quiet` when. One that fails only on
  time or processor use runs once more, and the second result counts. Everything else that fails counts at once.
- `-part changed` runs only the parts that look at what differs from `$SWARM_BASE` or `@{upstream}`: the list is
  in `cmd/check/part.go`. It leaves out the longest ones and names all that it did not run. `-part work/auto,chat`
  runs these. It never says GOOD, and says NOT CHECKED when a commit is to be delivered.
- Several checks can run on the same computer at once, each in a folder of its own. None waits for another.
  Other work on the computer can still make a benchmark late, so a late one is shown with how busy the computer was.
- What measures time is not in it, because a busy computer is slower and nothing is wrong with Swarm then. Such a part is
  run by hand and by its name, such as `go run ./bench/core speed` or `go run ./bench/merge time`: it is `ByHand` in its
  benchmark, and only there does a limit of `kit.Number` count.
- Nothing stays behind, also when it is interrupted, and `bench/results` of your folder does not change.
- It needs what `bench/app` needs, and Claude Code, which can be signed out. Without them it says
  NOT CHECKED: a commit that was only partly checked is not called good.
- If `$SWARM_NOT_CHECKED` names a file, NOT CHECKED also writes there why. So Swarm can tell it from BAD when it
  [delivers](docs/delivering.md) its own work.
- If `$SWARM_AGAIN` names a folder, it builds there and writes down each step that was good. A second check of the same commit
  with that folder runs only the others, and says which: see [While agents work](docs/delivering.md#while-agents-work).
- A new benchmark goes into one of the lists in `cmd/check/bench.go`; until then it says NOT CHECKED.

## Rules for changes

- No unit tests. The benchmark says whether a part works and how fast.
- Build what you changed, try that one change once in the quickest way that really shows it, and end. One part of a
  benchmark can be that, such as `go run ./bench/chat many`. If the try takes more than about two minutes, leave it out
  and say so. Say plainly what is not proven.
- If it fails, fix the cause. Never get around a test, weaken it, or write code that only fits the test.
- An agent does not run `cmd/check`, also not with `-part`, and no whole benchmark, unless the person asked for it in
  its task. Its work goes in at once. Where Swarm [delivers](docs/delivering.md) the project, it checks by itself.
- What shows more, for a person or when they ask for it:
  - `go run ./bench/core`, `./bench/work`, `./bench/chat`, `./bench/merge` or `./bench/usage` for these parts.
  - `go run ./bench/app` for what the app shows or does: see [Checking it](app/README.md#checking-it). Several can run at once.
  - `go run ./bench/orchestrator` for the Orchestrator's rules and tools, with `-only` for some cases. It uses your plan.
  - `go run ./bench/agents -n 50` with `-model` and `-task-model` lets that many real agents
    work at once. It stops before the computer runs out of memory. It uses your plan.
  - `go run ./bench/provider` with one of its cheap models for a provider, which uses a little of your plan. For Claude
    Code also `go run ./bench/claudecode`, which is free.
- A bug that could come back goes into the benchmark. Do not change a benchmark
  in the same commit as the code it judges.
- Never change the database outside `Core.write`. Never wait for a model, a
  command or the network inside it.
- Never edit a database version that is already in use. Add the next one.
- Keys and logins never go into settings, events or logs. They are only in `~/.swarm/keys`: see [providers.md](docs/providers.md#keys).

## License

Apache-2.0, see [LICENSE](LICENSE). `app/patches` holds changed copies of two libraries with their own licenses,
and `app/src/finished` a model of others: see [LICENSES.txt](app/src/finished/LICENSES.txt), which also has the license of what takes the echo out.
