# Swarm

Runs many AI agents in parallel, in the background. Everything it does goes
through one API; the app, the command line and other programs are all clients.

**This is a new Swarm, written from scratch and still in development.** It shares no code with the
versions up to v0.1.59, which stay under Releases and in the history of this repository.

You talk to your companion. It knows your projects, begins threads for what you ask, in which agents
do the work, and tells you when something is done or needs you.

Agents use the AI that you connect: Claude through the Claude Code program you are signed in to, your
ChatGPT plan, or Google, OpenAI, OpenRouter or Fireworks with a key. Each agent
works in its own copy of your repository, and its finished work goes into the branch
you have open by itself. Their commands run on your computer, as you: a risky one waits
for your OK, unless you choose Bypass.

This check, called Auto, catches mistakes, not attacks. The code of a project, such as its tests,
runs as you and can read your files and keys, so use only projects you trust.

## New in 0.2.1

- **A bar for the window again** on Ubuntu's normal desktop, GNOME with Wayland. In 0.2.0 nothing drew one there. This version has the app draw its own, with buttons to minimize, maximize and close, and you move the window with it. Tried on GNOME 46 with Wayland without a real screen: the buttons, moving and resizing. Not tried on a real PC or with two screens.
- **Two models to choose:** one for the companion and all threads, and one for all agents. The update drops a model that you chose for a single thread: that thread then uses the same one as all others.
  - **If your companion had a model of its own,** it and all threads now share one. If the companion's was cheaper, all threads now use that one. If it was dearer, the companion now uses that of the threads.
  - **Checks of commands and learning use the model of the agents.** If you never chose one for agents, that can now be the one that you chose for threads, which can cost more. Choosing a model for all agents settles it.
- **The companion can change the agents' model** if you ask it to, for one job or for all agents. It [says what changed](docs/companion.md#the-model-of-agents). Its own model you choose yourself.
- **Threads can wait for something outside Swarm,** such as a web page that changes, for up to seven days. Swarm looks there without signing in, so not at pages that need your account. The app shows what a thread waits for, and **Stop waiting** ends it. [More](docs/orchestrator.md#waiting-for-something-outside).
- **Chrome asks less.** If you let a thread use your Chrome, ordinary forms now go without asking you. That is Auto. It still asks before paying, deleting for good, sending to others or publishing, and giving or taking access, and if a button makes no sense to it. An AI decides most of that, so it can miss something.
  **Bypass** turns off these questions too. It is off until you click it, behind the icon of Swarm in Chrome. [More](docs/chrome-plugin.md#auto-or-bypass).

**Good to know, as in 0.2.0:** some settings in a project's environment are refused, such as `PATH` and all that begin with `GIT_`. Others, such as `GOFLAGS`, take only usual values. That can also hit a setting that you need. [More](docs/agents.md#commands).

## Install

On a PC with Ubuntu 24.04 and an Intel or AMD processor (x86-64), open a terminal and run:

```sh
wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh | sh
```

Then open **Swarm** among your programs. The first start asks four things: which AI to use, who your companion is, which projects you have, and how careful agents shall be.

- **You also need** Git (`sudo apt install git`), and for Claude the program [Claude Code](https://claude.com/claude-code), signed in.
- **No sudo.** Swarm is installed only for you, in `~/.local`, and keeps everything in `~/.swarm`. The download is checked before it is used.
- **On a server without a screen** the same command installs only the command `swarm`. `swarm daemon` starts it.
- **To update**, click **Update** when the app says that a newer Swarm is there, or run the same command again. Your data stays.
- **To remove it**, run the command below. Your data in `~/.swarm` and the app's own settings in `~/.config/swarm-app.json` stay, and a new install finds both again. If you want nothing left, delete both.

```sh
wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh | sh -s -- --remove
```

If you have the old Swarm with a window (up to v0.1.59), the installer stops and says how to remove that first.
[Installing and releasing](docs/releasing.md) says what goes where.

## What leaves your computer

Swarm's makers get at most one empty message, and you can turn it off. GitHub counts downloads. That is the first part below.
All else goes straight to others, such as the AI service that you connected, and not to Swarm's makers. That is the second part.

### What Swarm counts

Two things: downloads, which GitHub counts, and that somebody got through the first start. Nothing is counted after that.

- **When:** once, when the last page of the first start is left with an AI connected. That page says so above its button, with a switch beside it. Swarm tries it one time. Without a network it is dropped, and nobody waits for it.
- **What is sent:** an empty `POST` to `https://swarmagent.dev/api/onboarded`. There is nothing in it about you, your computer, your AI or your projects, and no number or cookie that tells one from another. [All of it, byte for byte](docs/api.md#counting-the-first-start).
- **What the other side still sees:** as with every connection, the site and Cloudflare in front of it see your IP address and the time.
- **Who sends nothing:** who turns it off, skips the first start or was set up before, a Swarm that you built yourself, and dev mode.
- **To turn it off,** click the switch **Count that I finished this setup** on that page. It is on at first. Off, nothing is sent, not even that you turned it off. The app keeps that on your computer, also if you close it before the end.
- **To turn it off before you see that page,** start the app for the first time with `SWARM_NOT_COUNTED=1 ~/.local/lib/swarm-agents/swarm-app`. The page says nothing of it then and has no switch, and nothing is sent.

### What goes to services that you use

**To your AI service.** With Claude that is Anthropic, through Claude Code. The others are OpenAI, Google, OpenRouter, Fireworks and, only for voice, ElevenLabs. If you connected several, each gets only what you use it for.
How long they keep it is up to them. What is known of that stands in the app where you connect them.
OpenRouter passes what it gets on to other companies, which run the models, and chooses which. Swarm sets no limits for that. If a model there cannot read a PDF itself, OpenRouter has another service read it, for money.

- **The work:** with each step of a chat, an agent or an automation, the conversation so far. In it are your words, the files that you add, what agents read, what their commands print, names, folders and notes of your projects, and what Swarm remembers about you.
- **Checks:** with Auto, a model looks at commands that are not clearly harmless, and at calls of tools of MCP servers, before they run. It gets the command or call, the title of the task and the folders. Most steps in your Chrome are looked at like this too, unless you chose Bypass [in the plugin there](docs/chrome-plugin.md#auto-or-bypass), which is a setting of its own. For a step there the model gets what the step would do and the text to type, the title of the task, why the thread wanted your Chrome, the address and title of the page, some of the text around the button or field, the form around it with what is filled in, and what was done right before a box came up. Of passwords, cards and codes that the plugin recognizes it hears only whether they are filled in. [How Auto decides](docs/agents.md#commands).
- **Learning:** soon after you wrote something, a model reads your messages in all threads and to the companion, also on servers that you connected, and at first your old ones. Those in which Swarm recognises a key are not sent. From time to time a model also puts these notes in order. This is on until you turn it off in the settings, under "What the companion learned by itself". [What it learns](docs/companion.md#what-it-learns-by-itself).
- **Which service that is:** checks and learning use the model of the agents. You choose two models on each computer: one for the companion and all threads, and one for all agents.
- **Long conversations:** a model makes them shorter, those of the companion also [while you are away](docs/providers.md#ahead-of-time).
- **Is it ready?** When you connect a service, and again and again while Swarm runs, it asks there whether your key or sign-in works and which models and voices there are. If Claude Code is installed, it is started for that too, also before you chose it.
- **Voice:** the service that hears for you gets the sound while the microphone is on, and the one that speaks gets the text that is read aloud. You choose both in the settings, under **Voice**. Until then Swarm takes one that you connected.
- **A new voice:** if you ask the companion for one, ElevenLabs gets a description of it, which the companion writes from your words, and a short sample text that the voices say. If you pick one, it also gets the name that the voice is saved under in your account. It stays there until you delete it. From then on ElevenLabs gets all that Swarm reads aloud, also if another service did that before, until you choose another one under **Voice**. Swarm sends this only in a turn that you began, and no recording of anybody. [More on that](docs/providers.md#a-new-voice).
- **Signing in with ChatGPT** gives OpenAI a random number that stands for this computer. [More on that](docs/providers.md#openai-with-a-key-and-with-a-chatgpt-plan).

**Claude Code** is Anthropic's program, not a part of Swarm. It sends reports of its own: on usage to Anthropic and to logging services of other companies, and in some cases on errors to an error tracking service of another company, as [Anthropic says](https://code.claude.com/docs/en/data-usage#telemetry-services). It also puts the email address of your account into each prompt. If you set `DISABLE_TELEMETRY`,
`DISABLE_ERROR_REPORTING` or `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` in Swarm's environment or in your own settings of Claude Code, Swarm hands that on to it. It does so only for these three: `DO_NOT_TRACK` alone does not reach it. [Where Swarm looks for them](docs/providers.md#claude-code).

**To GitHub, for updates.** The installer comes from there and loads Swarm from there. A ready-built Swarm asks GitHub at its start and every six hours which release is the newest. If there is a newer one, it loads and tries it at once, before you click **Update**.
The click only goes over to it. There is no switch for that. Only while dev mode is on it does not look for releases, and a Swarm that you built yourself never does. [How updates work](docs/updates.md).

**To sites with libraries and fonts.** A web page that is shown in the app can load from ten of them, and from nowhere else on the internet: cdn.jsdelivr.net, cdnjs.cloudflare.com, unpkg.com, esm.sh, cdn.tailwindcss.com, code.jquery.com, cdn.plot.ly, d3js.org, fonts.googleapis.com and fonts.gstatic.com.
They get a request only if the page asks for something there, and see what it asks for. A link that you click opens in your browser.

**To wherever commands of agents lead.** They run as you and can use the internet, such as to load packages. With Auto, one that the check finds risky, such as one that sends your code somewhere, waits for your OK. With Bypass none waits.

Whoever is asked for something also sees your IP address and the time, as with every connection.

**Only if you connect it or turn it on:**

- **MCP servers:** one with an address is asked for its tools when Swarm starts, and gets what agents give to its tools. One that is a program runs on your computer, and what it sends is up to it. [More](docs/agents.md#tools-of-mcp-servers).
- **Other computers:** Swarm stays connected to them through your `ssh`. What you and the companion write there goes there, and what is there comes back, also to the AI service of the companion. [More](docs/companion.md).
- **Your Chrome:** what agents read there goes to your AI service, and what they type or send goes to the site. The names of sites are looked up as your computer always does it. [Privacy of the plugin](docs/chrome-privacy.md).
- **Delivering:** Swarm asks the remote that you named what it has, and pushes checked commits there. [More](docs/delivering.md).
- **Dev mode:** Swarm looks at GitHub every minute, and loads new commits and the libraries to build them. [More](docs/dev.md).

## In a terminal

    swarm daemon        # starts it, if the app has not; everything is kept in ~/.swarm
    swarm chat          # talk to the Orchestrator
    swarm do "fix the failing test"   # or one agent, in this folder
    swarm allow         # risky commands that wait for you, and below each the line that lets just that one run
    swarm run ID        # run a command that an agent cannot, such as with sudo; it hears how it ended
    swarm usage         # tokens and cost by day; --session ID shows one agent turn by turn
    swarm chrome        # let threads ask to use your own Chrome; see docs/chrome-plugin.md
    swarm status
    swarm deliver       # checked work goes to a branch of a remote, if you turn it on; see docs/delivering.md
    swarm update        # go over to a newer release, if it was installed ready-built; see docs/updates.md
    swarm dev on        # stay at the newest commit of the branch dev; see docs/dev.md
    swarm check         # looks for damage, with Swarm stopped

Options stand right after the command, such as `swarm autostart --dir FOLDER on`. After the word or the message they are refused.
Only `swarm deliver` takes them there too. A message that begins with an option, or has one as a word of its own, needs `--` before it: `swarm do -- "--dir is ignored"`.

## Build it yourself

This needs Go and Rust. The app is in [`app`](app/README.md):

    go build -o swarm ./cmd/swarm
    cd app && cargo build --release && go build -C .. -o app/target/release/swarm ./cmd/swarm
    ./target/release/swarm-app --try    # an empty Swarm to look at, gone when you close it

Agents that work on Swarm itself build it quickly with the environment in
[In a fresh copy](app/README.md#in-a-fresh-copy).

## Where things are

| Folder | What it does |
| --- | --- |
| `cmd/swarm` | the command: starts the daemon |
| `cmd/check` | says whether one commit is good |
| `cmd/chromestore` | packs the plugin for the Chrome Web Store |
| `internal/core` | storage, pictures, live text, running agents, telling clients |
| `internal/files` | the folder for files of agents and chats, on the disk: what changed there, and the content of every version |
| `internal/orchestrator` | the rules and tools of the chat that starts the others |
| `internal/work` | gives each agent its place, and shares out turns and disk space |
| `internal/repo` | an agent's own copy of a repository |
| `internal/run` | runs commands, with a limit on memory, and ends all that they started |
| `internal/terminal` | runs a command in the person's terminal, and keeps what it shows but not what is typed |
| `internal/permit` | which commands run at once, and which wait for the person |
| `internal/tools` | what an agent can do; one file for each tool |
| `internal/provider` | the one way to an AI; one folder for each provider |
| `internal/mcp` | the MCP servers that the person connected: keeps, starts and watches them, signs in at them, calls their tools, and saves files from them |
| `internal/prices` | what every model costs, and the command that takes it from swarm-models |
| `internal/computer` | how busy this computer is |
| `internal/holder` | the connections to other computers and the list of them: in the daemon, and alone for an app where none runs |
| `internal/afar` | what the companion knows of the Swarms on other computers: it follows each of them, joins it, brings the news from there, and does there what the person asks it for, also with goals |
| `internal/deliver` | checks the newest work of a project and pushes it if it is good; off unless the person turns it on |
| `internal/dev` | dev mode: builds the newest commit of dev, goes over to it, and back if it does not work. For a ready-built Swarm it loads a newer release in place of that |
| `internal/desktop` | notifications, and starting Swarm with the computer |
| `internal/chrome` | installs the plugin for the person's Chrome, and the helper that connects it with their Swarms |
| `chrome` | the plugin itself, as Chrome loads it |
| `internal/api` | the HTTP API |
| `app` | the desktop app: a client like any other |
| `wire` | the JSON clients see |
| `client` | a Go client |
| `install.sh`, `release.sh` | installs the ready-built Swarm on a PC, and makes the files for that |
| `.github` | has a release tested at Google when its pull request is opened, and publishes the tested files once the owner approved it. `draft.sh` is the way by hand, as for 0.2.0 |
| `containers/headless/app` | where the installer of the old Swarm was: says how to install the new one |
| `bench/install` | installs, updates and removes Swarm on a fresh Ubuntu, and looks at what is really there |
| `bench/core` | checks storage and streaming; results in `bench/results` |
| `bench/work` | checks copies, tools and commands, with a script instead of an AI |
| `bench/permit` | how well risky commands are told from harmless ones, and what the model hears about steps in Chrome, for which it needs a Chrome or Chromium; with a model it uses your plan |
| `bench/chat` | checks projects, tasks, reports, automations and the companion, with a script instead of an AI |
| `bench/merge` | checks how finished work gets into the person's branch, with a script instead of an AI |
| `bench/usage` | checks cost, live totals and the speed of both, with made-up numbers |
| `bench/app` | goes through the real app like a person, from the first start to themes and panels, on a screen that nobody sees, with a script instead of an AI |
| `bench/release` | says whether a packed release is safe to publish, with the very file that people download |
| `bench/orchestrator` | how well a real model does what a person asks |
| `bench/agents` | many real agents at the same time on one project; it uses your plan |
| `bench/provider` | checks a provider with real calls; the same checks for every one |
| `bench/services` | keys, the provider in use, tools, faults, pictures, files, PDFs, sound and videos of the person and long conversations of the services with a plain API, which a stand-in plays by their documentation |
| `bench/voice` | hearing and speaking: who does it, both streams, every fault, what it costs, that nothing is kept, and how long a word takes, with a script, a made-up service and the stand-ins of real ones |
| `bench/finished` | how often the app is wrong about whether somebody has finished speaking and whether a sound is a voice, and how long that takes, with made speech |
| `bench/claudecode` | breaks the connection of Claude Code on purpose, and looks at what the companion still knows after its conversation got too long, and that it forgets other computers when news began the turn (`apart`); free |
| `docs/api.md` | the API for client authors |
| `docs/companion.md` | one companion for all computers: how Swarm holds the connections to servers, what the companion sees and does there, what it learns about you by itself, its goals and name there, joining and news, and what is left open |
| `docs/files.md` | files that agents and chats make: where they are, tags, versions, and what can be missed |
| `docs/chrome.md` | the person's own Chrome for a thread: asking, what each step goes through, what ends it, and what is left open |
| `docs/avatar.md` | how to write a character for the companion, and what is checked |
| `docs/merging.md` | how finished work gets into your branch, and when it does not |
| `docs/delivering.md` | how checked work gets to a remote, and what an agent could still do |
| `docs/orchestrator.md` | projects, environments, tasks, automations |
| `docs/releasing.md` | what the installer does, the old Swarm, and a release: how a pull request has it tested, how the owner's approval publishes it, and making and testing the files by hand |
| `docs/dev.md` | dev mode: how Swarm keeps itself at the newest commit |
| `docs/updates.md` | how a Swarm that was installed ready-built goes over to a newer release |
| `docs/chrome-plugin.md` | your own Chrome for a thread: installing, allowing, ending and removing the plugin, and what it cannot do |
| `docs/chrome-store.md` | the plugin for the Chrome Web Store: making the package, and what has to change before the one from there works |
| `docs/chrome-privacy.md` | what the plugin does with the person's data, as the store shows it |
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

## Does it work?

    go run ./cmd/check                 # the last commit of this folder
    go run ./cmd/check COMMIT          # or any other: a branch, or the start of its number
    go run ./cmd/check -quick COMMIT   # only the new lines and the message of this one commit

Looks for keys and home folders in the new lines, builds the daemon and the app, runs `go vet`, and then opens the app on
a screen that nobody sees and uses it like a person, from the first start on: a project, a message and its answer, an agent
whose work goes into the project, a risky command that waits for an OK, an agent that is stopped, the companion, a question from
a thread on a server, the settings, and Swarm killed while an agent works. That is the list `works` in `bench/app/works.go`. A script plays the model, so no plan is used.
It ends with **GOOD**, **BAD** and why, or **NOT CHECKED** and why. Only GOOD exits with 0.

- It stands between finished work and GitHub, and nothing else does. It holds up nobody, needs no quiet computer and
  measures no time. If using the app fails, it is tried once more, and the result says so.
- A new step goes into `works` only if a person would say "the app is broken" without it. All of `works` stays under half a minute.
- Only what is in the commit is tested. It is built in `~/.cache/swarm-check`, which is kept, so only what changed is built. The
  first time takes minutes. Checks on one computer use it one after the other.
- Every commit that `@{upstream}` of this folder does not have is published. A private key, a token, a password in
  an address, a private mail address, the name of a tailnet, or the home folder of a user in one is BAD, also in a message,
  and also if a later commit removes it. It names file, line and commit, never the value. Names in examples, such as
  `/home/me`, `user:password@host` and hosts like `example.com`, are fine. The list is in
  `internal/keys/kinds.go`, and what is left out of chats comes from it too: there a private key is left out as a whole, here its first line is enough to find it.
- With `-quick` it looks for the same in one commit and builds nothing. Swarm can run that [before work goes in](docs/delivering.md#for-this-repository),
  as no later commit can repair it. If `$SWARM_REFUSED` names a file, it writes there why.
- It needs what `bench/app` needs. If `$SWARM_NOT_CHECKED` names a file, NOT CHECKED also writes there why.

`go run ./bench/app works` does the same with the folder as it is, and keeps a picture of every step.

## Is a release safe to publish?

    go run ./bench/release swarm-linux-x86_64.tar.gz

Only for a release, on Ubuntu 24.04, from the source that the release was built from. It takes the file that people will
download, builds neither `swarm` nor `swarm-app`, and prints the sha256 of what it tested. It ends with 0 only if every test
ran and passed. Each other one is **FAILED** or **NOT RUN**, with the reason, and nothing that failed is tried again. Only the four tests with a real model
run more than once, and one wrong answer of the model can be forgiven: see [When a model slips](docs/releasing.md#when-a-model-slips).

- **Nothing private**: every file and the archive's own notes are searched with the list in `internal/keys`, also inside the
  programs. It names file and place, never the value. What only looks like a value is shown with the reason: the name of a
  source file, or texts of the source that Go put side by side. A value that a library brings along is a find too.
  Only a mail address in `LICENSES.txt` is none if the whole text around it is, word for word, a license file that the library named there was
  published with, or one in `cmd/licenses/kept`. The test compares it with the modules and crates themselves, by the checksums in `go.sum` and
  `app/Cargo.lock`, and for the standard library of Rust with the page that comes with the compiler.
  Rust writes the folder of the build into the app, so build it with `RUSTFLAGS="--remap-path-prefix=$HOME=/build"`.
- **The app works**: what `go run ./bench/app works` does, with the two packed programs.
- **Somebody new gets through**: every page of the first start, and then a small change by an agent with a real model: one test for each of Google, OpenAI, OpenRouter and Fireworks. Each needs a key: see
  [The keys for the providers](docs/releasing.md#the-keys-for-the-providers), also for how to run only these. `go run ./bench/app newcomer` does the same with a stand-in for each, which is no proof for the real ones.
- **It installs**: the real `install.sh` on a fresh Ubuntu 24.04, without a desktop and with one. `swarm` and the app start and say the version in `internal/api/version.txt`, and the app opens on the first page for somebody new.
- **An update keeps everything**: the release before this one goes over with one click, while an agent works. The project, the threads, a changed setting and the rest that `bench/kit/lived.go` has
  are still there, and the agent's work comes in. A thread from before is opened at the left, its answer is copied from the window and sent in it, and it answers. After a new start the app opens on the companion, and all is there again. Who was set up before never sees a page of the first start. The one before is the latest release on GitHub: see `bench/release/before.sh`.
- **It comes back**: from this release to a newer one that changes the database and then does not start.
- **Broken downloads**: half a file, and another one that would work but does not fit the checksum, for `install.sh` and for the update. Nothing changes, and the whole file is then taken.
- **Removing**: the programs go, and every file in `~/.swarm` is as it was, and so is `~/.config/swarm-app.json`, what the person chose for the app.
- The `.sha256` has to lie beside the archive, because people get it too.
- `bash bench/release/ready.sh` puts all that it needs onto a fresh Ubuntu 24.04, with `sudo`. The tests themselves need none.
- A new test is one more line in `bench/release/main.go`.

## Rules for changes

- No unit tests. Whether Swarm works is answered by using it: see above. The other benchmarks are for a person who wants to know more, and hold up nothing.
- Build what you changed, try that one change once in the quickest way that really shows it, and end. One part of a
  benchmark can be that, such as `go run ./bench/chat many`. If the try takes more than about two minutes, leave it out
  and say so. Say plainly what is not proven.
- If it fails, fix the cause. Never get around a test, weaken it, or write code that only fits the test.
- An agent does not run `cmd/check` and no whole benchmark, unless the person asked for it in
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
`app/src/fonts` has two fonts as their makers released them, Lato 2.015 and JetBrains Mono 2.304, with their licenses beside them: both the SIL Open Font License 1.1.
A release has the licenses of all that is built into its programs in `LICENSES.txt`: `cmd/licenses` makes it from what is really built in, and `release.sh` stops if one is missing.
