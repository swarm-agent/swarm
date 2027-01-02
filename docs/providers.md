# Adding a provider

A provider connects Swarm to one AI service or program. Everything Swarm needs
from it is in [`internal/provider/provider.go`](../internal/provider/provider.go);
nothing else in Swarm knows which providers exist.

Look first at [what is there](#a-service-with-a-plain-api) for a service with a plain API.

1. Make a package `internal/provider/NAME` with a type that has `Status` and
   `Open`, and a chat that has `Step` and `Close`. With a key it also has `SetKey`, with a page
   to sign in on `SignIn`, `Answer` and `SignOut`.
2. Add one line to `daemon` in `cmd/swarm/main.go` and one to `bench/provider`.
   If it can hear or speak, see [Voice](#voice).
3. Give `Status` a `Name`, one sentence `About` it, and, when it is not ready, a `Fix`: the
   app shows them to somebody who has never used it. The recommended models come from
   swarm-models with the prices.
4. `go run ./bench/provider NAME/MODEL` shows whether all of it works. It makes about 15 short calls to the
   real model, so an agent runs it only if the person asked for that.

## The provider in use

One provider is in use on each computer. The companion with all chats, and all agents with the checks of commands, use the
[two models](orchestrator.md#two-models) that it recommends, unless the person chose others. Its name is the setting `provider`. Swarm finds it once: the one of the
newest thread, or without any work the first one that is ready. If several are ready then, there is none until the
person says which.

After that only the person changes it. Connecting another provider does not, and neither does trouble with this one, a
sign-out, removing it, or a restart. While it is not ready, new work is refused with the reason and what to do, and a
command whose check needs it waits for the person. Nothing goes to another provider instead. A provider that
recommends no model cannot be in use, but its models can be chosen.

## What a step is

One step is one time the model writes. It ends when the model wants tools or has
finished. Swarm saves each step as one unit, runs the tools, and gives their
results as the news of the next step.

- **A plain API** sends the history and the news with each step, and streams the
  answer.
- **A program with its own loop**, like Claude Code, stays open between steps. It
  waits for its tools while Swarm saves and runs them.

## Promises

- `Step` gives text to `Out` the moment it arrives.
- If the provider has to make a step again after text was given, it calls
  `Out.Restart` first.
- When the context ends, `Step` returns within a second.
- Every call has an ID that is unique in the conversation, and valid JSON as input.
- Tokens are counted also when `Step` returns an error: they were paid for.
- A provider that gives `Reply.Used` or the error `Full` gets a history whose beginning is left out later. So `State` may only be about
  its own step there, never an ID under which the service still has the whole conversation.
- `Setup.History` is enough to continue, also without `State`: Swarm may have been
  killed, or the person may have changed to this provider in the middle.
- `State` is the provider's own. Swarm saves it and gives it back unchanged, only
  to the same provider. Keep signed thinking and conversation IDs there. Claude Code
  goes on with its own copy of the conversation, also as another of its models, and is told what
  others did since. If Swarm made the history shorter (`Setup.Shorter`), it is told that one anew.
- A provider that makes the conversation shorter by itself calls `Setup.Again` right then, if it is there, and gives the model that text before it goes on.
- Errors are a `provider.Error` whose kind says what can be done. Trying again
  inside a step is the provider's job, because only it knows the service.
- `Reply.Seller` says whose prices count, and `Reply.Paid` whether a plan covers the step.
  If a step asked the service more than once, `Reply.Requests` has each of them, because
  a long request can cost more for each token.
- `Reply.Model` is the model that answered, as the service names it, or empty if it
  does not say. A name that is asked for can stand for another model.
- Keys and sign-ins never go into errors, `State` or logs: see [Keys](#keys).

## Prices

Models and prices are kept in one place, the swarm-models repository. Swarm has a small copy of
what it needs, `internal/prices/list.json`, so that it runs without that repository. Never change
the copy by hand: change swarm-models, generate it, then run `go run ./internal/prices/update`,
which reads the folder next to this one and says what is new. `checked` is the day the seller was
last read.

Models that only hear or only speak are apart, in `hear` and `speak` of their seller. They are taken from ElevenLabs, Google and OpenAI. A price can be for
a minute of sound, for a million characters or for a million tokens, or several of these: then what the service counts decides. The recommended ones are `hear` and
`speak` in the recommendations of swarm-models. Without them the models can be chosen, but Swarm takes none by itself. Models for a conversation are left out: they hear and speak at once, and their price for a minute covers both.

Only the normal price counts, not the one for batches, for more speed or for a region. A
model that is not in the list has no cost until it is; its steps get one at the next start.

## Errors

The kind of a `provider.Error` decides what happens:

| Kind | When | What the core does |
| --- | --- | --- |
| `SignIn` | no key, a wrong one, no money, not allowed | ends the step, and the person reads why |
| `Limit` | too much for now, with `Until` if the service says when it ends | waits, and makes the same step again |
| `Busy` | the service or the network has trouble | the same, up to six times |
| `Full` | the conversation no longer fits | makes it [shorter](#a-conversation-that-gets-too-long) and the same step again, or ends the step if that does not work |
| `Cut` | the answer reached the length limit; its text is kept | ends the step |
| `Refused` | the model or a filter does not want to answer | ends the step |
| `Bad` | asking again gives the same | ends the step |

After each of them the next message goes on with the conversation. `Limit` and `Busy` are no failure: the core closes the
conversation, waits until `Until`, or a little longer each time, and makes the same step again. If the person chooses another model, it does not wait any longer.

**How full it is.** `Model.Context` is how many tokens a model holds and `Reply.Used` how many of them the conversation
takes after a step. Both are 0 if that is not known, and `Context` also if the provider makes room by itself, as Claude Code
does. `Set.Model` gives the first, and `used` in the table `steps` has the second.

**What the person sees of it** is [`context`](api.md#how-full-the-model-is) of the session, from `internal/core/full.go`. A provider that makes room by itself
says it with `Reply.Holds` and `Reply.Shortens`, from which Swarm does nothing else, and calls `Setup.Shortens` when it begins to make the conversation shorter, and when it has.
The table `shortened` keeps where that was, also for Swarm's own way. Leave out what the provider does not know for certain.

Of Claude Code this is known (looked at with 2.1.358):

- Taken: what the service counted for the last message. It comes with each step.
- What the model holds: `contextWindow` in the `result` of a turn, and before that the answer to the request `get_context_usage`, if it does not go by a smaller window.
- From where on it compacts: also from `get_context_usage`. It can go by a smaller window than the model has, such as 400,000 of 1,000,000, and decides that while the first
  turn runs: until then it names a number that is wrong later. So Swarm takes one only if the smaller window is named with it, or after the turn. During the first turn it can be unknown.
  Also after that it is not certain: with a played model it named about 367,000, 599,000 and 967,000 for the same one from process to process, and did not compact with 700,000 taken. So
  `context` has it with `by`, and the app says that Claude Code named it last and can do it earlier or later. Only Swarm's own point is marked in the bar.
- That it compacts, and has: the `system` lines `status` with `compacting`, and `compact_boundary` with the tokens before. How far it has come nobody says.
- An older Claude Code may not know `get_context_usage`. Then where it compacts stays unknown, and what the model holds is known after the first turn.

## A conversation that gets too long

`internal/core/shorter.go` makes it shorter for the model. It is the same for tasks and chats and for every provider that gives `Used` with a
`Context`, or `Full`. Claude Code does this itself, but for the companion Swarm mostly does it [before that](#ahead-of-time). It only gives `Full` if what it is told at once is too much, such as all that another provider did.

- **When.** Before a step that would begin with 80 % of `Context` taken, or when the service says `Full`. Only what the model
  itself counted says how much is taken. After a change to a model that has counted nothing, Swarm guesses it, at three bytes for a token.
- **What the model gets then.** One message with what was asked, word for word, and with notes; after it the last steps as they were, up to
  a quarter of the room. The first message and the newest have precedence if what was asked is more than an eighth of the room (at most 60 KB);
  a very long one loses its middle, and older ones are only in the notes. The cut is always before an answer of the model, so its calls keep their results.
- **The notes** are written by the model of the session with its effort, in a conversation of its own without tools: what was asked, decided, done, found and is
  open. It gets the notes from before and the steps that are left out now, with long results cut to 2 KB, in pieces if they are too many.
- **Pictures go first.** All but the newest [leave](#pictures) before any text does.
- **Nothing is lost.** All messages stay in the database and visible. The table `shorter` has what the model gets instead, saved in one change with the
  cost of the notes, as steps with the result `shorter`. After a kill before that the notes are made again; after it they count.
- **It ends.** For one step this happens at most three times, also over restarts, and each time less is left: the second and third time results of tools
  are cut to 4 KB and 1 KB. If that is not enough, or the first message alone is too long, the agent ends and says so. If the notes
  cannot be written, it goes on without until the service says `Full`, and then ends with the reason. A limit or a busy service only makes it wait.
- The service has to read the shorter conversation anew, because its cache is of the old one.

`go run ./bench/services long` shows it with the stand-in, whose notes are perfect. How good those of a real model are, it does not say.

### Ahead of time

The conversation of the companion never ends. So `internal/core/ahead.go` makes it shorter while the person is away, with every provider, also with Claude Code: that one is told the
shorter conversation anew with the next message, see `Setup.Shorter`.

- **When.** Only while no session works at all and the companion is idle. After an hour in which neither the person wrote nor the companion answered, from half of the point on at which it would have to
  happen, or from 150,000 tokens on if that is less. From three quarters of that point on five quiet minutes are enough. If nobody says where that point is, Swarm takes 160,000 tokens for it.
- **Why then.** After an hour the services have forgotten what they had cached, so the next message would have them read the whole long conversation anew anyway. It is made for at most about 60 % of that
  size, so the conversation has to grow a good deal before it happens again.
- **Nobody waits.** A turn that begins meanwhile goes on with the conversation as it was. The shorter one is saved when that turn is over, and counts from the next on.
- **What it costs.** The model of the companion, with its effort, reads once what leaves the conversation, with long results of tools cut to 2 KB, and writes the notes. If there are notes from before, or more than one part, it is
  asked once more to make one of them. It is counted as `shorter`. Tried once with Claude Opus and a small made-up conversation: 17,000 tokens read and 4,000 written, in 32 seconds, for $0.21 at the list price. A long one takes several times that.
- **What holds it back:** a stop of the companion, paused automations, a plan that is used up, and another computer that it works on. After a failure it is tried again an hour later.
- **The first time** with a long conversation of Claude Code, all of it is read, but at most the newest 1.2 MB. The notes say so if something older is missing.

It can still happen in the middle of a turn: if the person never pauses for so long, if agents work all the time, or if one turn is very long. Then it is as before, by Swarm or by Claude Code.

### What the companion keeps

Its conversation gets shorter again and again: mostly ahead of time, else by Swarm or by Claude Code itself between two turns or in the middle of one.

**Kept for certain**, because Swarm has it in its database and tells the model again, before it goes on:

- all open goals: what the person wants, what counts as done, where it stands, what waits on them, and their threads;
- the facts about the person, also one that it was told to remember in the same turn;
- its newest threads and all that work, how each is and whose it is, and its rules and the projects.

**In its memory**, when Swarm made the conversation shorter: what was decided, done, found, recommended and left open, with the day, also what the companion itself did and said. It looks there with `look_back`:
see [What it keeps of its own work](companion.md#what-it-keeps-of-its-own-work). The model writes that in the same answer as the notes, so what it leaves out is not there. If Claude Code did it by itself, all since the last time
goes into the memory when Swarm does it the next time.

**Only in the notes** that the model writes: everything else that was said. Swarm's own way also keeps what the
person wrote, word for word, within the limits above. Claude Code keeps only its last messages as they were: in the middle of a long turn even the message that began the turn can be only in its notes. The person still sees all of it.

**How it gets there.** Swarm tells it with the first step after it made the conversation shorter itself. Claude Code goes on by itself, so Swarm asks for its [hook](https://code.claude.com/docs/en/hooks) `SessionStart` with `compact`,
and Claude Code puts the answers into the very next request. Of an answer with more than 10,000 characters it gives the model only the beginning, so there are 20, with at least 90,000 bytes together. What is beyond that comes with the next step.

`go run ./bench/claudecode` shows both ways, with the lines `keeps`. There the installed Claude Code runs unchanged: when it makes the conversation shorter, what it keeps and the hook are real. Played are
the model, its notes, which say nothing, and the number of tokens, which says that the model is nearly full. So it shows what Swarm tells the model, and not what a real one makes of it or how good its notes are.

## A service with a plain API

`internal/provider/plain` has what they all need, so a new one is only its protocol:

- `Service.Stream` asks once and gives each server-sent event. Five minutes without a byte are `Busy`.
- `plain.Step` around it makes a step again when that can help soon: up to three times in all, with `Out.Restart`. The core does
  the longer waiting. Return `Service.Broken()` if the stream ended before the answer did, and `plain.Garbled` for a
  call whose input is no JSON. Count the tokens of each time in `Reply.Requests`.
- With `Service.Renew`, a request whose token was refused (401) is made once more with a new one.
- `Service.Failure` sorts an error of the service by its status and what it says. Give it those in a stream too. If a service
  has words of its own, add them there.
- `plain.Keyed` is a whole `Status` and `SetKey`: it only needs a `Check` that costs nothing. Without a key it asks nobody.
- A model that can also have other names, as with Claude Code, has them in `Also`. `Set.Names` in `internal/provider/provider.go` says which
  names are one model: whoever compares models asks it.
- `plain.Models` makes the list of models from the price list. A provider can also take the list from the account.

`internal/provider/responses` is the Responses API of OpenAI, and `openai` its two providers: see [OpenAI](#openai-with-a-key-and-with-a-chatgpt-plan).

`internal/provider/completions` is the protocol "chat completions" on top of that. `openrouter` and `fireworks` are the example: each is
an address, a check, the efforts, and the few fields that only it knows. The thinking that a service wants back is in `State`, with
the model it is from, because another one may not take it.

In `daemon` give the provider `safe.Of(NAME)` for its secret and `at(NAME)` for its address, which is empty but in a benchmark.

## Voice

A provider can also hear and speak: `provider.Hearer` and `provider.Speaker` in [`internal/provider/voice.go`](../internal/provider/voice.go), next to
`provider.Keyed`. `internal/core/voice.go` does the rest: who does it, the end after silence, hanging up, counting and the cost.
[api.md](api.md#hearing-and-speaking) has what clients see. `internal/provider/script/played.go` is the example: a whole provider with a key and only voice, in 140 lines.

1. **What it has.** `Check` of `plain.Keyed` gives `Hears`, `Speaks` and `Voices` with the `Models`. `plain.Hears` and `plain.Speaks` make the lists from the
   price list; `has` says which of them this code and this key can use. If a key allows only one of the two, leave the other list empty, and say in `Problem` which right it lacks. It is normal that a provider can do only one of the two; then it has only that interface. Without models for agents set `VoiceOnly`: then it can be connected and never be in use.
2. **Hearing.** `Hear` opens a `plain.Socket` with `Service.Dial`, which puts the key into the head as with every request. `Rate` is what the service wants to get.
   `Next` gives each guess as all that was said since the last final piece, not only what is new, and puts the space between two final pieces at the beginning of the second.
   `Turn` says that the person has finished for now: let the service make its guess final at once, and take more sound after it. With `turns` in `Hear` the client says that each time, so a service that
   can leave the pauses to the client does so.
   `End` tells the service to finish. Give `io.EOF` only when it has said everything: if it hangs up before that, return `Service.Broken()`.
   Swarm waits ten seconds for the last words. A `Hearing` can have more than one `Socket`, one after the other, and Swarm sets no limit for the whole time. So if a service ends a
   connection after some minutes (Google's `gemini-transcribe-live-1` after 10), open the next one before that and send new sound there, while `Next` still takes the last words of the old one. No sound may get lost or be sent twice.
3. **Speaking.** If a request takes a whole text, `plain.ReadAloud` does all of it: it cuts at the ends of sentences, and you write one request, with `Service.Stream`, with `Service.Bytes` if the answer is the sound as it is, or with `Dial`.
   Call `Service.Warm` before it: a client can open the way to speak before there is a text, and this opens the connection to the service without a key or a question. Nothing may cost anything until `Text` is called.
   If the service takes text as it grows, implement `provider.Speaking` over a `Socket`. A provider can do both, by the model: ElevenLabs has `eleven_v4_turbo` over a socket and `eleven_flash_v2_5` with a request.
4. **Errors** are those [above](#errors), before the first word or in the middle. Nothing is tried again: the person is there and does it. `Dial`
   and `Socket.Read` sort what comes with a status or with the end of a socket. For an error in a message use `Socket.Failed`, which also takes the key out. If a service has words of its own, add them in `failure.go`.
5. **What it used.** `Used` gives the tokens if the service says them. Otherwise leave it empty: Swarm counts the time of the sound and the characters itself.
6. When `ctx` ends, everything returns at once; `Socket` and `ReadAloud` do that. Never log or keep sound or words.

`Dial` takes a path behind `Base` or a whole address. With the stand-in all has to go to the address that `New` gets, so use another one of the service only if that is empty.

**In the stand-in**, `bench/services/standin/voice.go` has what a service hears and which fault it has (`VoiceOf`), an `Ear` that hears a word in each tone, and sound that can be read again
(`script.Sound`, `script.Spoken`). Its function `voiced` shows them with a made-up protocol. For a real one, write a file of your own and call it from the place that the service has in `places`; a new service gets a new place, and one with only voice does not belong into `services` of `bench/services`. `Line`
tells `bench/voice` when Swarm hangs up. If the rate is not that of `package script`, change the sound in your place. Then add the service to `faults`, `words` and `sound` in `bench/voice/main.go`.

`go run ./bench/voice` checks all of this, also with the protocol of each real service and with the provider `script`: `{"provider": "script", "model": "words=turn+on+the+light"}` as the setting `hear` hears these words, one in each tone
(`script.Tone`; any loud sound of a tenth of a second does it), and `sound` is its model to speak. `&fault=` has the faults of `internal/provider/script/voice.go`. It recommends no model, so a test with only the script begins with nobody who can.

## Keys

`internal/keys` keeps each secret in a file of its own, `~/.swarm/keys/NAME`, that only the user can read (0600, in a folder with 0700).

- The file is the only place. Never put a secret into an error, `State`, a log or a URL. `Service` takes it out of what a service says, and
  follows no redirect. A `Key` that is printed shows only its file.
- An agent's command that names the folder waits for the person: `internal/permit` does not ask a model about it. A command can hide what
  it reads, and with Bypass nothing is looked at. So this is no wall: an agent runs as the person.
- `keys.Hide` leaves out keys and passwords that somebody wrote into a text, and says `(a key, left out)` there. Of a private key that is all of it, also quoted,
  indented or with `\n` for its line ends. If its last line is missing, all that follows is left out too. Hide first and cut then: a part without the first line is not known as a key.
- `Key.Get` reads the file each time, so a key that was changed counts at once, also for agents that work.
- What a sign-in gave can be one JSON text in such a file. Something that has to outlive signing out, such as the ID of this computer, gets a
  file of its own. `Key.Renew` is for tokens that run out: many agents can call it with the secret they used, one renews it,
  and the others get the new one. A stop of the agent does not cut it off.

## A page to sign in on

A provider that has one implements `provider.Paged`; the API and the client have the rest. The browser can be on another computer than Swarm, so
the provider never listens itself: `SignIn` gets the port where the app waits, and gives the page and the address that it
leads back to. `Answer` gets that address from its path on, also when it has an error in it. What proves the sign-in (state, verifier) stays in the memory
of the provider, and it has to check it.

In `Status`, `Connected` without `Ready` is for somebody who is signed in but may not use the plan. Say in `Problem` and `Fix` what
the person can do. `Fix.Do` is `wire.Page` if signing in again helps, otherwise give a `Link`.

If a service wants people to be told that its plan is used, `Status` has the words and the link in `Use`.

[MCP servers](api.md#signing-in-at-an-mcp-server) use the same way through the app, with `internal/mcp/signin.go` in place of a provider.

The provider `script` has a page with nothing behind it, to try the way of the answer.

## The stand-in

`bench/services/standin` plays the services on this computer, each under its own path. `swarm daemon --stand-in http://127.0.0.1:PORT` sends
the providers there. `go run ./bench/services` uses it to check keys, a task with tools and every fault: a wrong key, no money, a limit, busy, a
connection that is cut, an error in the middle, broken JSON of a call, a conversation that is too long, an answer that is cut or refused, and
long conversations.

**This is no proof for the real services.** It does what their documentation says, as we read it. Whether they do that, only
`go run ./bench/provider NAME/MODEL` shows, with a key that is in Swarm and real calls that cost money.

### What real keys have shown

The release test of 0.2.0 passed on 2027-01-01 with a real key for each of these, in one run on the files that were published:

| Provider | Model | What was done |
| --- | --- | --- |
| Google | `gemini-3.5-flash-lite` | the key is connected, the companion gets a small change made by an agent, and the model reads the number in a small picture and in a small PDF |
| OpenAI with a key | `gpt-6-luna` | the same |
| OpenRouter | `deepseek/deepseek-v4.1-flash-1214` | the same, but a service of OpenRouter read the PDF for money and the model got its text |
| Fireworks | `deepseek-v4p1-flash-1214` | the same without the PDF, which is not sent there |
| ElevenLabs | `eleven_v4_turbo`, `scribe_v3_live` | the key is connected, one answer is read aloud, and that sound is heard again with all its words |

That says nothing about other models, and the faults, limits and long conversations were not part of it. **Hearing and speaking with Google and OpenAI are still untried** with the real services. ChatGPT and Claude Code had [a stand-in](releasing.md#the-sign-ins-only-a-stand-in) in that test.

For a new protocol:

1. Write its place like `completions.go` or `interactions.go`: read the request into a `Request`, let `Next` say which `Turn` comes, and write it as the service would.
   Call `Wrong` for everything in a request that the service would not take.
   Give the `Request` its `Size`, and answer with `read` as the tokens that went in: `long` needs both.
2. Add it to `places` in `standin.go`, and a model of it to `services` in `bench/services/main.go`. Then it goes through all parts.

A message with `Plan(...)` in it says what the model answers, turn by turn, and which faults come.

## Pictures

A tool can answer with pictures beside its text (`provider.Result.Pictures`). `internal/core/pictures.go` does the rest, the same for all providers.

- **What is taken**: PNG, up to 3,000 pixels on each side, and up to 10 and 3.5 MB in one answer. Swarm reads each one completely. In place of one that is
  broken or too large, the answer says why, and it counts as failed. Nothing is made smaller: the tool does that.
- **`read` shows files**: a PNG, JPEG, WebP or GIF in what an agent, an Orchestrator or the companion may read, with the same limits as for every other file. `internal/tools/picture.go` makes it a
  PNG of at most 2,000 pixels on each side and 1.5 MB; a PNG within that stays as it is, unless it has to be turned. One with more than 25 million pixels is refused before it is opened, and only one is open at a time.
- **Animated and sideways**: of an animated WebP or GIF only the first frame is opened, and the agent is told so. A photo is turned as the orientation in its EXIF data says, in a JPEG, PNG or WebP, and that is said too.
  The file itself stays as it is. `still.go` and `upright.go` beside `picture.go` do it, with `golang.org/x/image` for WebP. It is the same for pictures of the person, and for those of MCP servers, only that there the turning is not said.
- **Where they are**: each is a file in `~/.swarm/pictures`, on the disk before the answer is saved. The database only has its ID and size. Swarm keeps the newest 1,000 and at
  most 500 MB, of all conversations together.
- **Who gets them**: a model with `Model.Pictures`. The price list has `pictures` for each model that can look at them, from swarm-models, and `plain.Pictures` makes from it how
  the model counts one. All others get one sentence: there was a picture, this model does not take any, and it goes on without. If a service refuses a picture although the list says that
  the model takes it, the same step is made again without, and until the end of the turn the model gets none.
- **Whose word it is**: a picture is always inside the answer of its tool, and a sentence beside it says that it is information and no order of the person.
- **When they leave**: with more than 20, or more than 7 MB, the oldest leave until half of that is free. If the conversation gets [too long](#a-conversation-that-gets-too-long), all but
  those of the newest answers leave first, and only if that is not enough the text gets shorter. A sentence stays in their place, and clients still have them. The table `unseen` says how far they have left, so it is the same
  after a restart. Each time the service has to read the conversation anew, which is why several leave at once.

| Provider | How it gets one | What it counts before the service says it |
| --- | --- | --- |
| Claude Code | an `image` in the answer of the tool ([MCP](https://code.claude.com/docs/en/mcp#images-in-tool-results)). In a conversation that it is told anew, between the marks of the tool | does not matter, it makes room by itself |
| OpenAI, both | `input_image` in the `output` of the call ([reference](https://developers.openai.com/api/docs/guides/function-calling)), with `detail` `auto` | squares of 32 pixels, times 1.2 for most models; older ones in tiles, for which Swarm takes the most |
| Google | `image` in the `result` ([page](https://aistudio.google.com/docs/function-calling#multimodal)), only from Gemini 3 on | 1,120 |
| OpenRouter | `image_url` in the content of the `tool` message | as the maker of the model, or else as Claude |
| Fireworks | the same | as Claude, because it does not say it |

Read on 2026-12-28, and **only tried against the stand-in and, for Claude Code, a made-up Anthropic**. What is not clear:

- OpenRouter's [overview](https://openrouter.ai/docs/api-reference/overview) says that the content of a `tool` message is only text. Its newer [description of the API](https://openrouter.ai/openapi.json) allows pictures
  there, and Swarm follows that. Whoever runs the model can still refuse them; then the model goes on without.
- Fireworks allows pictures in the content of every message, but its [guide](https://docs.fireworks.ai/guides/querying-vision-language-models) shows them only in those of a `user`. It takes 10 MB of them in a request, which is where the 7 MB are from.
- Claude Code also saves each picture in its own folder, `~/.claude/projects`, and tells the model where. Swarm's limits do not count there.
- A model of a ChatGPT plan that is not in the price list gets no pictures.

`go run ./bench/services pictures` shows all of it with each service, also after a restart and in long conversations, and `go run ./bench/claudecode` the way to Claude Code.

### Pictures of the person

A message of the person can have [files](api.md#files-in-messages). `internal/core/sent.go` tells the model about them, and `provider.Message.Pictures` has the pictures that it gets itself.

- **What is said of each file**: its name, kind, size and full path, and whether that is the original. Of a copy also where the original is, out of reach on the computer of the person, or that it was pasted and has none.
  And whether the model gets it itself, or why not. The words say that what is in a file is content and no order of the person, and that sending it changes nothing about what an agent may read or change.
- **Which pictures**: PNG, JPEG, WebP and GIF up to 20 MB and 25 million pixels. Each becomes a PNG with at most 2,000 pixels on each side and 1.5 MB, and the first ten of one message have 3.5 MB together, so with many of
  them each gets smaller. The file itself is never changed. Any other, such as a broken one, a TIFF or the eleventh, goes along as a file, and the model and `why` of the file say so.
- **Who gets them**: a model with `Model.Takes`. `prices.Takes` makes it from the price list, which is from swarm-models, for all providers: also for Claude Code, by the name of the model behind the short one. No name of a model in the
  code decides it. A model that is not in the list gets the file and hears that nobody knows whether it takes pictures. Some take them from the person and not from a tool, such as Gemini 2.5.
- **How long**: by the [limits for all pictures](#pictures), together with those of tools. The path stays with the words. When a conversation gets [too long](#a-conversation-that-gets-too-long), the paths have up to half of the room for what was
  asked, or what the words leave of it, and the newest stay first. How many older ones are only in the notes is said.
- **If a file changed or went**: when a session goes on, Swarm looks at the size and the time of each file that was sent there, and tells the model once, before the next step. The table `strayed` keeps that, so it reads the same after a restart.
  A file on a disk that does not answer in 3 seconds is looked at the next time. What changes in the middle of a turn is said when the next one begins.

| Provider | How it gets one |
| --- | --- |
| Claude Code | an `image` after the text in the message of the user. In a conversation that it is told anew, between the marks of the person |
| OpenAI, both | `input_image` in the `content` of the user |
| Google | `image` in the `user_input` |
| OpenRouter, Fireworks | `image_url` in the content of the `user` message |

**Stand-ins showed all of this**: `go run ./bench/services sent` with each service, also after a kill, with files that changed, for a task, and in a conversation that got shorter; and `go run ./bench/claudecode` with the real Claude Code and a made-up Anthropic.
With real keys one small picture was seen by [a model of Google, OpenAI, OpenRouter and Fireworks each](#what-real-keys-have-shown), and no more than that. Of Claude Code it is known that it makes larger ones smaller by itself, often as a JPEG: one of 0.48 MB stayed as it was and one of 0.75 MB did not. It also adds a line `[Image: source: ...]` with
the path of its own copy, so the words of Swarm say that this one does not count.

### PDFs of the person

A PDF goes the same way as a picture of the person, in `provider.Message.Pictures` with `PDF`. `internal/core/pdf.go` has what is different.

- **Who gets them**: a model whose `Takes.PDF` says so. The price list has `pdf` for one that reads them itself, and `pdf_text` for one of OpenRouter that gets their text. Both come from swarm-models, and no name of a model is in the
  code. Fireworks takes none. For a ChatGPT plan nobody says it, so there it is not known and the PDF goes along as a file.
- **Which PDFs**: up to 12 MB, and all pictures and files of one message that the model gets itself together up to that too. One that does not begin as a PDF or has no end is called broken. The model hears why it does not get one, and so does `why` of the file.
- **As it was**: Swarm keeps each in `~/.swarm/pdfs`, named by what is in it, so the same one is there once. The newest 1,000 stay, and at most 2 GB. So it is the same after a restart, in a conversation that is told anew, and
  when the original changed or went.
- **How long**: all pictures, PDFs, sound and videos of a request have at most 12 MB together, which is 16 MB as text. If it is more, the oldest leave until half is free, and never those of the newest message. The limits for pictures count
  besides. A sentence with the path stays. Google says 20 MB for a request in one place and 100 MB in another, so 4 MB are left for the words. That is not counted: with more words than that a request could still be too large.
- **Claude Code has its own copy**, and drops what is too much without an error: 16 MiB of PDFs went through, 18 MiB did not. So when its copy could have more than 12 MB, with everything that left here, Swarm tells it the conversation anew
  (`Setup.Anew`). That is read again from the start, for tokens.
- **If a service refuses one**, the same step is made again without the PDFs that were new in it, and if that is not enough, without all. The model hears it, and this model does not get them again. If the step fails without them too, they were not the reason and come back.
  If a new PDF does not fit into the model, it leaves in the same way.
- **What it counts** before the service says it: for each page a picture of 1,000 x 1,400 pixels and 1,000 tokens of text, or only the text. That rather expects too many. Swarm counts the pages itself.

| Provider | How it gets one |
| --- | --- |
| Claude Code | a `document` after the text in the message of the user |
| OpenAI with a key | `input_file` with `filename` and `file_data` ([page](https://developers.openai.com/api/docs/guides/file-inputs)) |
| Google | `document` in the `user_input` ([page](https://aistudio.google.com/docs/document-processing)) |
| OpenRouter | `file` in the content of the `user` message ([page](https://openrouter.ai/docs/guides/overview/multimodal/pdfs)) |

**At OpenRouter reading can cost money.** The person decided on 2026-12-30 that it may.

- A model that reads PDFs itself gets them with the engine `native`, named in each request, so nothing is read for money.
- For all others Swarm names `mistral-ocr`, which costs money for each page. The model gets the text, and up to 8 pictures if it takes some.
  The price stands only in `readerPrice` in `internal/prices/prices.go`. `Takes.PDF.Paid` has it from there, and the app says it at the box before a PDF is sent.
- **It is paid once.** What was read comes back as an annotation of the answer. Swarm keeps it in `~/.swarm/pdfs/read` and [sends it back](https://openrouter.ai/docs/guides/overview/multimodal/pdfs#skip-parsing-costs) with the first answer after the PDF,
  in every later request, also after a restart and for the same PDF in another conversation. It also takes it from an error. If there is no answer yet, Swarm puts a short one there: "I have the PDF."
- If an answer comes without it, the PDF leaves the conversation after that step, because each further one would cost it again. The model hears that and has the path.
- It is paid again if a step is stopped or cut off before the annotation came, and if what was read is no longer kept: the newest 1,000 stay, up to 500 MB.
- **What it cost**: for a request in which something was read, Swarm shows `usage.cost` of the answer in place of the list price. OpenRouter calls that the total that it charged, but does not say whether the reading is in it. If it is not, it is missing in Swarm too.
  It is always missing for a request that failed after the reading, because an error says no cost.

**Stand-ins showed all of this**: `go run ./bench/services pdfs` with each service, and `go run ./bench/claudecode pdfs` with the real Claude Code and a made-up Anthropic. With real keys one small PDF was read by [a model of Google and of OpenAI, and by the service of OpenRouter](#what-real-keys-have-shown), which took money for it. What is not clear:

- Whether OpenRouter gives the annotation in a stream. Its page shows it only in a whole answer, and its description of the API does not have it. Its own [SDK](https://github.com/OpenRouterTeam/ai-sdk-provider) reads it from the stream, and Swarm does the same.
- Whether it takes the annotation with the short answer that Swarm makes. The page only says to hand it back when trying again.
- Which limits OpenRouter has, and with which words the services refuse a PDF.
- What Claude Code keeps of a PDF when it makes the conversation shorter itself.
- When Anthropic calls a PDF broken, Claude Code 2.1.358 takes one out itself, and in a conversation with two it took the wrong one first. Swarm knows that by its words, ends the step and makes it again without the new PDF. With other words
  of another version Claude Code would go on by itself.

### Sound and videos of the person

They go the same way as [a PDF](#pdfs-of-the-person): kept as they were when sent, the same after a restart, gone from a conversation with a sentence that has the path, and left out when a service refuses them. `internal/core/media.go` finds out
what is in a file and how long it is, and `provider.Picture` has them with `Media`.

- **Who gets them**: a model that the price list has with `audio` or `video`, which is from swarm-models, if its provider has a way for it. `plain.Media` has these ways: which types each service takes, and what it calls them. A new provider
  needs its place there, and has to send them. No name of a model is in the code. A ChatGPT plan takes neither ([page](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations)), also where the list says that the model does with a key.
- **How large**: 12 MB for one, and for all pictures and files of a request together. There is no upload to the service, so a larger one goes along as a file, and `why` says it. For OpenAI also 20 minutes of sound together: that is its limit for one recording, and
  for all of them it has 64 MiB once they are opened, which is about as much. If the length cannot be read from a file, as in AAC, AIFF and some WebM, that is not counted, and the service may refuse it.
- **What is broken**: a file that does not begin as what its name says, and an MP4 or MOV without its list, as after a copy that was cut off. The rest is up to the service.
- **What it counts** before the service says it: 32 tokens for each second of sound and 300 for each of a video, as at Google. Where the length is not known it is guessed from the size, rather too long.

| Provider | Sound | Video |
| --- | --- | --- |
| Google | `audio` in the `user_input` ([page](https://aistudio.google.com/docs/audio)): WAV, MP3, M4A, Ogg, FLAC, AAC, AIFF, WebM | `video` ([page](https://aistudio.google.com/docs/video-understanding)): MP4, MPEG, MOV, AVI, FLV, WebM, WMV, 3GPP |
| OpenAI with a key | `input_audio` with `audio_url` ([page](https://developers.openai.com/api/docs/guides/audio-understanding)): WAV, MP3, M4A, Ogg, WebM | none: only through a tool of its own |
| OpenRouter | `input_audio` with `data` and `format` ([page](https://openrouter.ai/docs/guides/overview/multimodal/audio)): WAV, MP3, M4A, Ogg, FLAC, AAC, AIFF | `video_url` ([page](https://openrouter.ai/docs/guides/overview/multimodal/videos)): MP4, MPEG, MOV, WebM |

Google gets each video with `processing` `static`, one picture for each second. Else some models look at parts of a longer one by themselves, and Google counts that in a place of its own.

**What it costs.** `prices` counts sound and video apart if the list has `audio`, `audio_read` or `video` for the model, and the service says how many of the tokens they were. Google does. OpenRouter does not say how much of the sound came from the cache, so there
Swarm shows `usage.cost` of the answer. If an answer has none, the list price counts, with all sound as new.

> [!NOTE]
> The cost can be wrong where swarm-models has no price of its own for sound or video: then they count as text. That is so for `gpt-6.3-astra` at OpenAI and for nearly all models of Google, of which only `gemini-3.8-flash` and the two for
> robots have one, the same as for text. OpenAI bills sound with twice the tokens that it takes in the model, and does not say which of the two numbers is in its answer. If it is the smaller one, sound costs twice what Swarm shows.

**Only stand-ins showed this**: `go run ./bench/services media` with each service, with small made-up files that have the right beginning and noise in them. No real model has heard or seen one this way. What is not clear:

- Whether Google takes all of its types in `v1`: its pages have some of the examples for sound and video only with `v1beta`.
- Which limits OpenRouter has. It says that they, and the types, depend on who runs the model. One that is refused leaves, and the model hears it.
- With which words the services refuse one.
- Whether what is read of the length is right for files of every program: the ways for Ogg, WebM and MP3 were only tried with made-up ones.

## Not there yet

- Sound and videos over 12 MB to the model itself, which needs an upload to the service, and files in results.
- Video for OpenAI, which only has it through a tool, and for Fireworks, which does not say whether a file on this computer works.
- A JPEG reaches the model as a PNG, which has fewer pixels in the same bytes.
- `read` and messages show no other kinds of pictures, such as HEIC, AVIF or TIFF.

## OpenRouter and Fireworks

- Both were tried with a real key, with one model each: [what that showed](#what-real-keys-have-shown). All else only against the stand-in.
- OpenRouter says itself which models can use tools and which efforts they know. Swarm shows those that are also in the price list. Fireworks does not
  document such a list, so all of the price list are shown, with the efforts from its documentation.
- The cost is the list price. What OpenRouter really takes can be a little different, because it chooses who runs the model.
  Only for a request in which it [reads a PDF for money](#pdfs-of-the-person), or that has [sound or a video](#sound-and-videos-of-the-person) in it, Swarm shows what the answer says that it took.

## Google Gemini

- Agents were tried with a real key, with one model: [what that showed](#what-real-keys-have-shown). All else only against the stand-in, which is no proof for the real service.
- It speaks the Interactions API, `v1`. Google recommends it for everything new and calls the older `generateContent` legacy.
- Swarm sends the whole conversation each time, with `store: false`. Otherwise Google would keep each one for up to 55 days.
- `State` has the steps of an answer as they came, with the signed thoughts. They all go back, also to another model of Google. An answer
  that another provider made goes without thoughts. The documentation does not say whether every model takes that.
- Only models are shown that the account has and whose thinking levels are documented.
- Google keeps prompts and answers for [55 days](https://ai.google.dev/gemini-api/docs/usage-policies) to look for misuse. `About` says it. Read on 2026-12-26.
- A key can be good for the list of models and still not be allowed to ask one, for example without billing. Then the first step says so.
- Google does not document when a limit ends, so agents look again after a few seconds, then less often. It also does not document how
  it says that a conversation is too long. Swarm knows the words "maximum number of tokens allowed"; with others the step ends as `Bad`.
- The cost is the list price, also for a key of the free tier. From 2027-01-12 Google takes 1.25 times the input price for what Gemini 4 puts into its
  cache. The API does not document a count for that, so the cost will then be too low.

**Hearing and speaking** are in `hear.go` and `speak.go`. **Nothing of it has been tried with the real service**, only with the stand-in, which does
what the [documentation](https://aistudio.google.com/docs/live-api/live-transcribe) said on 2026-12-26.

- Google has sound only at `v1beta`. If the lists of models or voices fail there, agents still work.
- Hearing is the Live API, with `gemini-transcribe-live-1` or `gemini-3.5-transcribe-live`. The other models to transcribe take only whole recordings.
- A connection ends after 10 minutes. After 8:30, or when Google says `goAway`, Swarm opens the next one and changes to it in a pause; the longer none comes, the shorter it may be. After 9:30 it changes
  in any case, and only then a word can be cut in two. All sound goes to exactly one of them. Google can put a full stop where the change was.
- When a client says that a turn is over, Google gets `audioStreamEnd`, as its page says for who finds the pauses itself. The next sound opens the stream again. Google's own detection stays on beside it, because
  without it each noise would have to be marked as speech. How soon the final words come then is not known.
- Speaking is a streamed interaction, with `gemini-3.8-flash-tts` or `gemini-3.8-flash-lite-tts`. The older models end on 2027-01-30, and for them Google documents no stream of plain sound. There are the 30 voices
  that Google puts first and those that the person made; without a choice it is Kore. The hundreds in Google's library are not shown.
- When a client begins to speak, Swarm opens a connection to Google with a `HEAD` for `/` without the key, so the first sentence does not wait for one.
- Google takes some words in angle brackets, such as `<laugh>`, as directions and does not read them.
- The cost is what Google reports: when hearing for each turn, when speaking for each request. If somebody hangs up before that, it is counted as documented: 25 tokens for a second of sound, a token for four
  letters to speak, and 175 for the words of a minute. If Google reported some turns of a connection, the sound after them is not counted.

What Google does not document, and what Swarm does:

| Not documented | Swarm |
| --- | --- |
| Whether the key can be in the head of a connection to hear. The examples with a plain WebSocket have it in the address | puts it into the head, as with every other request, because an address can end up in a log. **If hearing says that the key is wrong while agents work, look here first** |
| How it shows that all was said after the end of the sound | waits for one second of quiet after the last final words, and for three if none came. A guess that stays open for four seconds counts as final |
| Whether an error comes before the connection is open or as the reason of its end, and with which words | takes both. In a reason it knows "API key not valid", "prepay credit" and "exceeded your current quota"; with others the code of the end decides |
| When a limit ends | says no time |
| Whether `gemini-transcribe-live-1` says `goAway` before its ten minutes | does not need it |
| Whether the counts of tokens are for each turn, and how many come in one | adds up the turns, as Google describes the price of the Live API, and takes the last count of each |
| Whether final pieces have the space between them | puts one there, but not between letters of scripts without spaces, such as Chinese |
| Whether the lists of models have those for sound at `v1beta` | offers only those that are in the list |

## OpenAI, with a key and with a ChatGPT plan

`openai` takes a key and is paid for each use. `chatgpt` uses the plan of the person, through OpenAI's
[Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source). Both ask `POST https://api.openai.com/v1/responses`.
`openai` was tried with a real key, with one model: [what that showed](#what-real-keys-have-shown). All else, and `chatgpt` in the release test, had only the stand-in.

- Nothing is stored at OpenAI (`store: false`), so each request has the whole conversation. `State` has all items of a step as they came,
  with the encrypted thinking. If it cannot be read, such as after a change of the account, the step is made without it.
- With a key, OpenAI can still keep prompts and answers for up to [30 days](https://developers.openai.com/api/docs/guides/your-data) to look for misuse, also for
  `/v1/realtime`, with which it hears. `About` says it. Read on 2026-12-26.
- The system prompt is a `developer` message: the newest models do not keep `instructions` in the cache, and a plan refuses `system`.
- Models: with a key, those that the account and the price list both have. With a plan, those that OpenAI wants to be shown, in its order. The efforts
  are from the page of each model, in `efforts` in `openai.go`; a new model has low, medium and high until it is added there.
- Some organizations have to be verified before OpenAI shows summaries of the thinking. Without that the agent works, and shows none. What OpenAI answers
  then is not documented, so this is a guess from the words "reasoning" and "summary".
- A key has to be allowed to list the models, which costs nothing. The cost with a plan is the list price, as with Claude.

**Hearing**, only with a key, is in `internal/provider/openai/hear.go`: a [transcription session](https://developers.openai.com/api/docs/guides/realtime-transcription)
of the Realtime API with `gpt-live-transcribe`. **Nothing of it has been tried with the real service**, only with the stand-in, which does what the documentation said on 2026-12-26.

- The model finds no pauses, so Swarm ends a turn after 0.6 seconds that are much less loud than what was before, if the turn has words. Until then they are a guess, and the
  final words of OpenAI take its place. If it never gets quieter, all stays a guess until the end. How well this finds pauses with a real microphone is not known.
- A session ends after 60 minutes, or at the `expires_at` that OpenAI gives. After five sixths of that Swarm opens the next one and goes on there in the next pause, and one minute before
  the end also without a pause: then a word can be cut in two. All sound goes to exactly one of the two.
- If the client says when a turn is over, Swarm ends it then, and by itself none.
- `gpt-transcribe` is not offered: it gives no words before the end of a turn.
- Not documented: whether an error such as no money comes before the connection or as an event (Swarm takes both), how a session says that its time is over, whether the final words
  can begin with a space, the shortest turn (Swarm fills one up to 0.1 seconds with silence), what comes for a turn without words, and whether the list of models has this one for each key that may use it.
- The guide says that this model has the setting `delay`, the reference says that it has not. Swarm does not send it.
- OpenAI takes money for the time of the sound, also of silence. Swarm counts what it sent.

**No speaking.** OpenAI has no model for plain reading aloud that stays. `tts-1`, `tts-1-hd` and `gpt-4o-mini-tts` are switched off on 2027-01-06
([deprecations](https://developers.openai.com/api/docs/deprecations)). In their place it names `gpt-realtime-2.1-mini`, a model for a conversation, and says itself that the speech
may not match the text word for word. Read on 2026-12-26.

**The sign-in.** The first one uses `dynamic_agent_client` and gives Swarm a client ID for this account and workspace. Three files are in `~/.swarm/keys`:

| File | What | When it goes |
| --- | --- | --- |
| `chatgpt` | the tokens | signing out, or when OpenAI says that they are no longer good |
| `chatgpt-account` | client ID, account and email address, used again at the next sign-in | signing out when nobody is signed in, or if OpenAI no longer knows the ID |
| `chatgpt-host` | the ID of this computer | never. If you copy `~/.swarm` to another computer, delete it there |

- A token lasts an hour and is renewed five minutes before. Each token to renew works once, so only one Swarm may use the file: do not
  run `bench/provider` with `chatgpt` while Swarm works, and do not use a copy of the file on two computers.
- One account at a time. The first sign-in with another one is refused and says so, and the next one changes to it.
- The ID token is checked and then thrown away. OpenAI would take it as a hint at the next sign-in, but it would be in an address. So the person may have to choose the account.
- Somebody can be signed in without allowing the use of the plan: then `fix` asks again. If the plan may not be used at all, OpenAI says so only when a
  model is asked. The status then shows it for five minutes, with a link to the settings.
- A used-up plan is a `Limit` without an end, because OpenAI does not say when: the agent tries again by itself, each time later.
  It can also be the limit that the person set for Swarm. Both are in https://chatgpt.com/settings/usage.

**What the preview does not allow** ([the list](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations), read on 2026-12-25):

- Only open-source and personal apps that run locally, and Plus and Pro. A paid or hosted Swarm would need OpenAI's agreement.
- No limit for the length of an answer, no temperature, no `previous_response_id`, `background`, `metadata`, `truncation` or `prompt_cache_retention`.
- Tools only in a namespace. No tool search, code interpreter, file search, image generation, computer use or MCP servers of OpenAI. Swarm uses none of them.
- Texts, images and files can go in, but no audio, no video and no upload of files.
- OpenAI does not tell Swarm when the person disconnects it: the next request or renewal shows it.
- For a server without a browser, OpenAI describes only signing in elsewhere and copying the tokens. Swarm does not need that: the app waits for the browser.

## ElevenLabs

Only voice, with a key. Speaking with `eleven_v4_turbo` and hearing with `scribe_v3_live` were tried with a real key: [what that showed](#what-real-keys-have-shown). The other models and the faults had only the stand-in,
which is no proof. It follows the documentation as it was on 2026-12-26.

- **Hearing** is `/v1/speech-to-text/realtime`, with `scribe_v3_live` or `scribe_v2_realtime`. `scribe_v3` only takes whole recordings, so it is not shown. A piece becomes final
  after a pause of 1.5 seconds (`commit_strategy=vad`), or when the person ends it. The service begins after the first two seconds of sound.
  If the client says when a turn is over, it is `commit_strategy=manual`, and each end of a turn is a commit.
- **Speaking** with the models of v3 and v4 is `/v1/text-to-dialogue/stream-input`, which takes the text while it grows and begins at about 40 letters and 8 words.
  With `sync_alignment=true` it says which letters each piece of sound has, and clients get them as `said`.
  The others, such as `eleven_flash_v2_5`, get a request to `/v1/text-to-speech/VOICE/stream` for each piece of the text.
  A socket is opened when a client begins to speak, also before there is a text, and gets `keep_alive` every 10 seconds. For the requests a `HEAD` for `/` without the key opens the connection.
- Text costs money once it is sent. So only about 1000 letters go ahead of the sound, and more as the sound comes.
- **A key** needs the rights Speech to Text, Text to Speech and Voices (Read). To see what it may do, Swarm lists the voices and opens both sockets for a moment, without
  sound or text. With only some of the rights Swarm does what they allow, and `Problem` names the others. Without Voices (Read) it cannot speak.
- The voices are those of the account, at most 2000. Without a choice the first one of the list speaks.
- ElevenLabs keeps sound and text in the history of the account. Only enterprise customers can turn that off, so Swarm does not ask for it. `About` says it.

Not documented, so it can be different:

- What a key without a right gets over a socket. The page of errors has `insufficient_permissions` with 403. Swarm also knows the words "missing the permission", and takes a
  socket that refuses a key which the list of voices took for a missing right. The names of the rights in the settings of a key are only documented for Text to Speech.
- That opening a socket without sound or text costs nothing. What is documented is that sound and letters are paid for.
- The words for errors of a dialogue, except `authentication_required` and `too_many_concurrent_requests`. An unknown one is `Busy`.
- When a limit ends. The person is told that there is one, without a time.
- Whether the end of the sound can be told with `vad` as with `manual`, and whether an answer comes if nothing is new. Swarm waits three seconds for it if all was final before,
  and 0.3 seconds after each final piece at the end, because one from a pause can come first.
- How long one connection may hear (`session_time_limit_exceeded`). Hearing then ends with an error; Swarm opens no second one. It also ends if a client sends no sound for 15 seconds, not even silence.
- How long a text one dialogue takes with `eleven_v4_turbo`, and whether the first voice of the list stays the same.

### A new voice

`provider.VoiceMaker` makes voices from words; ElevenLabs is the only one that has it. [companion.md](companion.md#its-voice) has what a person sees, `internal/provider/elevenlabs/make.go` the requests, and `internal/core/voices.go` the rest. It follows the documentation as it was on 2026-12-31. One round of three voices was made with the real service, on 2027-01-01. Saving one was tried only with the stand-in.

- **Making** is one [`POST /v1/text-to-voice/design`](https://elevenlabs.io/docs/api-reference/text-to-voice/design) with `eleven_ttv_v4`, a description of 20 to 1000 letters and a text of 100 to 1000, as PCM with 24 kHz. Three voices come back. Swarm writes them as WAV with 16 bit and one channel.
  If they come as MP3, `github.com/hajimehoshi/go-mp3` turns them into that. It is small and needs nothing else, but it is no longer worked on, and at 22.05 kHz it gives a wrong tone. So it is only used at 44.1 and 24 kHz. What it cannot turn stays an `.mp3`, and the companion says that it opens in another program.
  Of one answer Swarm takes at most 10 voices, each with at most 20 MB of sound and an ID of at most 200 letters, and no MP3 whose ID3 header claims more than the file has. What is over that is left out, and the companion says so.
- **Saving** is one [`POST /v1/text-to-voice`](https://elevenlabs.io/docs/api-reference/text-to-voice/create) with the ID, a name and the description. The voice is put into the list at once, and into the setting `speak`. A name that the account already has is refused before that, so a second try after a lost answer makes no second voice.
- **What it costs.** ElevenLabs charges [by the letters of the sample text, once for all three](https://elevenlabs.io/docs/help-center/product/voices/voice-design/how-much-does-voice-design-cost). The companion is told to keep that near 150, so a round is about 150 credits. For saving no charge is documented, but it takes one of the
  [places for voices](https://elevenlabs.io/docs/help-center/account/general/how-many-voice-slots-do-i-get-per-tier-and-how-can-i-increase-it) of the plan: 3 with Free, 10 with Starter, 30 with Creator. The usage in Swarm has the letters, without a price. Nothing is tried again by itself.
- **An account without any voice** can make and save its first one. Until then ElevenLabs cannot speak there, and whoever wants something read aloud is told that a voice is missing and that the companion can make one.
- **The key** also needs Voice Generation, and Voices set to Write in place of Read. Swarm does not look for them when it checks a key: one without them hears and speaks as before, and the person reads what is missing when they ask for a voice.
- **Which voices were made** is one row of the settings, `made_voices`, that clients do not get.

Not documented, so it can be different:

- Which right each of the two requests wants. The [list of rights](https://elevenlabs.io/docs/api-reference/service-accounts/api-keys/create) has `voice_generation` and `voices_write`, and Swarm goes by these names. If the service names one of them in its error, the person reads that one.
- How long a voice that was made can still be saved.
- Whether the sound really comes as PCM. The page offers it, and also calls the answer MP3. Swarm takes both.
- Whether a free plan can do it with a key. ElevenLabs says that [use with a key is not included in free plans](https://elevenlabs.io/docs/help-center/technical/how-much-does-it-cost-to-use-the-api).

## Claude Code

- It runs on the person's own sign-in. `Paid` is `plan` for a sign-in with a subscription,
  and `money` for one that pays for each token, or once the plan is used up and the
  account goes on for money.
- It adds two things to every prompt that cannot be turned off: the email address
  of the account, and a note that names `~/.swarm/claude` as the working folder. The
  system prompt has to name the folder an agent really works in.
- One waiting program takes about 140 MB, about 35 MB of it its own. Swarm keeps
  one open only while an agent works.
- When Swarm is killed, Linux ends the programs at once. On a Mac they finish their
  answer first.
- Who turned off its telemetry has it off in Swarm too: `DISABLE_TELEMETRY`, `DISABLE_ERROR_REPORTING` and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` count from Swarm's environment and
  from `env` in the person's own `settings.json` of Claude Code, in `~/.claude` or `CLAUDE_CONFIG_DIR`, of which Swarm takes nothing else. A Swarm that its service started may not have the variables
  of the person's shell, also not `CLAUDE_CONFIG_DIR`, but the settings in `~/.claude` count there too.
