# Swarm

Runs many AI agents in parallel, in the background. Everything it does goes
through one API; the app, the command line and other programs are all clients.

This is the storage and streaming core (step 1). There is no AI model yet: the
only model is a script that writes known text, for the benchmark.

    go build -o swarm ./cmd/swarm
    ./swarm daemon      # everything is kept in ~/.swarm
    ./swarm status
    ./swarm check       # looks for damage, with Swarm stopped

## Where things are

| Folder | What it does |
| --- | --- |
| `cmd/swarm` | the command: starts the daemon |
| `internal/core` | storage, live text, running agents, telling clients |
| `internal/model` | the one way to a model, and the scripted one |
| `internal/api` | the HTTP API |
| `wire` | the JSON clients see |
| `client` | a Go client |
| `bench/core` | the benchmark; results in `bench/results/core.jsonl` |
| `docs/api.md` | the API for client authors |

## How the core works

1. Text from a model goes into memory and to clients once per screen refresh
   (16 ms). It never waits for the disk.
2. One writer makes every change to the database. It saves whatever is waiting
   together, with one disk sync, and only then answers and tells clients.
3. New text of all running steps is saved five times a second in one change, so
   a crash loses at most about 0.2 seconds of it.
4. A finished step is saved as one unit: its message, the session's state and
   its usage. The pieces saved along the way are removed.
5. Every saved change has a number that goes up by one. A client that comes back
   gives its last number and gets the rest.
6. A client that is too slow is cut off. It connects again and catches up. It
   never slows the agents or other clients.
7. After a crash, a restart or an update, steps that were running are made
   again under the next try.

## Rules for changes

- No unit tests. The benchmark says whether a part works and how fast. Run
  `go run ./bench/core` before a commit; it takes about a minute.
- A bug that could come back goes into the benchmark. Do not change a benchmark
  in the same commit as the code it judges.
- Never change the database outside `Core.write`. Never wait for a model, a
  command or the network inside it.
- Never edit a database version that is already in use. Add the next one.
- Keys and logins never go into settings, events or logs.
