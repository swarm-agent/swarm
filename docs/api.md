# Swarm API

HTTP over the socket `~/.swarm/swarm.sock`. Only the same user can open it, so
there is no key. Bodies and answers are JSON. Times are milliseconds since 1970.

    curl --unix-socket ~/.swarm/swarm.sock http://swarm/v1/status

| Request | What it does |
| --- | --- |
| `GET /v1/status` | version, agents working, clients connected |
| `GET /v1/sessions?limit=100` | sessions, last changed first, at most 1,000, and `seq`, the number to follow from. For the next page give the `updated` and `id` of the last one as `before` and `before_id`, and keep the `seq` of the first page |
| `GET /v1/providers` | for each provider: whether it is `ready`, or its `problem` and how to fix it, and its `models` with the `efforts` they know |
| `POST /v1/sessions` `{key, title, model, effort, repo}` | makes a session. With `repo`, a folder in a Git repository on this computer, the agent has tools and works in its own copy of it; see [sandbox.md](sandbox.md). `model` is an `id` from the list above, such as `claude/opus`; without `effort` the provider decides |
| `GET /v1/sessions/{id}` | one session |
| `GET /v1/sessions/{id}/messages?after=0&limit=200` | messages with a number above `after` |
| `POST /v1/sessions/{id}/messages` `{key, text}` | sends a message and starts the agent. A busy agent sees it at its next step. If it had ended, it gets its copy back with all its work |
| `POST /v1/sessions/{id}/stop` | stops the agent and what it runs, and keeps its text and work so far |
| `GET /v1/settings`, `PUT /v1/settings/{key}` | settings; the body is the value |
| `GET /v1/usage?since=0&by=day,model` | totals of finished steps, split by `day`, `session`, `model`, `place` or `result`. `input` is everything the model read, including `cache_read` and `cache_write`. A million steps take over a second, so give `since` when you can |
| `GET /v1/events?after=123&text=all` | the live stream |

**Errors** are `{"error": "why"}`: 400 for a bad request, 404 if it does not
exist, 5xx if Swarm could not do it.

**Keys.** If a request got no answer, nobody knows whether it was done. Send it
again with the same `key`: Swarm does it once and answers with the session or message that is already
there.

## The live stream

Server-sent events. `text` is `all`, `none`, or the IDs of the sessions whose
live text you want, with commas. Saved changes always come for every session.

To keep an exact copy:

1. Load what you need, such as `GET /v1/sessions`, and remember its `seq`.
2. Follow with `after=seq`. Each event with an `id` moves your number on.
3. When the connection ends, for any reason, follow again from your number.

Each `data` line is one update. Apply `text` first, then `events`.

- `text`: new text of a running step. `off` is the byte where it goes: cut your
  copy there and add the text. A higher `step` or `try` starts from nothing.
  `think` marks the model's thinking. The update's `at` says when its oldest
  text was made, in microseconds. After a restart a step is made again with
  a higher `try`, and its text replaces what you had.
- `events`: saved changes. Each has one of
  - `session`: the session as it is now. Live text of steps up to `steps` is over.
    `branch` is there once the agent has saved work. When its status is no longer
    `running`, all of its work is on that branch, unless `error` says otherwise.
  - `message`: a finished message without its text. If your live copy has the
    same `step` and `try` and as many bytes as `text_bytes` and `think_bytes`,
    it is the message. If not, get it with `after=n-1&limit=1`.
  - `setting`: the new value.
- `reset`: you are too far behind (changes are kept for 7 days). Load
  everything again and go on from this update's `id`.

Show messages by `step`, then `n`.

## Tools

A message of the `assistant` can have `calls`: the tools it wants, each with `id`,
`name` and `input`. Each answer is a message of its own with the role `tools`: its
`text` is the answer, and its one entry in `calls` says which call it belongs to and
whether it `failed`. Events leave out inputs over 1,000 bytes; load the message to
see them. A call without an answer is running or waits for its turn.
