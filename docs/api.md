# Swarm API

HTTP over the socket `~/.swarm/swarm.sock`. Only the same user can open it, so
there is no key. A command of an agent is only answered with `GET`, and not for goals, questions, other computers, what the companion says and what it learned about the person: see [Who speaks](agents.md#who-speaks). Bodies and answers are JSON. Times are milliseconds since 1970.

    curl --unix-socket ~/.swarm/swarm.sock http://swarm/v1/status

| Request | What it does |
| --- | --- |
| `GET /v1/status` | version, agents working, clients connected; the `commit` that Swarm was built from, if it knows, and whether there was more in it (`changed`); `dev`, see [Dev mode](#dev-mode); and `deliveries`, see [Delivering](#delivering) |
| `GET /v1/companion` | the companion, how many work and how many wait for the person; see [The companion](#the-companion) |
| `GET /v1/goals?limit=100`, `POST /v1/goals`, `PATCH /v1/goals/{id}` | what the person wants to get done; see [Goals](#goals) |
| `GET /v1/questions?limit=100`, `POST /v1/questions/{id}/answer` `{key, choice}` or `{key, text}` | what is asked, and the person's answer; see [Questions](#questions) |
| `POST /v1/questions/{id}/run` `{key}`, `POST /v1/questions/{id}/ran` | a terminal of the person runs a command for the one who asked; see [Commands for the person](#commands-for-the-person) |
| `GET /v1/learned`, `GET /v1/learned/did`, `GET /v1/learned/kept`, `PATCH`, `DELETE /v1/learned/{id}` | what the companion learned about the person by itself, and how the person puts that right or has it forgotten; see [What it learned](#what-it-learned) |
| `GET /v1/files`, `GET /v1/files/{id}`, `GET /v1/files/{id}/versions/{n}` | the files of agents and chats, with tags and every earlier version; see [Files](#files) |
| `GET /v1/designs`, `POST /v1/designs` `{text}` or `{id}` | the character of the companion and the last ones before it; see [Its character](#its-character) |
| `GET /v1/look`, `PUT /v1/look` `{theme, font, own}` | how the app looks: theme, font and the person's own themes; see [How the app looks](#how-the-app-looks) |
| `GET /v1/sessions?limit=100` | sessions without the companion, last changed first, at most 1,000, and `seq`, the number to follow from. For the next page give the `updated` and `id` of the last one as `before` and `before_id`, and keep the `seq` of the first page |
| `GET /v1/sessions/awake` | all sessions without the companion that work, or whose finished work cannot go in yet, however old they are: one that waits for an OK can be older than the 1,000 of the list |
| `GET /v1/threads?since=0` | all `sessions` of the kind `chat` that changed since that time, without a limit, and in `older` only the IDs of all the others. Without `since` it is all of them. Chats that were runs of an automation are left out |
| `GET /v1/threads/search?text=` | chats by their title and by what was said there, archived and old ones too: see [Finding and archiving threads](#finding-and-archiving-threads) |
| `GET /v1/computer` | the computer Swarm runs on: `name`, `system`, `cores`, how busy it is (`cpu`, from 0 to 1) and its `memory` and `memory_used` in bytes. What the system does not tell is `null` |
| `/v1/computers` | the other computers that Swarm is connected to, and everything on them; see [Other computers](#other-computers) |
| `GET /v1/providers` | for each provider: whether it is `ready`, or its `problem` and the `fix` (a `label`, and a `command` to run or a `link` to open), how to [connect](#connecting-a-provider) it, what a person reads (`name`, `about`), the `recommended` model and effort for `orchestrator` and `tasks`, and its `models` with the `efforts` they know, their `price`, the seller and name in the price list, `context`, the tokens they hold, which is missing if Swarm does not have to care, and `pictures`, how they count a picture of a tool, which is missing if they get none. `takes` says [which files of the person](#files-in-messages) they get themselves |
| `GET`, `POST /v1/mcp`, `PATCH`, `DELETE /v1/mcp/{id}`, `POST /v1/mcp/{id}/try`, `POST`, `PUT /v1/mcp/{id}/signin` | the MCP servers that the person connected, and how each is; see [MCP servers](#mcp-servers) |
| `PUT`, `DELETE /v1/providers/{name}/key` `{key}` | keeps a key that the service takes, or removes it; see [Connecting a provider](#connecting-a-provider) |
| `POST`, `PUT`, `DELETE /v1/providers/{name}/signin` | begins a sign-in on a page `{port}`, takes its answer `{address}`, or signs out |
| `GET /v1/voice`, `POST /v1/hear`, `POST /v1/speak` | who hears and speaks, and the two streams for it; see [Hearing and speaking](#hearing-and-speaking) |
| `POST /v1/sessions` `{key, title, model, effort, repo}` | makes a session. With `repo`, a folder in a Git repository on this computer, the agent has tools and works in its own copy of it; see [agents.md](agents.md). `model` is an `id` from the list above, such as `claude/opus`; without `effort` the provider decides. Without `model` it uses that of its setting, and always the one that is chosen there then. A `chat` without a `title` is called after its first message |
| `GET /v1/sessions/{id}` | one session |
| `PUT /v1/sessions/{id}/model` `{model, effort}` | for programs: gives one session another model from its next step on, until the person chooses again for its kind. With `{"model": ""}` it goes back to its setting. An app changes the settings instead. Returns the session. Only the person can do it, not a command of an agent |
| `GET /v1/sessions/{id}/messages?after=0&limit=200` | messages with a number above `after`. Those of the companion are refused for commands of agents, and the live stream leaves them out for these |
| `GET /v1/pictures/{id}` | a picture that a tool answered with, or how one was that [the person sent](#files-in-messages), as `image/png` and not as JSON; see [Tools](#tools). It never changes, so a client can keep it. 404 if it is not there any more |
| `POST /v1/sessions/{id}/messages` `{key, text, files, spoken, goes_on, cut_at}` | sends a message and starts the agent. `files` go with it: see [Files in messages](#files-in-messages). A busy agent sees it at its next step. If it had ended, it gets its copy back with all its work. The last three are for a chat; see [Messages that are spoken](#messages-that-are-spoken) |
| `POST /v1/attached?name=&from=` | saves a file that this Swarm cannot reach by itself, to send it with a message; see [Files in messages](#files-in-messages). Refused for commands of agents |
| `POST /v1/sessions/{id}/stop` | stops the agent and what it runs, and keeps its text and work so far |
| `POST /v1/sessions/{id}/browser/end` | the person ends the use of their Chrome, or takes the request for it away, and gets the session; see [The person's Chrome](#the-persons-chrome) |
| `GET /v1/browser`, `POST /v1/browser/work`, `POST /v1/browser/said` | the person's Chromes that are connected, and how one connects; see [The person's Chrome](#the-persons-chrome) |
| `POST /v1/sessions/{id}/give_back` | gives a thread that the person took over back to the companion, and returns the session; see "Whose a thread is" in [The companion](#the-companion). Refused for commands of agents |
| `POST /v1/stop` `{chat}` | stops a chat with all of its tasks, or without `chat` everything that works, and says how many it `stopped`. Without `chat` the automations are paused too, if there are any, until the setting `automations` is `{"paused": false}`. Finished work that only waits to go in still does |
| `POST /v1/sessions/{id}/answer` `{call, allow}` | the person's answer to the risky command, or the [tool of an MCP server](agents.md#tools-of-mcp-servers), that the session waits with; `call` is from its `asks`, and each question has its own. Refused for commands of agents, and so is a change of the setting `permissions`. With `{code, allow}` it counts only for the command that was shown with this code, and is refused if another one waits |
| `POST /v1/sessions/{id}/shown` `{call, command}` | for a terminal that is about to show the risky command that the session waits with: gives the `code` with which the person can [allow just this one](agents.md#allowing-in-a-terminal). Refused if the session does not wait with it, and for commands of agents |
| `GET /v1/folders` | the Git repositories in the person's home folder, used last first: `path`, `name` (`~/…`) and when it was `used`. It only looks, and takes about a second |
| `GET /v1/projects`, `POST /v1/projects` `{name, nicknames, about, folders, notes}` | the project cards; `folders` are Git repositories on this computer |
| `GET`, `PATCH`, `DELETE /v1/projects/{ref}` | one card, by its ID, name or nickname. `PATCH` changes only what it has: `name`, `about`, and `add_` or `remove_` with `nicknames`, `folders` or `notes`. Removing a card touches no file |
| `GET /v1/environments`, `POST /v1/environments` `{name, about, projects, setup, check, variables, server}` | the environment cards; see [orchestrator.md](orchestrator.md) |
| `GET`, `PATCH /v1/projects/{ref}/delivery` | where checked work of the project goes, and how that is; see [Delivering](#delivering) |
| `GET`, `PATCH`, `DELETE /v1/environments/{ref}` | one card, by ID or name. `PATCH` has `name`, `about`, `setup`, `check`, `server`, `add_projects`, `remove_projects`, `set_variables`, `remove_variables` |
| `GET /v1/tasks?chat=ID&limit=100` | tasks, of one chat or of all |
| `POST /v1/tasks` `{key, chat, project, folder, environment, title, brief, model, effort, minutes}` | starts a task. `folder` is needed if the project has several. With `chat`, that chat hears when it ends, and once if it works for longer than `minutes`, 30 if left out |
| `POST /v1/chats/{id}/take` `{tasks}` | gives tasks to this chat |
| `GET /v1/automations`, `POST /v1/automations` `{name, note, chat, project, folder, environment, after, wait, at, every, days, until, most}`, `PATCH /v1/automations/{id}`, `DELETE /v1/automations/{id}` | work that starts by itself; `every` is in milliseconds, 0 means once, and `days` are such as `mon`. With `after` it starts after work went into a project; see [Automations](#automations) and `wire.Automation` |
| `POST /v1/automations/{id}/run`, `GET /v1/automations/{id}/runs` | start a run now, or once its chat is idle: then `soon` is true; the newest 50 agents that its runs started, as sessions, and chats that were runs before all went on in one |
| `GET /v1/settings`, `PUT /v1/settings/{key}` | settings; the body is the value. `orchestrator` is `{model, effort}` for the companion and all chats, and `tasks` for all agents: see [Two models](orchestrator.md#two-models). `{}` leaves the choice to Swarm; `provider` is the name of the [provider in use](providers.md#the-provider-in-use): a `PUT` empties `orchestrator`, `tasks` and `checks`, and says no if that one is not ready or a command of an agent asks; `remembered` is the list of what every chat knows; `permissions` is `"auto"` or `"bypass"`, and `checks` is the model that looks at commands, see [agents.md](agents.md); `dev` is [dev mode](#dev-mode); `hear` and `speak` are for [voice](#hearing-and-speaking); `companion_name` is [what the companion is called](#the-companion); `pinned:` with the ID of a chat behind it is `true` while the person has that chat pinned, and `false` or missing if not. `archived:` with the ID behind it is `true` if the chat is in the archive, and `false` if it was taken out, so that a client lists it even if it is old. Swarm only keeps these two, so an older one does too. `unlearned:` with the ID behind it is `true` for a session that [says nothing about the person](#what-it-learned). A client may keep its own under its name |
| `GET /v1/sessions/{id}/shortened` | where the model got the conversation in short, as `shortened`, oldest first; see [How full the model is](#how-full-the-model-is) |
| `GET /v1/sessions/{id}/steps?after=0&limit=200` | the finished steps of a session with a number above `after`: model, time, tokens, cost |
| `GET /v1/usage?since=0&by=day,served` | totals of finished steps, and `seq`, the number to follow from; see [Usage and cost](#usage-and-cost). With `session`, `project` or `chat` only those; a chat comes with its tasks |
| `GET /v1/prices` | the price list: for each seller its models with their prices in dollars for a million tokens, the page they are from and the day they were read |
| `GET /v1/events?after=123&text=all` | the live stream. With `draws=true` this client [can draw](#drawing-for-the-companion) |

**Errors** are `{"error": "why"}`: 400 for a bad request, 404 if it does not
exist, 5xx if Swarm could not do it.

**Choosing a model.** There are [two](orchestrator.md#two-models): the settings `orchestrator` and `tasks`. Use a model
name with its provider in front, such as `claude/opus`. The provider must be known and ready. An `effort` that the
provider does not list for that model is refused; without one the provider decides. What is at work ends its step with the
old model, and the next one uses the new one, also after tool calls or a restart. What waits for a limit goes on at once. The
conversation stays whole. The `model` of a session is that of its last step, and `own` says that a program gave it that one, which its next step uses too.
`agents`, `{model, effort}`, is only in a chat whose agents have [a model for them alone](companion.md#the-model-of-agents). Only the companion's tool `agents_model` and its `start_thread` set it; the next choice for `tasks` or `provider` ends it.

**Keys.** If a request got no answer, nobody knows whether it was done. Send it
again with the same `key`: Swarm does it once and answers with the session or message that is already
there.

## Other computers

Swarm holds one connection to each server in its list, with the person's own `ssh`, and passes on what a client asks there. [companion.md](companion.md) says how and why. All of
this is refused for commands of agents, also `GET`.

| Request | What it does |
| --- | --- |
| `GET /v1/computers` | `{"computers": [{"id", "address", "name", "state", "why", "home", "zone"}]}`. `name` is the short one that the companion uses, and no other one in the list has it. With `?follow=true` the answer goes on: the whole list in one line, now and after each change |
| `POST /v1/computers` `{address, known}` | adds a server by the name that `ssh` knows it by, and returns it. One that is there already is not added twice. It is kept once it has answered, or at once with `known` |
| `DELETE /v1/computers/{id}` | takes it out of the list. Its own companion works again, as soon as Swarm here has told it that |
| `POST /v1/computers/{id}/again` | connects anew, now |
| `PUT /v1/computers/signed_in` `{SSH_AUTH_SOCK, KRB5CCNAME}` | how `ssh` finds the person's keys, from an app that the desktop started. It is not kept |
| any other `/v1/computers/{id}/…` | goes to `/v1/…` of the Swarm there, with its answer as it comes, also live streams and sound |

- `state` is `connecting`, `up` or `lost`, with `why` for the person. `up` says that Swarm there answered once; after that, ask it. `home` is the person's home folder there, and `zone` its time zone, such as `+0530`.
- `address` and `why` are for the person alone: they are in no event and no log, and no model may read them.
- If there is no connection the answer is 503, and nothing was asked. If it is lost before the answer, this connection ends without one: then nobody knows whether it was done.
- `id` belongs to one list. `/v1/computers` of a server cannot be reached through this one.
- The companion looks at these computers too, and does there what is [below](#from-another-computer). It is told their names and never an `address`: see [What the companion sees](companion.md#what-the-companion-sees).
- A Swarm from before answers 404. Then the app starts `swarm hold`, which has only these requests, on a socket that answers nobody but the program that started it.

### From another computer

The companion of another computer does this here. Each of its requests has the header `Swarm-Asks: companion`. With that, all but `GET` and these is refused, so also answers, settings, keys and messages of the person. Commands of agents are refused here too.

| Request | What it does |
| --- | --- |
| `POST /v1/afar/join` `{by, name, number, new}` | works for this Swarm from now on, and returns `{number, packet, words}`, or `{why}` if it does not: `other`, `ended` or `own`. `name` is what the person calls it. Asked again it changes only that. `number` is that of the joining it knows of, and `new` says that it never asked before |
| `POST /v1/afar/news` `{by, number, saved, next}` | drops the news up to `saved`, and with `next` returns what happened since: `{packet, text, wake}`, or `{}`. Until they are saved the same come again |
| `POST /v1/afar/said` `{by, number, after, within, newest}` | what the person wrote in chats and to the companion here after the message `after`, the oldest first, and not longer ago than `within` milliseconds, if that is not 0: `{swarm, now, last, end, list}`, each with `thread`, `n`, `at` and `text`. At most 100 messages and about 40,000 bytes, long ones cut, or with `newest` the last 20. Those with a key or a password and threads that are `unlearned:` are left out. `last` is the next `after`, and `end` the last message there is. It is for [learning](companion.md#what-it-learns-by-itself); while the setting `learning` is `false` here, `list` is empty |
| `POST /v1/afar/leave` `{by, number, saved}` | no longer works for this Swarm: the own companion does again |
| `POST /v1/afar/threads` `{by, number, word, news, seen, key, title, text, goal, minutes, words}` | begins a thread, and returns its session. `words` is what the person said to that companion in this turn, if they began it: only then the thread can make [automations](#automations), and it and its tasks get these words for a text that has to be exact. Send it only if the joining said `words`: an older Swarm refuses it. `goal` is the ID of an open goal here |
| `POST /v1/afar/threads/{id}/messages` `{by, number, word, news, seen, key, text, words}` | writes to a thread. `words` is as above |
| `POST /v1/afar/threads/{id}/stop` `{by, number, word, news, seen}` | stops a thread with its tasks |
| `POST /v1/afar/threads/{id}/lead` `{by, number, word, seen}` | takes back a thread that the person took over. The other Swarm has made sure of their words |
| `POST /v1/afar/threads/arrange` `{by, number, word, seen, do, threads}` | archives, unarchives, pins or unpins threads, whoever began them. `do` is `archive`, `unarchive`, `pin` or `unpin`, and `threads` has 1 to 100 IDs. Refused with `news`: only a turn that the person began does this. Returns `threads`, each with `thread`, `title`, `was` if it was so already, and `not`, why nothing was done with it |
| `POST /v1/afar/goals` `{by, number, word, news, seen, goal}` | adds a [goal](#goals) and returns it. `goal` is as in `POST /v1/goals` |
| `POST /v1/afar/questions/{id}/answer` `{by, number, word, news, seen, answer, words}` | answers a [question](#questions) that is with that companion, only with what the person said. `answer` is as in `POST /v1/questions/{id}/answer`, and `by` in the question is `companion` |
| `POST /v1/afar/questions/{id}/pass` `{by, number, word, news, seen}` | passes one on to the person. If that was done already, it is no error |
| `POST /v1/afar/goals/{id}` `{by, number, word, news, seen, change}` | changes one, finishes it or opens it again. `change` is as in `PATCH /v1/goals/{id}`. A thread to take off that is not on it is no error |

- `by` is the ID of that companion, and `number` that of its joining. Any but the current one is refused: see [Joining](companion.md#joining-and-taking-off).
- `word` is the number of the person's message to it for which it does this. In a turn that news from here began, `news` is the number of that packet, and `word` what they said last before it. Without either nothing is done.
- `seen` is the `seq` of the last event from here that it had when the person said that. If the person wrote in the thread or stopped it later, they did not speak of that yet, and it is refused as for [the companion](#the-companion) here. A thread that it began itself needs that only after a stop, or to take it back. A goal needs it to get a thread of the person's own, or to be opened again with one.
- At most five messages go to a thread for one `word`, and because of `news` it begins at most five threads for one. The same `key` does it once.
- A thread that it began, or that the companion here did before it joined, has its ID as `afar` in `lead`, beside `started`. Its messages have the role `companion`.
- While it works here, the session of the companion here is `stopped` and has that ID as `lead.afar`, and what the person calls that one as `lead.name`, which changes with a `session` event. Threads with `afar` in `lead` have that name; it is missing if the other Swarm is too old to say it. A message to the companion here is refused. `POST /v1/companion/work_again` ends that and returns the same as `GET /v1/companion`; only the person's app does it.

## Connecting a provider

`connect` says how a person does it, whether or not it is done:

- `program`: a program on Swarm's computer has its own sign-in; `fix` has its `command` or a `link` to get it.
- `key`: the person pastes one. `key_page` is where to get it.
- `page`: the person signs in on a page in the browser.

`connected` says that there is a key or a sign-in, and `ready` that Swarm can work with it now. They are two things:
somebody can be signed in without being allowed to use the plan. Then `problem` says so in a sentence for the
person, and `fix` what to do: `do` is `key` (ask for one) or `page` (sign in, maybe again), and without `do` there
is a `link` to open or a `command`. `label` is for the button. `account` is who is signed in, if that is known.

`use` is there while a provider is ready and has something that the person has to know while agents use it, such as that a plan pays: show
`text` with the link (`label`, `link`) near the model or the box to write in when the model is from it, and also where usage is shown. Show `title` with
`about` once, after the first sign-in.

**A key.** `PUT .../key` `{"key": "..."}` asks the service first. If it does not take the key, the answer is 400 with
the reason and the old key stays. If it cannot be reached now, the key is kept and `problem` says so. The answer is the provider as
in `GET /v1/providers`. A key counts from the next request of every agent on. `DELETE .../key` removes it. No answer ever has a key in it.

**A page.** The page sends the browser back to 127.0.0.1, which is the computer with the browser, and Swarm can be on another. So the app waits there:

1. Listen on a free port of 127.0.0.1.
2. `POST .../signin` `{"port": 54321}` gives `{"link", "back"}`. Open `link` in the browser.
3. The browser asks your port for the path of `back` with something behind it. Answer with a short page such as "You can go back to
   Swarm". Ignore every other path.
4. `PUT .../signin` `{"address": "/auth/callback?code=..."}`: the path and all behind it, as it came, also if it has an `error` in it. The
   answer is the provider, or 400 with the reason.

The address is secret: do not show or save it. The rest of the sign-in stays in Swarm, so the address is of no use elsewhere. A new `POST`
ends the sign-in before it. `DELETE .../signin` signs out.

Commands of agents are refused here. There is no event when a provider changes: use the answer, or ask again.

**To choose a model**, take the `models` of every provider that is `ready`, with the `efforts` of each, and put it into the setting
`orchestrator` or `tasks`. `recommended` can be missing or have a model that is not in the list; if the list has it, it has the `id` from there.
A session or a setting can have another name of a model than its `id`: those are in `also`. It is the same model if the provider and the
`price` are the same. A list can have hundreds
of models, the recommended ones first, so let people search in it.

## MCP servers

The person can connect servers with tools of their own, of two sorts: a program on Swarm's computer, or an address that speaks Streamable HTTP.

    GET /v1/mcp
    {"seq": 812, "servers": [{"id": "m…", "name": "Files", "command": "npx -y some-server ~/notes", "variables": ["API_KEY"], "on": true,
      "state": "works", "tools": [{"name": "read_note", "description": "…"}], "left_out": 1}]}

| Request | What it does |
| --- | --- |
| `GET /v1/mcp` | all servers, in the order in which they were added |
| `POST /v1/mcp` `{name, command, variables}` or `{name, address, headers}` | adds a server and starts it, or with `"off": true` only adds it. `variables` and `headers` are like `{"API_KEY": "…"}` |
| `PATCH /v1/mcp/{id}` `{name, command, address, on, set_variables, remove_variables, set_headers, remove_headers}` | changes only what it has. A server that is on starts anew, and calls that were going on fail. `set_` is like above, and `remove_` a list of names. A program cannot become an address |
| `POST /v1/mcp/{id}/try` `{}` | starts it anew, now |
| `POST /v1/mcp/{id}/signin` `{port}`, `PUT` `{address}` | begins a sign-in in the browser, and takes its answer; see [below](#signing-in-at-an-mcp-server) |
| `DELETE /v1/mcp/{id}` | ends and forgets it, with its values and its sign-in |

All but `DELETE` and the `POST` of a sign-in answer with the server. It is mostly `starting` then, and an event `mcp` tells of each change: load the list again. Commands of agents can only look.

- **`state`** is `off`, `starting`, `works` or `wrong`. With `wrong`, `why` says in plain words what is wrong and what to do: show it as it is. With `wants_key` too, the server wants a
  sign-in or another key: ask for a header. With `sign_in` too, the person can sign in there in the browser: offer that first.
- A start can take a minute, as some programs are downloaded first. `works` is how it was at the last use: Swarm does not ask an address all the time.
- **A server that ended** is `wrong` until the next use of one of its tools, which starts it again. It keeps its `tools` in the list, so that agents still find them.
- **`tools`** and their descriptions are from the server, so they can be from anybody. `left_out` counts those that Swarm does not take: with a name that is not made of letters, digits, `_`, `-` and `.`,
  without a schema of the type `object`, or beyond the limits (200 tools, 20 KB for a schema, 300 KB together). A longer description is cut after 2,000 bytes.
- **`command`** is a line of shell, which starts in the person's home folder, with the limit on memory of the commands of agents. All that it starts ends with it, and with Swarm.
- **Values** of variables and headers are kept in `~/.swarm/keys` and are in no answer, only their names. In what a server says, Swarm puts `[key]` in their place. It does not look for a value with fewer than
  6 letters, for one that the server changed, or in pictures. Other programs of the person can see the variables of a program that runs, as with every program.
- **A key in the command or the address** is refused, and `error` says what to do: for a program a variable, which the command can also name, such as `--key $API_KEY`; for an address a header. Swarm knows a key by its
  looks or by what stands before it, so it can miss one. A service that takes its key only in the address cannot be used.

### Signing in at an MCP server

A server with an address can want the person to sign in, by the [authorization of MCP](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization). Then it has `sign_in`. It goes
as with [a provider that has a page](#connecting-a-provider): the app waits on a port of the computer with the browser, `POST .../signin` `{"port": 54321}` gives `{"link", "back"}`, and
`PUT .../signin` `{"address": "/auth/callback?code=..."}` brings what came back. The answer is the server, which starts with it, or 400 with the reason. `signed_in` says that there is a sign-in; it can be done anew at any time.

- **Which servers**: those that say who signs people in (RFC 9728, or as before June 2025 the server itself) and where (RFC 8414 or OpenID), take new programs by themselves (RFC 7591) and have PKCE with S256.
  For any other, `why` says what is missing, and a key as a header still works. A program that the service has to know before, by an ID or a page of its own, is not possible.
- **Swarm registers itself for each sign-in**, as many services take only the exact port. It asks for the rights that the server names; the person chooses on the page. If a right is missing later, the agent hears that, and the
  next sign-in asks for it too.
- **Renewing**: Swarm renews the access when it is about to run out or the server refuses it, once for all calls that wait, and has the new tokens on the disk before it uses them. If the service cannot be reached, the call
  fails and the next one tries again. If the service refuses, the server is `wrong` with `sign_in`, also after a restart. If Swarm is killed in the moment between the answer of the service and the disk, the person has to sign in again.
- **Where the tokens are**: in `~/.swarm/keys`, and in no log, error or answer here. In what a server says `[key]` stands in their place, also for the ones just before.
- **What a server names can be from anybody.** Swarm only asks, opens or gives a secret to addresses with `https://`, or with `http://` if they and the server are both on Swarm's own computer. They must not lead into a private network,
  unless the server is in one itself. Only the address of the server gets the access, and a redirect gets no secret. An answer has to come from the service that the person was sent to.
- **It ends** with the server, with another address for it, and with a header `Authorization`, which counts more. Swarm then also tells the service, if that has a way for it (RFC 7009). It does not do that for the old sign-in when the person signs in anew.
- A server on the computer of a connected Swarm with a page on `localhost` cannot be signed in at from another computer: the browser would look for it on its own.

The list without the values is in `~/.swarm/mcp.json`, which Swarm reads only when it starts. The Go side is `internal/mcp`. How agents use the tools is in [agents.md](agents.md#tools-of-mcp-servers).

## Hearing and speaking

Sound is always 16 bit PCM, little-endian, with one channel. Swarm says the rate. It goes from the client to the Swarm that has the
key, and from there to the service. Neither sound nor what was heard is saved or logged. Commands of agents are refused here.

**Can somebody?** `GET /v1/voice` has `hear` and `speak`, each with `ready`, `provider`, its `name`, the `model` and the `voice`. If one is
not `ready`, `problem` is a sentence for the person, and `do` says what helps: `connect` a provider, or `choose` one
or a model in the settings. It costs nothing.

**Who does it** are the settings `hear` `{provider, model}` and `speak` `{provider, model, voice}`. Without a `model` it is the recommended one, and
without a `voice` the provider chooses. Without a `provider`, or with `{}`, Swarm takes the first connected one that has a recommended model, and writes it into the setting.
After that only the person changes it, also by having the companion [make a voice](companion.md#its-voice), as with the [provider in use](providers.md#the-provider-in-use). What there is to choose from is in `GET /v1/providers`:

- `can`: `hear`, `speak` or both, also while it is not connected. So this says which ones to offer when nobody can yet.
- `hears` and `speaks`: the models, each with `id`, `name`, `price` and maybe `recommended`. `voices` have `id`, `name` and maybe `about`. They are
  there when it is `ready`. The IDs go into the setting as they are, without the provider in front. A key can allow only one of the two.
- `voice_only`: it has no models for agents, so do not offer to use it for them, and do not show it to somebody who needs a first provider.

What a provider is known to keep of the sound and the words is in its `about`. Show that before somebody uses it.

**The streams.** Both take a body that can go on while the answer already comes, and answer with a line of JSON for each piece of news:

| Line | What it is |
| --- | --- |
| `{"rate": 16000}` | always the first: samples a second. With `"turns": true` the sound comes in pieces, see below |
| `{"text": "Turn on the li"}` | heard, but still a guess: it takes the place of the guess before it |
| `{"text": "Turn on the light.", "final": true}` | this takes the place of the guess and stays. What comes next follows it. Put the pieces together as they are: spaces are in them |
| `{"sound": "AAAB…"}` | sound to play, in base64, always whole samples |
| `{"sound": "AAAB…", "said": "Good morning."}` | the same, and this piece of the text begins with it. All sound until the next `said` belongs to it. The pieces come in the order of the text and have its letters; spaces, and what nobody hears, can be missing between them. If the service does not say it, no line has it |
| `{"end": "done"}` | the last line if all went well. `silence` if hearing ended by itself |
| `{"error": "why", "kind": "limit", "until": 1766750000000}` | the last line if not. What came before it stays good |

- `POST /v1/hear`: the body is the sound, in chunks (`Transfer-Encoding: chunked`), sent as it is recorded. Wait for the `rate` before you send any. End the body when
  the person has finished, and read on: the last words become final, then comes `end`. After 30 seconds without a new word it ends by itself with `silence`: turn the microphone off.
- `POST /v1/hear?turns=true` is for a client that finds out by itself when the person has finished. If the first line has `"turns": true` too, the body is made of pieces: four bytes, little-endian, with
  the length of the piece, and then its sound. A piece with the length 0 says that the turn is over: what is still a guess becomes final at once, and more sound can follow. It does no harm if nothing
  was said. An older Swarm does not say `turns`: then send the plain sound.
- `POST /v1/speak`: the body is the text to read, all at once or in chunks while it is still written. Sound comes after the first sentence. Send only what is to be
  heard: Swarm reads everything as it is. Sound comes faster than it is played. If you read the answer only a few seconds ahead, a text that is stopped early costs less.
  To hear the first sentence sooner, begin before there is a text: Swarm then gets its connection to the service ready, which costs nothing and is not counted. It can break while it waits, so then begin again.
- **To stop**, close the connection. Swarm hangs up on the service at once.
- If nothing could begin, the status is 400 or 503 and the body is one line with `error` and `kind`. The kinds are `connect` and `choose`, as above, and those of
  [providers.md](providers.md#errors): `sign_in` (also for no money), `limit` with `until` if that is known, `busy`, `refused` and `bad`. `error` is always for the person.
- The answer is not cut into chunks and ends with the connection, so a simple client only reads lines.

To try it, with a provider that is connected (`arecord` gives sound at that rate):

    S="curl -sN --unix-socket $HOME/.swarm/swarm.sock"
    $S http://swarm/v1/voice
    arecord -q -t raw -f S16_LE -c 1 -r 16000 | $S -H 'Expect:' -T - -X POST http://swarm/v1/hear
    $S http://swarm/v1/speak -d 'Good morning.'

## Messages that are spoken

`"spoken": true` marks a message to a chat that the person said and did not type, and whose answer they want to hear. The model
is told so with the message: it answers in a few short sentences without lists, tables, code or links, and gives longer things to
agents or offers to write them down later. That holds for all it writes until the next message of the person without the mark,
which is answered as usual, so also for what it writes when a task ends. The `text` stays as it was sent, and the message has `spoken` when it is read.
For a session that is no chat the mark is refused. Nothing is read aloud by itself: for that send the answer to `POST /v1/speak` while it is
written, from its first finished sentence on.

**When the person had not finished.** Somebody can go on speaking after their message was sent and before they hear an answer. Then say nothing,
stop the step with `POST /v1/sessions/{id}/stop`, wait until that has answered, and send the rest as the next message with `"goes_on": true`. The model is told to
read it and the person's message before it as one, and that nothing it wrote in between was heard. What it had started, such as an agent, goes on, and it still
knows of it. A stop that comes after the message would stop the answer to it, so keep that order.

**When the person cuts an answer off** while it is read aloud, send `cut_at` with their next message: the last few words of the answer that they heard, such as
`"cut_at": "one agent is on it, and a"`, or `""` if they heard none. It can have at most 500 bytes. The model is told that nothing after these words was heard. Leave it out if nothing was
cut off or all of it was heard. A message that is typed can have it too, and one with `goes_on` if some of the answer was heard after all.

Both are told with the new message only, so nothing that was written before changes and what a provider has cached stays valid. They are not in the `text`: a
message has `goes_on` and `cut_at` when it is read, and a client does not have to show them.

## Files in messages

The person can send files of any kind with a message, to every session:

    POST /v1/sessions/{id}/messages   {"key": "…", "text": "…", "files": [{"path": "/home/me/photo.png"}]}

- **`path`** is a full one on the computer of this Swarm. If the client is on the same computer, it is the original itself: nothing is copied. A message has at most 20 files, and then `text` can be empty.
- A path that is missing, is a folder or cannot be read is refused with the name of the file, and nothing is sent. The same `key` gives back the same message, also if a file has gone since.
- Only the person sends files: not a command of an agent, and not the companion to a thread.

**What Swarm cannot reach**, because it was pasted or the client is on another computer, is given to it first, with `/v1/computers/{id}/attached` for another one:

    POST /v1/attached?name=photo.png&from=/home/me/Pictures/photo.png     the body is the file as it is

- `from` is where the original is on the computer of the person. Leave it out for something pasted.
- It goes to `sent/` in [the folder for files](files.md), under a name that does not exist there yet. It is written bit by bit and has no limit but the disk, where 2 GB stay free. As it gets a version like every file there, it takes its size twice. If there is no room, or it does not come whole, it is refused and no part of it stays.
- The answer is a file as below. Send its `path`, `from` and `pasted` as an entry of `files`. An older Swarm answers 404.

**A message has** `files` when it is read, also in its event:

    "files": [{"name": "photo.png", "path": "/home/me/photo.png", "kind": "picture", "type": "image/png", "size": 48211, "copy": false, "from": "", "pasted": false,
      "picture": {"id": "p…", "width": 800, "height": 600, "bytes": 48211}}]

- `kind` is `picture`, `pdf`, `audio`, `video` or `other`, by what is in the file, or by its name where that says more. `copy` is `false` if `path` is the original itself.
- `picture` is how it was when it was sent: a PNG at `GET /v1/pictures/{id}`, upright, and of an animated one the first frame. It is what the model gets and what a client shows, also if the file changes or goes later. It is kept as long as [those of tools](#tools).
- If a picture has no `picture`, `why` says in English what was in the way, such as that it is broken. Then it went along as a file.
  A PDF, sound and a video have `why` in the same way, such as if one is broken, larger than 12 MB, or too much together with the other files of the message, or if it is of a kind that Swarm passes on to nobody, such as MIDI or
  Matroska. Without `why` Swarm keeps it as it was when it was sent. Whether the model gets it is up to its `takes`: `why` does not say it if the model does not take the kind or the type, or if nobody knows.
- A task that a thread starts in answer to the person has the files of that message too.

**What a model gets itself** is in `takes` of each model in `GET /v1/providers`. Ask there, and keep no list of models, kinds or limits:

    "takes": {"picture": {"can": true, "types": ["image/png", "image/jpeg", "image/webp", "image/gif"], "most": 20000000}, "pdf": {"can": true, "types": ["application/pdf"], "most": 12000000}, "audio": {"can": true, "types": ["audio/mpeg", "audio/mp3", "audio/wav", …], "most": 12000000}, "video": {"can": false}}

- `can` says that the model takes it by the [price list](providers.md#pictures), and that Swarm can pass it on with this provider. Without `can` nobody knows it, and it counts as no.
  Sound goes to models of Google, OpenAI with a key and OpenRouter, and video to those of Google and OpenRouter. A ChatGPT plan, Claude Code and Fireworks get neither.
  A model of OpenRouter that cannot read a PDF itself takes it too: then a service [reads it first, for money](providers.md#pdfs-of-the-person).
- `paid` is there if it is so, and says what that service takes, in English, such as `"pdf": {"can": true, …, "paid": "$3 per 500 pages"}`. That number is made up: the real one is in the answer. Show it before the person sends a PDF that the model gets. An older Swarm does not say it.
- `types` and `most`, the bytes of one file, are what Swarm takes for it. What does not fit goes along as a file, and is not refused. For sound and video, `types` has those that the provider documents,
  each with the other names that the same kind goes by: `audio/mp4` is also there as `audio/m4a`, and `video/quicktime` as `video/mov`. `type` of a file in a message is always the first of them.
  Bare samples such as PCM are left out, because nothing in the file says how fast they are.
- An older Swarm has no `takes`.

What the agent is told, and how long it sees a picture: [Pictures of the person](providers.md#pictures-of-the-person), [PDFs of the person](providers.md#pdfs-of-the-person) and [sound and videos of the person](providers.md#sound-and-videos-of-the-person).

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
    `running`, all of its work is saved, unless `error` says otherwise. For a task see below.
    With `asks`, a running agent waits until the person answers: `call`, the ID of this question, `command`, `why` it
    is risky and `at`, since when. `command` is as it runs, or for a call of a tool as it is sent: show all of it, and write out what nobody could see in it.
    With `rests`, a running agent waits until that time, because the plan is used up or the
    service is too busy; `error` says which. Then it goes on by itself. With `tries` too, nobody said
    when there is room again, so Swarm only tries it then, and may have to wait again. Nobody has to do
    anything, and a stop works meanwhile.
    `since` is when it came into its status, so for a running one how long it works. `cost_nanos`
    is what its steps have cost so far, of a chat without its tasks; `unpriced` steps are missing in it.
    `spent` is where its time went while it was `running`, in all its turns, in milliseconds: `thinking` (the
    model), `commands` (and other tools) and `waiting` (for the person, the plan, a command that has not begun, its work to go
    in, or Swarm to be there again). Together they are its whole time. An event counts up to that event, an answer to a request up
    to now. What was before Swarm counted this is missing.
    `browser` says that it asks for the person's Chrome or has it: see [The person's Chrome](#the-persons-chrome).
    `context` is [how full its model is](#how-full-the-model-is).
  - `message`: a finished message without its text. If your live copy has the
    same `step` and `try` and as many bytes as `text_bytes` and `think_bytes`,
    it is the message. If not, get it with `after=n-1&limit=1`.
  - `step`: a finished step with its tokens and cost, once, when it ends.
  - `shortened`: the model got the conversation in short, right now; see [How full the model is](#how-full-the-model-is).
  - `project`, `environment` or `automation`: the card or automation as it is now.
  - `gone`: the `kind` and `id` of a project, environment or automation that was removed.
  - `setting`: the new value.
  - `goal`: the goal as it is now, after each change of it; see [Goals](#goals).
  - `question`: the question as it is now, after each change of it; see [Questions](#questions). Commands of agents do not get it.
  - `file`: a file as it is now, after each new version and each change of its tags; see [Files](#files).
  - `design`: the companion wears this character now; see [Its character](#its-character).
  - `look`: how the app looks now, all of it; see [How the app looks](#how-the-app-looks).
  - `learned`: `true` when what the companion learned has changed, and never what it is: get `GET /v1/learned` again.
  - `mcp`: `true` when an MCP server has changed, or how one is, and never what: get `GET /v1/mcp` again; see [MCP servers](#mcp-servers).
  - `counts`: how many work and wait now, whenever that changes; see [The companion](#the-companion).
- `reset`: you are too far behind (changes are kept for 7 days). Load
  everything again and go on from this update's `id`.

Show messages by `step`, then `n`.

## How full the model is

`context` of a session has these, in tokens. What is not known is missing: show that as not known, and not as zero.

- `used`: what the conversation took after the last answer. It is missing before the first answer of a model, so also after another one was
  chosen, right after the conversation was made shorter, and if the model does not count.
- `holds`: what the model holds. Before its first answer, the `context` of the model in `GET /v1/providers` can say it.
- `shortens`: from about how many on the conversation is made shorter (compacted), by Swarm or by the provider itself. This can be far below `holds`.
- `by`: who named `shortens` and does it, `swarm` or a provider such as `claude`. Only `swarm` keeps to it. A provider named it last, and can do it earlier or later:
  do not show it as a fact. It is also not certain if `by` is missing, as from an older Swarm.
- `shortening`: that happens now.

A session comes with each change of it, so also with each finished step. Without any of these there is no `context`.

    GET /v1/sessions/{id}/shortened
    {"shortened": [{"session": "s…", "step": 41, "at": 1798451885179, "by": "claude", "tokens": 390019}]}

From the answer of that `step` on, the model has what was before in short. There is at most one for each step. `by` is `swarm`, or the provider that did it by itself.
`tokens` is what the conversation had before, if that is known. What Claude Code did before Swarm noted this is missing. The messages always stay whole:
[providers.md](providers.md#a-conversation-that-gets-too-long) says what the model gets.

## Usage and cost

A step is one answer of a model. Each has:

- `model`, what was asked for, and `served`, the one that answered, if the provider says so;
- `input`, everything the model read, including `cache_read` and `cache_write`, and `output`;
- `cost_nanos`, the list price in billionths of a dollar. It is `null` if the price is
  not known. Show that as missing, not as zero;
- `paid`: `plan` if a subscription covers it, `money` if it is on a bill, or nothing if that
  is not known. The cost is the list price in both cases, so on a plan it says what the
  same work would have cost without one.

A turn is everything that follows one message: it begins at the `step` of a message whose role is
`user`, `update` or `companion`, and has every step before the next such message.

Totals can be split by `day`, `hour`, `project`, `chat`, `kind`, `session`, `provider`, `model`,
`served`, `place`, `result`, `paid` and `automation`, also by several with commas. `plan_nanos` is the part
of `cost_nanos` that a plan covers, and `unpriced` counts the steps that are missing in it. By `automation` only the agents that its runs started count,
not what was said in its thread.

With Auto, a model's look at a command of an agent is counted too: as a step of that session with
the `result` `check` and a number below zero. So are the notes that make a [long conversation](providers.md#a-conversation-that-gets-too-long)
shorter for the model, with the `result` `shorter`. And so is each run in which the companion [learns](#what-it-learned) about the person, with `learn`. The messages here always stay whole.

Each time of hearing or speaking is one too, with the `result` `hear` or `speak` and no `session`. Split by `kind` it is `voice`. It has `sound_ms`, and
`characters` if it was spoken. Tokens are there if the service counts them.

To show totals live, load them once, follow the stream from their `seq`, and add each `step`.
Load them again after the connection ended.

When a step is stopped or fails halfway, the service does not say how much was written, so
its `output` and cost are too low. One that an [update](dev.md) cut off is made again, and what it had used is a step of its own with a number below zero.

## Chats and tasks

A session has a `kind`: `chat` for the Orchestrator, `task` for one that was started
in a project, `companion` for [the one](#the-companion) that runs chats, or none. A task has `chat`, the one it belongs to, and `project` and
`environment`. Make a chat with `POST /v1/sessions` `{"kind": "chat", ...}`.

The work of a task goes into `into`, a branch of the person, when the agent is done:

- `merging`: that happens now. The task is still `running`, and can go back to its agent.
- `merged`: the commit there. `branch` is gone then.
- `waits`: why finished work cannot go in yet. Swarm goes on trying.
- `unfinished`: the agent ended without finishing, for example with a question. Its work
  is on `branch`.

`minutes` is how long it may work before its chat is told, and `late` says that this was done. Nothing is cut off.

`POST /v1/tasks/{id}/merge` brings in work that stayed on `branch`.

A message with the role `update` is from Swarm, not from the person: a task that
ended, works for too long or was stopped by the person, or an automation.

## The companion

The companion is one conversation that never ends. It runs chats, here called threads, for the person. Each Swarm has exactly one: it makes it
by itself, and `POST /v1/sessions` with the kind `companion` is refused. It begins threads, reads all of
them, writes to its own, and is woken when something happens there. A thread in which the person writes is theirs until they give it back.

    GET /v1/companion
    {"seq": 812, "session": {"id": "s…", "kind": "companion", "title": "Companion", "status": "idle", …},
     "name": "Companion", "working": 2, "waits": 1}

**Its session** is like that of a chat: use its `id` for messages, also [spoken ones](#messages-that-are-spoken), the live text, steps, cost, `stop` and `model`.
It is not in `GET /v1/sessions`, but its `session` events come like all others, so keep it apart by its `kind`. The ID never changes.

- **Model.** It uses the setting `orchestrator`, like all chats. An empty `model` means that it did not answer yet.
  If there is no model to use, it ends as `failed` and `error` says why.
- **Stop.** `POST /v1/sessions/{id}/stop` makes it `stopped`, also if it did nothing just then, and so does `POST /v1/stop` without `chat`. From then on only a
  message of the person lets it go on; what Swarm writes to it waits until then. `POST /v1/stop` with its ID as `chat` stops its tasks too.
- **Tasks.** It can be the `chat` of a task or an automation, and hears of them like a chat.
- **Cost.** `cost_nanos` of its session, or `GET /v1/usage` by `kind` (`companion`) or by `chat` (its ID, with its tasks). It is in every total. A thread that it began counts as a chat.

**Its name** is the setting `companion_name`, one text such as `"Max"`: `PUT /v1/settings/companion_name`. Until the person gives it one it is "Companion".

- The `title` of its session is always the same, so a client shows that, and hears of another name with the `session` event like of any title.
- It has at most 20 letters. Spaces around it and line ends go. One in which nothing can be seen, that is longer or that holds a key is refused, and the old one stays.
- It is not the name of a [design](#its-character): another character does not change it, and it changes no design.
- The companion is told its name, and changes it with its tool `character` when the person says so, such as "you are Max now". Commands of agents are refused.
- `name` in `GET /v1/companion` is the same. A Swarm from before has no `name` there: then do not offer to change it, as it would keep the setting and do nothing with it.

**How things are.** `working` is how much works and `waits` how much waits for the person: a risky command that they have to allow, or a [question](#questions) that is with them. A thread counts with all its tasks as
one, and only in `waits` if anything in it waits. An agent without a chat and each task of the companion count one by one. The companion counts only
if it waits itself. When a number changes, the event `counts` has both: `{"working": 2, "waits": 1}`. Load `GET /v1/companion` once and follow from its `seq`.

**What wakes it.** A thread that it began has ended and nothing in it works any more, has failed, waits for the person to allow a risky command, or works
for longer than its `minutes` (then it has `late`). It hears of a thread of the person's own too, and of one that they took over, except how long it takes, while that is on an open [goal](#goals). What it hears names the goals of the thread and what counts as done there. What happens within two seconds, or while the companion works, is one message with the role `update`. A [question](#questions) does not wait these two seconds. Each thing is told once,
also if Swarm is killed. Nothing wakes it while it is `stopped`, nor while the rules for [automations](#automations) hold them back: paused, or beyond the
limit for plans or money at the provider that it uses. Then `held` in `GET /v1/companion` says why, if there is something to tell. It is told when that is over.

**What the app shows.**

- **News.** `news` of its session is the number of its last message that is for the person. If it is above the last one they saw, there is something new. Swarm sends
  the message to their devices too if it was woken and they did not ask. A turn that failed is news too: its last message has `cut`, and no `text` if nothing was written, and
  `failed` with the reason, which stays there. `error` of the session has it too, until the next turn begins. A turn that was stopped is no news, nor is waiting for a limit.
- **Quiet turns.** If nothing matters, its turn ends with a message that has `quiet`: it says "Nothing to report." and nothing else. With any other word beside that it is news. Leave out all from the `update` that began the turn up to it. While such a turn goes on, show at most that it
  works: whether it is for the person is known at the end.
- **A risky command** in a thread is in `asks` of the task that waits, as always. The companion [reads all of it](companion.md#risky-commands) and tells of it. Show the command itself with the buttons, as it is in `asks`: only
  `POST /v1/sessions/{id}/answer` by the person allows it.

**In a thread.** A chat that the companion began has `"lead": {"started": true}`, and `stopped` in it after the person stopped the chat, see "A stop" below. `asked` is in a
chat of the person's own in which they had it write, until that has ended. `taken` is below. `afar` is there if [the companion of another computer](#from-another-computer) has it. More can be in `lead` later.
What the companion wrote has the role `companion` in place of `user`, with the `text` as it wrote it. The model is told that this is
what to do, but not the person's word or permission. Tasks that the chat starts because of it get it as the words of the companion.
With it the model of the chat, and such a task, get what the person had said to the companion in that turn, without keys and at most 1,000 bytes, for a text that has to be exact. It is not in the `text` of
the message. If something else than the person began the turn, there is none.
Such a message never answers a risky command: only `POST /v1/sessions/{id}/answer` does.

**Whose a thread is.** As soon as the person writes in a thread that the companion began, it is theirs. The same change that saves their message puts
`taken` into `lead`: the number of that message. Clients get it with the `session` event. From then on Swarm refuses what the companion wants to write or stop there. It can still read
the thread, and sees how it is, but nothing in it wakes it, unless it is on an open [goal](#goals): then the companion hears when it ends, fails or asks for an OK, to look at the goal. It stays the person's all the same.

- **What the app shows.** While `lead` has `taken`, one quiet line below the message with that number says that the thread is theirs now, with "Give it back". While it has `stopped`, the line is at the
  end and says that the companion does nothing there after their stop, or with both that the thread is still theirs. A thread with `started` and without `taken` has a tag with the name
  of the companion at its top. So the tag goes when the person takes the thread over, and comes back when they give it back.
- **Give it back** is `POST /v1/sessions/{id}/give_back`. Then `taken` is gone, so the line goes too. If the thread is the companion's already and not `stopped`, as another client was first, nothing
  changes and the answer is the session. In a chat that the companion did not begin it is refused.
- **Telling the companion** to go on with it does the same, and the app has nothing to call: the event comes when the companion takes it back. Swarm lets it do that only with words that
  the person said to it in the turn it works on, and after they last wrote in the thread or stopped it. What a thread, a file or Swarm itself says is never enough.
- **What does not take it over**: a stop, an answer to a risky command, another model, or a message to one of its agents.
- **A stop** by the person holds for the companion until they say otherwise, whosever the thread is and whatever worked there: its own turn, only its agents, or nothing any more.
  `POST /v1/sessions/{id}/stop` with the thread, `POST /v1/stop` with it, and `POST /v1/stop` without `chat`, which means every thread, all do that. From then on the companion can neither
  write nor stop there, also on an open goal, and nothing that happens there wakes it.
  - They say otherwise by writing there, by giving it back, or by telling the companion after the stop. Then it may go on in that turn, and the stop is over once it writes there.
  - In a thread that the companion began `lead` has `stopped` meanwhile. The `status` can be another: `idle` if its own turn was over, or `running` if one of its agents ended and it goes on with that,
    as `POST /v1/sessions/{id}/stop` leaves its agents at work. A thread of the person's own shows nothing of it, but the rule is the same.
  - A stop does not change whose the thread is: `stopped` and `taken` can both be there. A message of the person ends `stopped`, and makes the thread theirs. Giving it back ends both, and works
    with `stopped` alone too. The thread itself does nothing until somebody writes there.
  - A stop of the companion is not one of the person, nor is it one of the thread if the person stops a single agent.
- **What the companion hears.** It is told once that a thread was taken over, in an `update` that begins no turn, and once that it was given back. That wakes it, and it hears then too
  if the thread has ended or failed or if a command waits there, unless it was told that already because of a goal. If it took the thread back because the person said so, it knows, and is not told.

**What it does itself**, in the limits that Swarm sets it. An app does not need these, and commands of agents are refused:

| Request | What it does |
| --- | --- |
| `POST /v1/companion/threads` `{key, title, text, goal, minutes, model, effort}` | begins a thread with a first message, and returns its session. With `goal`, the ID of an open goal, it is on that from the start. `minutes` is 60 if left out. Without a `title` it is called after the text, and without a `model` it uses that of all chats |
| `POST /v1/companion/threads/{id}/lead` `{words}` | takes back a thread that the person took over. `words` are what they said to it for that, word for word |
| `POST /v1/companion/threads/{id}/messages` `{key, text}` | writes to a thread that it began and that is not the person's now, or to one of the person's own in a turn in which they spoke to the companion after they last wrote there, or while it is `own` on an open [goal](#goals). After a stop by the person only what they say to it later counts, in any thread |
| `POST /v1/companion/threads/{id}/stop` | stops a thread with its tasks: one that it began and that is not the person's now, or one of the person's own in a turn in which they spoke to it after they last wrote there. After a stop by the person as above |

At most five of its messages go to one thread until the person says something, there or to the companion. In turns that no message of the person began, it begins at most five threads
until they write to it again. What is beyond that is refused, and it has to go to the person.

### Finding and archiving threads

`GET /v1/threads/search?text=bank+transfer` finds chats, at most 20: `{"threads": [{"thread": {"id": "s…", …}, "archived": true, "pinned": true, "in_title": true, "places": [{"n": 12, "role": "user", "at": 1, "text": "…"}]}], "left": 3}`.

- All words have to be in one message, in any order and also as a part of a word; those in the title count for each message. It looks at what the person, the chat and the companion wrote, not at the answers of tools or news.
- Those with all words in the title come first, then those that changed last. `places` are the last two messages with it, `n` is the number of each. A chat found only by its title has none.
- `left` is how many chats were not looked through, as there were 20 or it took longer than 6 seconds.

The companion has this as its tool `search_threads`, for all computers. With `arrange_threads` it archives, unarchives, pins and unpins chats: it sets the settings `archived:` and `pinned:`, so clients
hear of it with the event `setting` like of any change. It may do that with any chat, whoever began it, but only in a turn that the person began: else Swarm refuses it, whatever a thread or news says.

### Goals

A goal is something that the person wants to get done. The companion keeps them apart from its conversation, which gets shorter for the model: at each step it is told all open
goals with the newest state of their threads, and in short up to five that were done in the last seven days. The person can do the same with these requests:

    GET /v1/goals
    {"seq": 812, "goals": [{"id": "g…", "want": "a shop for my tea", "done_when": "somebody can buy", "stands": "It has no till", "waits": "choose a bank",
      "threads": [{"id": "s…"}, {"id": "s…", "own": true}], "status": "open", "created": …, "updated": …}]}

- `want` is what they want, in their words, and `done_when` what counts as done; each has at most 1,000 bytes. `stands` is where it stands, in one sentence, and
  `waits` what waits on the person; each has at most 400. Only `want` is needed. What is not known is empty, and `waits` is missing then.
- `status` is `open` or `done`, and `ended` is when it was done. The list has all open goals, the oldest first, and then up to `limit` that are done, the last one first.
- `threads` are the chats on it, at most 20. Their state, cost and time are in their sessions and tasks.
- `POST` `{key, want, done_when, stands, waits, threads}` adds an open goal, with `threads` as a list of IDs. At most 30 can be open.
- `PATCH` changes only what it has: `want`, `done_when`, `stands`, `waits`, `status`, `add_threads` and `remove_threads`. So two clients at once lose nothing of each other. `{"status": "done"}`
  finishes a goal and empties `waits`, and `{"status": "open"}` opens it again. Nothing removes a goal.
- Each change is an event `goal` with all of the goal. Follow from the `seq` of the list. A change by the person does not wake the companion: it knows at its next step.

**What a goal allows.** `own` says that the thread was the person's own when it was put on the goal. While the goal is open, the companion may write there without being asked each time, at most
five messages as everywhere, and it hears when that thread has ended, failed or asks something. So only these put such a thread on a goal, or open a goal again that has one: the person with a request, and the companion in a turn in
which they spoke to it after they last wrote in that thread. The same holds for a thread that they took over. Its own threads it puts on a goal at any time. One that it began is never `own`, so a goal does not give it back after the person stopped or [took it over](#the-companion): only what is said there does.
While such a thread is on an open goal, the companion hears when it ends, fails or asks for an OK, and then finishes the goal or says what is missing. It cannot write there or stop it.
What the person stopped rests until they say otherwise. A goal never allows a risky command.

A goal has only threads of its own Swarm. The companion of another computer has [requests of its own](#from-another-computer) for them, with the same limits.

Commands of agents can neither read nor change goals with these requests.

### What it learned

The companion [learns by itself](companion.md#what-it-learns-by-itself) from what the person writes. This is for the person's own page of it:

    GET /v1/learned
    {"seq": 812, "on": true, "items": [{"id": "l…", "text": "Wants small commits", "at": 1798451885179, "thread": "s…", "message": 12,
      "computer": "c…", "name": "box"}], "did": 214, "kept": 96, "last": 1798451890000, "cost_nanos": 41000000}

    GET /v1/learned/did?text=tea+shop&from=1772402400000&to=1780261200000
    {"did": [{"id": "l…", "text": "Sold the tea shop", …}], "more": 3}

- `items` is the picture of the person now, what matters most first, at most 25 lines of at most 300 letters each, in any script. A line whose first sentence alone is longer has all of that sentence, up to 2,000 letters.
- `did` is how much there is of what they did. `GET /v1/learned/did` gives that, the newest first and at most 60, and in `more` how many fit too. `from` and `to` are milliseconds and can be left out: go on with the `at` of the last one plus 1 as `to`, and leave out those that you have, as several can be from the same moment.
  With `text`, those with any of the words, and those with most of them first; then no `to` leads to the rest.
- `GET /v1/learned/kept` gives in the same way what the companion [keeps of its own work](companion.md#what-it-keeps-of-its-own-work), and `kept` is how much there is. It is no word of the person and not about them, so show it apart from `did`.
  `thread` is the companion, and `message` the one in its conversation that it is from. `PATCH` and `DELETE` take these too. A Swarm that does not give `kept` keeps none yet.
- `at`, `thread` and `message` say when and where they last wrote what it was learned from. `computer` is the ID in `/v1/computers` and `name` what that one was called; both are missing for
  this one. Open the thread there, or say only the name if it is no longer in the list.
- `since` is there if an entry of `did` or `kept` was made of several, and says when the first was from. Swarm changes, joins and removes these entries by itself, so an ID can be gone.
- `PATCH` `{"text": "…"}` puts a line or something they did right and returns it, with `corrected`, the time. `DELETE` forgets it. Of `items` and `did`, `text` has at most 300 letters, and of `kept` 500, or as many as the entry has now.
  `DELETE` gives `{"kept": 3, "learned": 1, "changed": 1}`: so many other entries of what the companion keeps of its own work, and of `items` and `did`, went too, because they are [about the same](companion.md#how-both-keep-themselves-right). A model judges that, so the answer can take up to 40 seconds, and nothing is gone before it. Of `changed` more only the part about it went. An older Swarm leaves out some or all of these. After a `PATCH` nothing that the person wrote before it is read for learning any more. After a `DELETE` the rest of it still is, without what was forgotten.
- `PUT /v1/settings/learning` `false` turns it off, and `true` on again. Without the setting it is on. While it is off nothing is learned, the companion is not told any of it, and nothing goes into `kept` or is found there. It stays here until it is forgotten.
- `PUT /v1/settings/unlearned:{id}` `true` keeps a thread out: what came from it is forgotten within seconds, and nothing in it is read. Set it on the computer of the thread, before the memory first runs if you can. `false` lets what is written from then on count again.
- `behind` is there while old messages are still read, and says up to when they are. The picture changes only after that.
- `held` says why nothing is learned now, for the person. `last` is when it last read something, and `failed` why it learned nothing then.
- `cost_nanos` is the list price of all runs so far, and `unpriced` how many are missing in it. In the [usage](#usage-and-cost) they have the `result` `learn`, and belong to the session of the companion.
- The event `learned` says that something changed. Follow from `seq`, and load it all again.

These are the companion of this Swarm only. Ask the Swarm whose companion works: one that rests keeps its own list, learns nothing and says so in `held`. Commands of agents and the
companion of another computer are refused, also `GET`. A Swarm from before answers 404: then show nothing of it.

### Questions

A question is data of its own: who asks, one short sentence, and two choices that the one who asks wrote. Own words are always possible too. It is the same for an agent, an Orchestrator and the companion.

    GET /v1/questions
    {"seq": 812, "questions": [{"id": "q…", "thread": "s…", "title": "Shop", "place": "my-pc", "text": "Which bank?", "choices": ["The one you have", "A new one"], "waits": true,
      "with": "person", "way": [{"who": "agent", "session": "s…", "title": "Build the till", "at": …}, {"who": "orchestrator", "session": "s…", "title": "Shop", "at": …}, {"who": "person", "at": …}],
      "status": "open", "created": …, "updated": …}]}

- **Show the block** for each one with `status` `open` and `with` `person`. No other is for the person now. `thread` is the chat that it comes from, and `title` what that was called then. For a question of the companion, `thread` is
  the companion's own session. An agent without a chat is its own `thread`.
- **Which computer** it is from is the one whose list or live stream has it: ask each Swarm, as for sessions, and answer there. `place` is only the name that this computer gives itself.
- **`way`** has who asked, and then everybody who got it, with the one who has it now last. `who` is `agent`, `orchestrator`, `companion` or `person`; the person has no `session`. So `way[0]` asks, and with a `companion` between
  that one and the person, the companion passed it on: show it in its conversation too.
- **`choices`** are always two, and the first is what the one who asks recommends. `waits` says that they cannot go on without the answer. Nothing else waits for it.
- **`files`** is what somebody has to look at to answer, such as the pages to choose between: up to five paths in the [folder for files](#files), such as `["site/logo-ideas.html"]`. It is missing if there are none. **Show them at the question**,
  also where the companion passed it on. They are on the computer that has the question, so ask that one: `GET /v1/files?path=site/logo-ideas.html`, with one `path` for each.
  Each file was there when it was asked. One that was just written can be missing in that list for a moment, and then comes as an event `file`. One that was deleted or moved since is not in the list: say so with its path.
  The question keeps only the path, so what you get is the file as it is now.
  In a question that the companion of this computer asked itself (`way[0].who` is `companion`), one can be on another computer: see [Files on another computer](#files-on-another-computer).
- **`offer`** marks "what next": two next steps after something is done. Show the same block, but not as something that waits: it is not in `waits` of the counts and there is no notification.
  It becomes `withdrawn` by itself when somebody writes in that chat, or with a newer offer. There is at most one for each chat, and it goes to the person at once.
- The list has all open ones, the oldest first, and then up to `limit` that ended, the last one first. Each change is an event `question` with all of it. Follow from the `seq`. Nothing removes a question.

**The answer of the person** is `POST /v1/questions/{id}/answer` with `{"choice": 1}` or `2`, or with `{"text": "…"}` for own words, and a `key`. It returns the question. They can answer also while it is with somebody else.

- Then `status` is `answered`, and `answer` has `by` (`person`, `orchestrator` or `companion`), its `session`, the `choice` if it was one, the `text` in any case, and `at`. `message` is the number of the message with it in the session
  of `way[0]`: it was saved in the same change, so the one who asked is told exactly once. That message has the question's ID as `answers`. Do not send the answer as a message too.
- The answer of the person has the role `user` there, but it takes no thread over from the companion. That of the companion has the role `companion`. In a task that of its Orchestrator has the role `user`, like all that it writes there: `answer.by` says whose it is.
- **The first answer counts.** A second one is refused with 400, and `error` says what was answered. With the same `key` it is no second one.
- `"spoken": true` is for an answer that the person said. It counts as [spoken](#messages-that-are-spoken) only for a chat or the companion that asked the person itself, and is no error elsewhere.
- **What it never does:** allow a risky command. That is only `POST /v1/sessions/{id}/answer`, whatever a question says.

`withdrawn` means that nobody has to answer any more, and `why` can say the reason, such as what the one who asked gave with `take_back`. If the person had it (the last of `way`), show them that it is gone, and why; the same if somebody else answered it. The person puts an offer away with `POST /v1/questions/{id}/withdraw` `{}`. A question they answer in their own words.

**The way up.** An agent asks the Orchestrator of its chat. An Orchestrator asks the companion if that leads the thread, else the person: so also if the person took the thread over or stopped it, or if the companion is stopped or held back.
Who has it gets it as an `update`, and answers or passes the same one on. What they still have when their turn ends goes on by itself. When the person answers, everybody in between hears it, which wakes nobody.
If the person takes over or stops a thread, its questions that are with the companion go to them.

- **While the companion works** it reads a question of this computer at its next step. One from another computer waits until its turn is over. If it is not at a question within two minutes, because it works long or its computer is off, the person gets it.
- **Who passed a question on** can still answer it while the person has it, but only in a turn in which the person wrote to them. So an answer that somebody types to the companion as a message counts too, if the companion gives it on.
- **An agent that ends its turn with an open question** has `unfinished` in its session, and the question has `waits` from then on. Its work does not go in. The answer lets it go on.
- **Who is stopped** no longer waits: what an agent asked becomes `withdrawn` if it is stopped, and so does all that a thread asked if it is stopped with its agents. A stop of a chat alone leaves what that chat asked. If a task moves to another chat, its open questions have that one as `thread`, and `way` goes on from there.

What the one who asks and the ones in between do has requests too, but an app does not need them:

| Request | What it does |
| --- | --- |
| `POST /v1/questions` `{key, from, text, choices, files, waits, offer, command}` | the session `from` asks. With `command`, `text` says why, and there are no choices. `text` has at most 300 bytes and each choice 120. `files` are paths in the folder for files, or full ones below it, and may be left out. If one is not there or lies elsewhere, nothing is asked, and `error` says which. A session can have three open questions |
| `POST /v1/questions/{id}/pass` `{from}` | the session `from`, which has it now, passes it on |
| `POST /v1/questions/{id}/withdraw` `{from, why}` | the session `from`, which asked, takes it back |

There is no request for an answer of an Orchestrator or the companion: each answer that comes over the API is the person's.

**An older Swarm** answers `GET /v1/questions` with 404. Then say that this computer needs a newer Swarm before its questions can be shown. One that does not know `files` never has them in a question, and refuses to be asked with them. Commands of agents can neither read, ask nor answer questions with these requests.

### Commands for the person

What an agent, an Orchestrator or the companion cannot run itself, because it needs the person at a terminal, it gives them with the tool `give_command`: `sudo`, or a sign-in. That is a [question](#questions) with `run` in it, so
it comes in the same list and event, counts in `waits`, and is taken back in the same way. It goes to the person at once, also from a task.

    {"id": "q…", "thread": "s…", "title": "Shop", "place": "my-pc", "text": "Signs you in to Google Cloud, so that I can read the logs", "choices": ["Run it in a terminal", "I do not run it"],
      "run": {"command": "gcloud auth login", "state": "waits"}, "with": "person", "status": "open", …}

- **Show** all of `run.command` with its line breaks, `text` as the reason, and the computer whose list it is from: it runs there. Say that the AI gets what the terminal shows.
- **To run it**, open a terminal with the program that a Swarm leaves in its folder, after a real click of the person and never by itself: `~/.swarm/program run --stay ID` here (with `--dir` before the ID for another folder than `~/.swarm`), and
  `ssh -t NAME '~/.swarm/program run --stay ID'` for another computer. That terminal must not be started by Swarm itself or a command of an agent, and not with `systemd-run` as a service: it would be [refused](agents.md#who-speaks). `--stay` waits for Enter at the end,
  so that the window does not close before it was read. `swarm run` without an ID lists what waits. Both show the command with its lines
  numbered, and what nobody could see in it written out, as `swarm allow` [does](agents.md). It runs exactly as it was given.
- **Not to run it** is the answer `{"choice": 2}`, or own words, for example that they did it elsewhere. `{"choice": 1}` is refused with 400 and runs nothing: only a terminal does. `swarm refuse ID` declines too.
- **It runs once.** Any second terminal is refused, also after the end. For another try the AI has to give it again.

`run.state` says how it is. The question stays `open` while it is `waits` or `running`, and `running` can be neither answered nor taken back: to end it, the person closes the terminal.

| `state` | |
| --- | --- |
| `waits` | nobody has begun it |
| `running` | it runs in a terminal since `started` |
| `ended` | it came to its end by itself. `code` is the exit code, and is missing for 0: only that means that it worked |
| `declined` | the person said no, or something else |
| `closed`, `killed` | the terminal was closed, or it was killed. Nobody knows how far it got |
| `lost` | Swarm lost the terminal, for example because `swarm run` was killed |

After its end the question is `answered`, by the `person`, and `answer.text` says in one sentence how it ended. The one who asked gets that as an `update` with the command, the exit code and what the terminal showed, and goes on: `answer.message` is
its number. Only the first 10 and the last 5 KB of a long output are in there, and [keys that Swarm knows](providers.md#keys) are left out. If it was `declined`, the message is the answer of the person, as with any question. If an agent
was stopped while its command ran, the question is `withdrawn` then, the command runs on, and the agent reads how it ended when it goes on.

- **What is typed** goes through `swarm run` and is not kept. What the terminal repeats of it on the screen is left out as `(typed)`, also a password that was typed before the prompt was there. If a program itself writes what was typed, as some do that edit the line, the AI gets that.
- **What runs** has the mark of agents' commands, for it was an AI that wrote it: it cannot answer, allow or run anything as the person. What it runs with `sudo` has more rights than that, and could take the mark off.
- **It begins** in the home folder, in `bash` as after a sign-in.
- **After a turn that such an end began** the companion has the limits of any news, as the person wrote nothing to it.

An app needs no more than that. `swarm run` itself uses two requests, which commands of agents and the companion of another computer cannot:

| Request | What it does |
| --- | --- |
| `POST /v1/questions/{id}/run` `{key}` | says that this terminal runs it, with a new `key`, and gives the question as a line. **The answer stays open** as long as the terminal is there: if the client ends it, the command is `lost`. If Swarm ends it, because it starts again, the same `key` goes on within 30 seconds |
| `POST /v1/questions/{id}/ran` `{key, state, code, output}` | how it ended: `ended`, `closed` or `killed`. Twice is once. It also puts right what was `lost` |

It works only on Linux. An older Swarm knows no `run`, and an older app shows such a question with its two choices, of which only the second one works.

### Its character

What the companion looks like is a design: one text, as [avatar.md](avatar.md) says. It is kept here, so that every client shows the same.

    GET /v1/designs
    {"seq": 812, "worn": {"id": "d…", "name": "Octo", "text": "name: Octo\n…", "at": …}, "before": [{"id": "d…", …}]}

- `worn` is the one that it wears. `null` means that none was chosen yet: show Pip. `before` has the last ten others, the last one first. `at` is when it was put on last.
- `POST` `{text}` puts on a text, and `{id}` one from `before`. The answer is the design. The one that was worn goes to `before`, and a text that is there already is not kept twice, but
  put on again with the `id` that it had. To put on what is worn already changes nothing. An `id` that is no longer kept is a 404. Of two clients at once the later one counts, and the other design is in `before`.
- Each change is an event `design` with all of the design that is worn now. Follow from the `seq`. Move your own `before` along in the same way, or load it again when you show it.
- Pip is in `before` only if somebody put on his text. A client that wants to offer him has it itself, as `app/src/looks/pip.txt`.

**A client checks a design before it draws it.** It can come from anybody, and Swarm cannot draw. It refuses only what is longer than 16,000 bytes, is not plain text, has no `name`
or one with more than 24 letters, or holds a key. All else in [What is not allowed](avatar.md#what-is-not-allowed) is up to the client, for each design from here, also one from an event or from `before`:

- If a client refuses the design, it goes on showing the character that it showed before, or Pip if there was none, and says why. It does not put on another one for that: another client may be able to draw it.
- For a text that the person pastes in, it does that check first and sends only what passes.

Commands of agents can read the designs, but not put one on.

### Drawing for the companion

The companion changes its character itself when the person asks for it, with its tool `character`, which also changes [its name](#the-companion).

It can list the ready characters, those in `app/src/looks`, and put one on by its name. Nothing is drawn for that, so no client has to be there. Clients hear of it as when the person chose it: the event `design`, with the same text.

For all others it reads the design and how to write one, has a design drawn, looks at the picture, and wears it.
Of these it can only wear the text that it tried last, if that was drawn without a complaint and it got the picture in a step before.
A design with the name of Pip or of one that is kept, but another text, is refused until the companion gives it a name of its own or says with `same` that it is that look, a little changed. Swarm cannot draw, so a client does:

1. A client that can draw follows the live stream with `draws=true`.
2. An update there has `"draw": {"id": "w…", "text": "name: Octo\n…"}`. It has no `id` of an event and does not come again. Only one client gets it, the one that connected last.
3. Check the design like any other, draw it, and answer with `POST /v1/drawings/{id}`: `{"png": "…"}` in base64, or `{"wrong": "…"}`, what is wrong with the design in plain words.

- The picture has the nine states, three in a row: idle, listening, thinking, then speaking, working, needs the person, then done, trouble, asleep. It is a PNG with at most 3.5 MB and 3,000 pixels to each side.
- Swarm waits 45 seconds. If the stream of that client ends before, nobody else is asked. Then, or if no client can draw, the companion hears that and tells the person. An answer that comes too late is a 404.
- Draw it beside what is on the screen. The person has asked for nothing at this client, so show nothing of it.

Commands of agents can neither follow with `draws=true` nor answer. Nothing but the companion itself can ask for a drawing.

### How the app looks

Theme and font are kept here, so that the companion can change them and every client shows the same.

    GET /v1/look
    {"seq": 812, "look": {"theme": "t…", "font": "", "own": [{"id": "t…", "name": "Moss", "bg": "#14201a", "text": "#e6ede4", "accent": "#d9a441"}]}}

- `theme` is the ID of a ready theme, `graphite`, `ink`, `dusk`, `paper` or `sand`, or of one in `own`. `font` is `lato`, `jetbrains`, or empty for that of the theme.
- `look` is `null` as long as nothing is kept. That is not the same as the usual look: hand over what the client had before with `PUT`, also if it is the usual one. If it is not `null`, show what is there.
- `PUT` takes all of the look, without `seq`, and replaces it, `own` too: a theme that is not in it is deleted. The answer is the look as it is kept, with colors in small letters. Of two clients at once the later one counts.
- Refused, with nothing changed: more than 20 themes in `own`, a name that has not 1 to 24 letters or holds a key, a color that is not `#rrggbb`, an `id` that is empty, longer than 64 bytes, there twice or that of a ready theme, and a `theme` that is not there.
- Each change is an event `look` with all of it. Follow from the `seq`. What is there already changes nothing and gives no event.
- Swarm does not look whether colors can be read. The client corrects them when it shows them, and leaves the look as it is kept.

The companion does it with its tool `appearance`, and only in a turn that the person began: it shows the look, puts on a theme or a font, makes and changes themes in `own`, and goes back.
Swarm keeps the last 20 looks for that, also those that a client replaced, so send a color when the person lets go of it and not on the way. Going back also gives a changed theme its colors from before. It deletes none:
what was made since stays in `own`, and a theme that was in the look before and deleted since is there again. If one of these would be too many for the 20, it stays deleted, or going back is refused if it was the one that was on.

It is not in `GET /v1/settings`. An older Swarm on the same folder leaves it as it is, and shows it there as the setting `appearance`. A Swarm from before has no `/v1/look` and answers 404: then the client keeps the look itself.
The app keeps a copy, and what Swarm had when both were last the same. It sends only what the person changed since then, on top of what is there now, so that two apps never answer each other: `app/src/look.rs`.
The look of the app is that of the Swarm whose companion the person talks to. Commands of agents and the companion of another computer can read it, but not change it.

## Files

Agents and chats keep files in one folder, and Swarm keeps earlier versions: [files.md](files.md) says how. There is no request that changes a file: whoever wants to writes into the `folder`.

    GET /v1/files?tag=shop&tag=report
    {"seq": 812, "folder": "/home/me/.swarm/files", "tags": [{"tag": "report", "files": 3}, {"tag": "shop", "files": 5}],
      "files": [{"id": "f…", "path": "plans/shop.md", "tags": ["shop", "report"], "n": 4, "at": …, "modified": …, "size": 1830, "hash": "9f…", "by": {"session": "s…", "kind": "chat", "title": "Shop"}}]}

| Request | What it does |
| --- | --- |
| `GET /v1/files?tag=&deleted=true&limit=100` | the files, those that changed last first, at most 1,000. With several `tag` a file has to have all of them. With `deleted=true` those that were deleted come too. For the next page give the `at` and `id` of the last one as `before` and `before_id`, and keep the `seq` of the first page |
| `GET /v1/files?session=` | only the files that this session or one of its tasks made or changed, or perhaps did, also if somebody else changed them later: see [below](#the-files-of-a-chat). It can be a chat, a task or the companion; 404 if there is none |
| `GET /v1/files?path=` | only the file with this path, or with a `/` at the end those directly in that folder. `path=/` is the `folder` itself. Several `path` are possible. So the `style.css` of the page `plans/shop.html` is `path=plans/style.css`, and all beside it are `path=plans/` |
| `GET /v1/files/{id}?before=&limit=100` | `{file, versions}`: one file and its versions, the newest first. For older ones give the lowest `n` so far as `before` |
| `GET /v1/files/{id}/versions/{n}` | the content of a version, as it is and not as JSON, also parts of it with `Range`. That of the newest version can change, and `Cache-Control` says so: ask again with its `ETag`. The others never change, so a client can keep them. 404 for a version with `deleted`. With `?aside=1` up to its `aside` it is a state that is kept beside the version, the oldest first |

- **A file** has its newest version in it: `n` is the number of that, and also how many there are. The `id` stays with the path, also after the file was deleted and came back.
- **The newest version can be replaced** under its `n`, with another `hash`, `size`, `at`, `by` or `maybe`, as what one agent does in a turn is [one version](files.md#one-turn-is-one-version). So do not take the same `n` for the same content, and read the newest again after an event.
- **`aside`** is how many states a version replaced that can have been somebody else's. They are kept, and no list has them. Say so.
- **`tags`** of the list are all that there are, whatever `tag` says. They count deleted files only with `deleted=true`.
- **When.** `at` is when Swarm saw the version, and `modified` when it was changed by what the file itself says. Show `modified` if it is there: after a time in which Swarm was off, `at` is only when it started.
- **Who.** `by` is certain. `maybe` is a list of agents that can have done it: say "perhaps", never that they did. Without both nobody knows, so do not say that it was the person. `title` is what the session is called now, and a task has the `chat` it belongs to.
- **`hash`** is the SHA-256 of the content. Two versions with the same one are the same.
- **`deleted`** says that the file was deleted with this version, which has no `modified` and no `hash`. The content before is in the version below it.
- **Changes.** Each is an event `file` with all of the file, `tags` too. Follow from the `seq` of the list. Put it in place of the one with that `id`, and take it out if it is `deleted`. The `tags` with their numbers follow from the files, or load the list again.
- **`wrong`** says in English why some changes are not kept now, such as a full disk. Show it.
- **The content can be from anybody.** It comes with `Content-Disposition: attachment` and a `Content-Type` that is only guessed from the name. Do not run it, and show a page only where it reaches nothing.
- Files on another computer are at `/v1/computers/{id}/files`, with the events of that one. An older Swarm answers 404. The `folder` is there too, so the app cannot open a file in it with a program here.

### Files on another computer

The companion names one as `swarm://box/site/logo.svg`: the `name` of that computer in `/v1/computers`, in whatever case, and the path in the folder for files there. No path in a folder can look like that.

- **Show it like a file of here**, but ask the Swarm there: `/v1/computers/{id}/files?path=site/logo.svg`. If it does not answer, say so in its place. A space in the name can be written as `%20`.
- **It counts only in what the companion of this computer writes:** its messages with the role `assistant`, and `files` of a question that it asked itself. Anywhere else, so in a thread, in news and in all that comes from `/v1/computers/{id}`, it leads nowhere.
  Otherwise a server could have files of another computer shown.
- **Swarm does not look there.** It takes such an address in a question without knowing whether the file exists, and nothing is copied. From anybody but the companion it refuses the question.
- A question from a thread there has plain paths, also after the companion passed it on. They are on the computer that has the question.

Commands of agents can look at all of this.

### The files of a chat

To show beside a chat what was made in it, load `GET /v1/files?session=ID&deleted=true&limit=1000`, with further pages if there are more. `tag`, `path` and the rest work with it, and `tags`
counts only these files. Each file is as it is now, whoever changed it last, and has `its`: the numbers of the versions that are from this chat or its tasks.

    {"id": "f…", "path": "plans/shop.html", "n": 4, …, "its": {"by": [1, 3], "maybe": [2]}}

- **`by`** is certain, and **`maybe`** is not. A file with only `maybe` was perhaps not made there at all: say so in the list too. A version in neither is from somebody else, or nobody knows.
- **In the versions** of `GET /v1/files/{id}`, one is from the chat if `session` or `chat` in its `by` is the ID of the chat, and perhaps if that is so for one in its `maybe`.
- **Changes.** Follow from the `seq` of the first page. The event `file` has no `its`, so work it out: take the `n` of the event out of the `its` you have, and put it into `by` or `maybe` if the version
  is from the chat, as above. A file that then has any `its` belongs to the list, with what the event says of it. Order by `at`, the highest first. `KeepFile` in the Go client does this.
- **Keep the deleted ones** and do not show them. If such a file comes back by somebody else, only your list knows that it is of this chat. A deletion by the chat is a version of it too.
- **A task can go to another chat.** If a `session` event has another `chat` for a task than before, and one of the two is this one, load the list again.
- A task of the companion counts as the companion's, but a thread that it began does not: ask for that by its own ID.
- An older Swarm does not know `session` and `path` and answers with all files: there no file has `its`. So with `session` leave out files without it, and with `path` look at the path.

## The person's Chrome

A thread can ask for the person's own Chrome: [chrome.md](chrome.md) says how that works. A session of the kind `chat`, or a task without a chat, then has `browser`. A task of a chat never has it: look at its chat.

    "browser": {"state": "asked", "why": "look up the order on shop.example", "since": 1798451885179, "browser": "Chrome", "doing": "reads shop.example"}

- `state` is `asked` until the person has answered, `on` when they allowed it, and `waits` while a step waits for their OK. They answer both in Chrome, never here. `asked` and `waits` count in `waits` of the [counts](#the-companion), also if nothing in the thread works.
- `since` is since when it is in that state. `browser` is the name of the Chrome, once there is one. `doing` is the last thing done there, with at most the site.
- It is missing if there is nothing. Each change is an event `session`.
- `GET /v1/browser` gives `{"connected": [{"browser", "name", "since", "mode"}]}`. `mode` is what the person chose there for the steps of all threads, `"auto"` or `"bypass"`: see [Auto or Bypass](chrome-plugin.md#auto-or-bypass). It is always the one of now, only informs, and cannot be changed here. It is missing if the plugin is older. There is no event for it. If `connected` is empty, nobody sees a request that is `asked`: say that Chrome has to be opened, or the plugin added. The request comes up as soon as one is connected.

The other two are for the plugin's helper:

| Request | What it does |
| --- | --- |
| `POST /v1/browser/work` `{browser, name, version}` | connects a Chrome. The answer stays open, one JSON a line: `ask`, `over`, `step`, `cancel`, or `{}` every 10 seconds. The open requests come first. A second connection with the same `browser` ends the first |
| `POST /v1/browser/said` `{browser, …}` | with one of `answer`, `ended`, `has`, `waits` and `did`. `mode` stands beside `has`, and alone after each change. Refused with 400 if that Chrome is not connected, or if nobody asks any more. No step goes to a Chrome before it said `has` |

`wire/browser.go` has all their fields. All of this is refused for commands of agents and for the companion of another computer, also `GET`.

## Automations

All runs go on in its `chat`, the one where it was made. Without one, or if there is none with that ID any more, the next run makes one, and from
then on `chat` names it. Each run is a turn there, or with `project` a task of that chat. A run that is due while the chat is `running` begins once
that is idle, and `why` says so meanwhile. `state` and `said` are how the last run ended, and `last` is its task if it had a project.
[orchestrator.md](orchestrator.md#automations) says the rest.

By the clock, an automation has `at`, its next time, and `every`, `days` and `until`. With `after`, the ID of
a project (a name or nickname is taken too), it starts after work went into the branch of that project and has none
of these: a request with both is refused. Then these are different:

- `wait`: a run begins when nothing more went in for so many milliseconds, at most an hour. Left out
  it is 120,000. Five times that after the first, a run begins although more goes in. A change
  moves `at` at once if work waits for its time; if the new time is over, the run begins.
- `new`: how many pieces of work are in that no run was told of yet.
- `at`: when the next run begins. It is 0 while there is nothing new, which does not mean that the automation has
  ended. When it is over and the run has not begun, the work waits, and `why` says for what. After a run that
  could not begin it is 0 with `new` above 0.

`made` is there if the person had it made through the companion, and `changed` if they had it changed so last: `name` is what they call that
companion, `words` what they had said to it, and `at` when. Swarm sets them, and leaves out what a request says there.

One with `look` is no work but [something outside Swarm that the thread `chat` waits for](orchestrator.md#waiting-for-something-outside). Only a thread can make it. Its `name` says for what, `at` is the next look,
`until` the end and `every` the time between two looks. `why` says why it rests, if it does. It is in the list and the events like the others, and `gone` once it is over. `DELETE` ends it. `PATCH`, `POST` and a run of it are refused. In `look` are:

- `url`, and `part` if only the first match of this regular expression counts.
- `saw`: what was there first, cut after 1,500 bytes and without keys. It is empty if nothing was.
- `seen`: when Swarm looked last, in milliseconds, and `error`: why that look failed, if it did.
- `mark` and `led`: for Swarm itself, to compare, and which automations led to it.

`PATCH` with `after` ends the times, and with `at` ends `after`. Work that waits is forgotten when `after`
becomes another project or the clock. [orchestrator.md](orchestrator.md#after-work-went-in) says what counts
as work and what happens to it while something holds a run back.

## Dev mode

The setting `dev` is `{"on": true}` for a Swarm that keeps itself at the newest commit of its branch dev;
[dev.md](dev.md) says how. It can also have a `folder`, the repository on this computer, and a `remote`, the
address to use in place of GitHub. Setting it again, also without a change, makes Swarm look at once.

In the status, `dev` has `on`, and while that is true:

- `state`: `looks` before the first look has ended; `newest`; `builds` or `restarts` while there
  is a newer commit; `failed` if the newest one is not taken; `stuck` if something is in the way of every commit.
- `newer`: the commit that is to run.
- `why`: what is in the way, or in the state `newest` which place could not be read.
- `looked`: when it last looked.
- `failed`: the last commit that was not taken, with `commit`, `why` (several lines) and `at`, until another one is.

When Swarm goes over to a newer commit, no agent begins anything for up to 10 seconds. Then the live stream ends and is there again after about a second.
For three more seconds it answers, but still no agent begins; a message is taken, and its agent begins after that.

## Releases

Only a Swarm that was installed ready-built has `release` in the status, while dev mode is off; [updates.md](updates.md) says how it works:

- `runs`: the version of now. `newer`: the one that this is about.
- `state`: `looks`; `newest`; `loads` while a newer one is loaded and tried; `ready` if it waits for the person;
  `restarts`; `failed` if it did not work here; `stuck` if something is in the way.
- `why`: what is in the way, also in the states `newest` and `ready`. `looked`: when the last look got an answer.
- `failed`: the last one that was not taken, as for dev mode, with its version as `commit`.

`POST /v1/update` with `{"version": "0.2.1"}` goes over to it, if it is `ready` or `failed`. With `{}` Swarm only looks at once.
Both are refused for commands of agents. Going over is as in dev mode, and there is no event for a change: ask again.

## Counting the first start

`GET /v1/onboarded` answers `{"counts": true}` if the end of a first start would be counted here now: only by a release, outside dev mode, without `SWARM_NOT_COUNTED` in the environment, and as long as there is no file `onboarded`
in Swarm's folder. `POST /v1/onboarded` makes that file, sends this one request to `https://swarmagent.dev`, and answers the same without waiting for it. `counts` is then whether it was tried. Commands of agents cannot do that.

    POST /api/onboarded HTTP/1.1
    Host: swarmagent.dev
    User-Agent: Swarm
    Content-Length: 0
    Connection: close

It has no body, and `Swarm` is the same for everybody. A proxy in the environment is used. After 10 seconds it gives up, and it is never tried again.
A client says that it is counted before it calls this, and does not call it if the person turned that off. In the app that is the switch **Count that I finished this setup**, which Swarm hears nothing of: see [What Swarm counts](../README.md#what-swarm-counts).

## Delivering

Swarm [puts checked work on a branch of a remote](delivering.md) if the person turned it on for a project. `GET
/v1/projects/{ref}/delivery` and each entry of `deliveries` in the status have the setting: `on`, `check`, `quick` (may be empty),
`remote`, `branch`, `key` (a path), `folder`, `from` and `minutes`. And how it is:

- `state`: `off`, `waits`, `checks`, `pushes`, `done`, `bad`, `behind` (the remote has something that is not here), or `stuck` (no answer about the
  commit, or it was refused, also by the [quick part](delivering.md#the-quick-part) when it is in the branch already).
- `commit` is the one that this is about, `since` when it began, and `why` says more, for `bad` also what is done about it, such as which task repairs it. `said` is the end of the output of a check
  that was not good, and `failed` how many in a row.
- `done` is the last commit that is on the branch of the remote, seen there at `done_at`.

`PATCH` changes only what it has. Without anything, `{}`, Swarm goes on after it gave up. It is refused for
commands of agents. There is no event for a change: ask again.

## Tools

A message of the `assistant` can have `calls`: the tools it wants, each with `id`,
`name` and `input`. Each answer is a message of its own with the role `tools`: its
`text` is the answer, and its one entry in `calls` says which call it belongs to and
whether it `failed`. Events leave out inputs over 1,000 bytes; load the message to
see them. If the answer has pictures, that entry has `pictures`, also in events: each with its `id`, `width`, `height` and
`bytes`. They belong to the answer, after its text. Load one with `GET /v1/pictures/{id}`. Swarm keeps the newest 1,000 and at most 500 MB of them, in all
sessions together, so show the size in place of one that is gone. Whether the model still sees a picture does not change this. A call without an answer is running or waits for its turn. The answer of a command that takes long
says only that it goes on; what it wrote is in the answer to a later call, or in an `update` if the agent wanted to end.
