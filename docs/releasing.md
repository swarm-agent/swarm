# Installing and releasing

`install.sh` puts the ready-built Swarm on a PC, and `release.sh` makes the files that it takes. For a
release they are made and tested at Google, and the approval of the owner publishes them: [see below](#a-release).

## What the installer does

It is for one person, on Ubuntu 24.04 or newer with x86-64, and needs no sudo. On a newer Ubuntu it says that Swarm was only tried on 24.04.

| Where | What |
| --- | --- |
| `~/.local/lib/swarm-agents` | `swarm`, `swarm-app` and the licenses. Whoever updates them by itself puts both there |
| `~/.local/bin/swarm` | leads to `swarm` there |
| `~/.local/share/applications/swarm.desktop` | the app among the programs, with a picture in `~/.local/share/icons` |
| `~/.bashrc` | one line, only if the person's shell is bash and does not look into `~/.local/bin`. With another shell the installer names the command with its full path |

- Everything is fetched, compared with its checksum, unpacked and started once before anything gets its place. If something
  is wrong until then, nothing has changed. The checksum is from the same place as the file: it finds a damaged download, and not somebody who took over the repository.
- Without a desktop, which is a computer with nothing in `/usr/share/xsessions` and `/usr/share/wayland-sessions`, only `swarm` is installed.
- Again is an update, beside the button in the app: see [updates.md](updates.md). A Swarm that runs is not ended: it stays the one from before until it starts the next time, and the installer says how to do that at once.
- `sh -s -- --remove` takes away what is in the table, and nothing in `~/.swarm`. It also ends that Swarm starts with the computer, and takes the helper for Chrome away.
  The app's own settings stay too, in `~/.config/swarm-app.json`, or in `$XDG_CONFIG_HOME` if that is set. A new install finds both again.
  At the end it says where they are, for whoever wants nothing left and deletes both. It names the file only if it is there, so not on a server without the app.
- `sh -s -- --from ADDRESS` takes the files from a copy of the releases: from `ADDRESS/latest/download`. They are checked in the same way.
- The command uses `wget`, because a fresh Ubuntu desktop has no `curl`.

## The old Swarm

That is every version up to v0.1.59.

- **With a window or in a terminal**, in `/usr/local/share/swarm`: its command is called `swarm` too, so the installer stops and says
  how to remove it. Nothing of it is changed. Once it is gone, a link `~/.local/bin/swarm` that still leads into that folder is
  replaced, and the installer says so. Any other file or link there stops it.
- **On a server**, in `/opt/swarm`: both can be there at once. It has no command `swarm`, other names for its services, and nothing in `~/.swarm`.
- **Its updates** do not take a new release, because they look for `swarm-v0.2.0-linux-amd64.tar.gz`, which must never be in one. The one with a window
  will offer the update and then say that this file is missing. The one on a server says that it cannot read which release is
  newest, and goes on. For that, the release has to be made for a branch and not for the number of a commit: `.github/release.sh` does so.
- **Its command** `curl -fsSL https://swarmagent.dev/install | sudo bash` leads to `containers/headless/app/install.sh` on `main`.
  There is now a text that says how the new one is installed.

## A Swarm that you built, as the service

It can run as `swarm-agents` with the same `~/.swarm` when the ready-built one is installed. Nothing of it is changed or stopped, and until you go over:

- The installed app and the command talk to the one that runs, because only one can use the folder.
- It is no release, so the app offers no **Update** and `swarm update` says no.
- At the next sign-in it is the one that starts.

The installer says so, with the line that goes over. It is for a service from `swarm autostart on`; for one that was changed by hand the installer says what to put into its file:

    ~/.local/lib/swarm-agents/swarm autostart on && ~/.local/lib/swarm-agents/swarm dev off && systemctl --user restart swarm-agents

- Threads, settings and all else in `~/.swarm` stay, and work goes on as [after an update](dev.md#what-becomes-of-the-work). Dev mode has to be off, or it would
  put its own builds in the place of the release.
- **From an older one** the database is updated at the start. Unlike with **Update** it is not tried on a copy before, and no copy is
  kept, so the older one cannot open it any more.
- **From a newer one** do not go over: wait for a release that has its commit. If its database is newer, `swarm autostart on` refuses before
  anything has changed. If only its code is newer, nothing notices that. `swarm status` says which commit runs.

## Making the files

    bash release.sh

- It takes the last commit and puts `swarm-linux-x86_64.tar.gz` and its `.sha256` into the folder `release`. It publishes nothing. The names have no version, so
  the address of the newest ones stays the same.
- The version is in `internal/api/version.txt` and nowhere else. `swarm version` from the archive has to say `swarm 0.2.0 (release)`, and `release.sh` makes nothing if it does not.
- It needs Go, Rust and what the app is built with. Built on a system that is newer than Ubuntu 24.04, the app may not start
  there: then `release.sh` says so and makes nothing. So use Ubuntu 24.04.
- `bash bench/install/try.sh BEFORE release` tries installing, updating and removing on a fresh Ubuntu 24.04. `BEFORE` is the folder of a build with an older version.

## A release

A pull request into `main` has the release tested at Google, and the approval of the owner, the account `swarm-agent`, publishes it. What GitHub does for that is in `.github`, and it builds nothing. The job at Google and the program that opens the pull request are not in this repository.

> [!NOTE]
> 0.2.0 was the last release made and published by hand. When this was written, none had gone the way below yet: it says what the files in `.github` do.

### Before the pull request

1. The number in `internal/api/version.txt` on `dev` has to be the new one. Nothing else picks it.
2. What is new for users belongs into [README.md](../README.md), in "New in" with that number. The text of the release is made by itself: it leads to the README, and has the commit, the SHA-256, the time and the list of tests, but not what is new.
3. `dev` has all of `main`, and the same `.github`. A change in `.github` goes into `main` before, with a pull request that changes nothing else.
4. Our own app makes the branch `release-1.2.3` at exactly the commit of `dev` that is to be released, and opens the pull request from it. Work on `dev` can go on. One from anybody else is not tested.

### The test

Opening the pull request starts it, in `.github/workflows/release-test.yml`. A later push does not.

1. **Look.** The pull request is from our app and this repository, the commit is on `dev`, its version is that of the branch and has no tag yet, `.github` is as on `main`, and after the merge `main` would have exactly the files of this commit.
2. **Google** builds the files from the commit and runs [all tests](../README.md#is-a-release-safe-to-publish) on them, also those with real models. That should take 15 to 25 minutes, and up to 15 more if there is no room at first. It is not measured yet.
3. **The result** is written into the pull request, with each test. The check `release-tests` is green only if all of them passed.

- **A commit is tested once.** If a test failed, a repair is a new commit and a new pull request. The number can stay.
- **Limits:** one test at a time, 3 a day and 10 in 30 days.
- If the tests never began, such as when Google had no room, the comment says so. Then **Re-run** tries the same commit again, and no new pull request is needed.
- Closing the pull request prevents publishing. It does not stop a test that already runs at Google.

### Approve, for the owner

1. Open the pull request and read the result.
2. Approve it. **That publishes the release**, and there is no other question. You can also approve before the test has ended: it is published only if all tests pass.
3. Wait for the last comment. It says that the version is published, or what to do.

To say no, do not approve. Close the pull request and delete its branch.

Once it is approved and green, GitHub merges it, and `.github/workflows/release.yml` does the rest:

1. **Publish** looks again at the approval and at Google's result, puts the tested files into a draft, makes the tag, publishes, and downloads the files to compare them once more.
2. **Outside** has no sign-in. It waits until everybody gets the new release, and runs the command of README.md in an empty home.
3. **Tell** writes into the pull request how it went.

| What the last comment says | What to do |
| --- | --- |
| NOT published | Take away the cause, then **Re-run failed jobs**. What is done is not done twice |
| The number is used up | Take the next number |
| Published, but not everything was checked | Look at it before you tell people, then **Re-run failed jobs** |
| DANGER | Delete that release at once. Its number is used up |

### What is made sure

- **The files are the tested ones.** Their SHA-256 is compared with that of Google's result when they are loaded from there, in the draft, and after publishing as everybody gets them. If they are others after publishing, the release is deleted, or the comment says DANGER.
- **The approval** has to be the last word of the owner on the pull request, and for exactly the commit that was merged. That of anybody else does not count.
- **The tag** is on the tested commit, by its number. An app that is only for that makes it. The draft names `main` and not the number of a commit, as [the old Swarm](#the-old-swarm) needs it.
- **Public before the approval** are the branch, whose commit is on `dev` anyway, and the pull request with the result. The files are not.
- **Nothing is released by itself**: no push to `dev`, no tag and no time does it. A merge that changes only `.github` publishes nothing.
- **Not signed.** Who can change a release can change its checksum too: see [updates.md](updates.md#how-a-download-is-known-to-be-genuine).

### Making and testing by hand

To try a release without publishing it, take one computer with Ubuntu 24.04 and x86-64, the larger the faster. It can be a new one that is deleted afterwards. Get the repository and go to the commit.
On a fresh computer, this puts there once what the build and the tests need. It uses `sudo`:

    bash bench/release/ready.sh

Then the two steps, the second only if the first ended with 0. It needs [a key for each provider](#the-keys-for-the-providers), each in a file `KEYS/name`:

    bash release.sh
    export SWARM_RELEASE_GOOGLE_KEY="$(cat KEYS/google)" SWARM_RELEASE_OPENAI_KEY="$(cat KEYS/openai)"
    export SWARM_RELEASE_OPENROUTER_KEY="$(cat KEYS/openrouter)" SWARM_RELEASE_FIREWORKS_KEY="$(cat KEYS/fireworks)"
    export SWARM_RELEASE_ELEVENLABS_KEY="$(cat KEYS/elevenlabs)"
    go run ./bench/release release/swarm-linux-x86_64.tar.gz
    unset SWARM_RELEASE_GOOGLE_KEY SWARM_RELEASE_OPENAI_KEY SWARM_RELEASE_OPENROUTER_KEY SWARM_RELEASE_FIREWORKS_KEY SWARM_RELEASE_ELEVENLABS_KEY

1. **Make** puts the two files into the folder `release`: [see above](#making-the-files).
2. **Test** runs all tests at the same time. Only if every one ran and passed, it writes `swarm-linux-x86_64.tar.gz.tested` beside the archive.

If one of them fails, it says why. `.github/draft.sh` put the files of 0.2.0 into a draft after that, which the owner published with a click. The way above does not use it.

### The keys for the providers

For each provider that takes a key and has models, one test goes through every page of the first start like somebody new: it gives the key, keeps the companion that is there, adds the project that the app
found, and goes on with Auto. No model is asked until then. In the settings it chooses the cheap model below for both, the companion with all threads and all agents, and then it asks the companion for a small change, until an agent's
change is in the project. Then that model gets [a small picture and a small PDF](#a-picture-and-a-pdf). ElevenLabs has only voice, and [a test of its own](#the-key-for-elevenlabs). All of them, or only some, also run without the rest of the tests:

    go run ./bench/release release/swarm-linux-x86_64.tar.gz providers
    go run ./bench/release release/swarm-linux-x86_64.tar.gz openrouter

Such a run ends with 0 if the chosen tests passed. It never says that a release is safe: it writes no `.tested`, and takes away one that is there.

| Word | Secret | Model | A run, about | Rights and limit of the key |
| --- | --- | --- | --- | --- |
| `google` | `SWARM_RELEASE_GOOGLE_KEY` | Gemini 3.5 Flash Lite | 3 to 10 cents | From Google AI Studio, in a project that has nothing else. Allow it only the Gemini API (`generativelanguage.googleapis.com`), and give the project a small limit for spending |
| `openai` | `SWARM_RELEASE_OPENAI_KEY` | GPT-6 Luna | 1 to 4 cents | In a project that has nothing else, with a hard limit for spending: an alert alone stops nothing. Restricted, with only List models: Read, and Model capabilities: Request, which `/v1/responses` needs |
| `openrouter` | `SWARM_RELEASE_OPENROUTER_KEY` | DeepSeek V4.1 Flash 1214 | up to 1 cent | An ordinary key, no management key, with a credit limit of its own that begins again each month |
| `fireworks` | `SWARM_RELEASE_FIREWORKS_KEY` | DeepSeek V4.1 Flash 1214 | 1 to 5 cents | The limit is for the whole account and not for a key: take an account that has nothing else, with a monthly spend limit |

- 5 dollars a month for each is enough. Delete the keys when no more releases are made.
- A test without its key is NOT RUN, and the others go on. The same if the provider cannot be reached, does not take the key, or its limit is used up. NOT RUN is never
  passed, so the release is not safe then.
- Each of these tests runs twice, and up to six times [when a model slips](#when-a-model-slips). The costs above are for one run.
- **What the cost rests on**: the prices in `internal/prices/list.json`, and the way with a stand-in, which takes 9 requests with 80,000 tokens in them together, at 4 bytes for one.
  The first number is for that and 2,500 tokens of answers. A real model takes more steps, so the second is for 230,000 and 12,000, which is a guess. Nothing is taken off for what is cached.
  At OpenRouter it can be some cents if somebody dearer than in the list answers. Each run prints its real tokens and what they cost by the list.
- **The picture and the PDF** are in that: one request of about 10,000 tokens to the companion with both files, nearly all of it what every conversation begins with.
  That adds at most 0.7 cents at Google, 0.3 at OpenAI and Fireworks, and 0.2 at OpenRouter: there a service reads the one page of the PDF for this model, at $2 for 1,000 pages.
- A key file has only the key, and only you can read it (`chmod 600`). Do not write a key into the command: it would stay in the history of the shell.
- The program takes the keys out of its environment at once and gives each only to the test of its provider. Swarm keeps it in the test's own folder, which is removed
  afterwards, also after a failure. It is hidden on the screen, and taken out of what the tests print.
- Pictures of every step stay in `swarm-linux-x86_64.tar.gz.pictures` beside the archive, in a folder for each provider, such as `openai`, and `openai-2` for its second run. If a test failed, the last ones show where. Of an update only those of a failure stay, with the logs, in `update-over`, `update-back` or `update-broken`. They are not part of the release,
  and the next run removes them.
- **Not counted**: a release [counts](../README.md#what-swarm-counts) who gets through the first start. So all tests of a release start the app and Swarm with `SWARM_NOT_COUNTED=1`, also on the fresh
  Ubuntu of `bench/install/try.sh`. Whoever starts a release by hand to try it sets that too.
- Without a key, `go run ./bench/app newcomer` goes the same way with a stand-in for each provider, and `go run ./bench/app newcomer openai` for one. That proves nothing about the real ones.

#### A picture and a PDF

At the end somebody pastes both into the box of the companion, whose conversation is open since the first start, as after a copy in a file manager, and asks which number is in each. The number is new in every run and stands only in the file: not in its name, its path or the message.

- The model may use tools, such as to close the goal of the step before. The test judges what they showed, and not their names: it fails if, after the question, anything but that message showed the model one of the numbers or any picture. That can be the answer of a tool, also one that failed, or news. It also fails if a thread has one of the numbers, because Swarm tells the companion how its threads are.
- All that the model says after the question counts, and not only its last message. The test fails if a number is missing, or if the model said a number with five digits that is in no file.
- The test says which tools were used, and that they showed no number and no picture.
- A kind that the chosen model does not take by the price list is not sent. The test says NOT SENT and not seen, and does not fail for it. Now that is only the PDF at Fireworks, and the one for ChatGPT, where nobody knows whether the plan takes it.
- At OpenRouter the model does not get the PDF itself but its text, which a service reads. The test says that too.

#### When a model slips

A real model can answer wrong although nothing is wrong with Swarm. So the four tests with Google, OpenAI, OpenRouter and Fireworks are judged by more than one run:

1. All tests run once. If all is well so far, these four run a second time.
2. Right both times: passed.
3. One slip: that test runs four more times, one after the other, and each has to be right.
4. Two slips of the same test: failed. If both the line and the numbers are wrong in one run, those are two.

- **A slip** is only a wrong answer of the model: the line in `opening.txt` is not the exact one, and the agent itself wrote it so although it had been given the exact line and nobody had given it the wrong one, or the answer about the picture and the PDF has a wrong number or lacks one.
  After a slip the run goes on to its end, and if anything else is wrong in it, it is no slip.
- **All else fails at once**, also a file that is missing, a line that the agent wrote in another way than it arrived, an answer that is empty or was cut off, and an error of the provider. Then no further run of any test begins, and one that was not tried often enough is NOT RUN.
- At the end, each of the four has one line more, with its name and how many slips there were: `SLIPS somebody new gets a change made with a real OpenAI model 1`.
- The stand-ins and the real Claude Code run once, and nothing is forgiven there.

### The key for ElevenLabs

One test connects ElevenLabs in the settings, has an answer in a thread read aloud, plays that sound into the microphone at the companion, and looks at the words
that arrive there. Its word is `elevenlabs`, and its secret `SWARM_RELEASE_ELEVENLABS_KEY`. What is said above about keys, NOT RUN and pictures holds for it too.

- Of the 24 words three quarters have to arrive, in their order, because a real service can hear a word differently. Signs and capital letters do not count.
  No other service is asked: a script plays the model.
- Take a key of its own that has only the rights Speech to Text, Text to Speech and Voices (Read). If one of them is missing, the test fails and names it.
  The account needs at least one voice. Give the key a small credit quota, such as 5000 a month: a run speaks 122 letters and hears them once. Delete it when no more releases are made.
- A run costs about 0.6 cents: 122 letters with Eleven v4 Turbo at 40 dollars for a million, which is 0.5 cents, and about ten seconds of Scribe v3 Live
  at 0.22 dollars an hour. That is worked out from `internal/prices/list.json`, and not from a bill. A plan with credits counts in another way.
- ElevenLabs keeps the text and the sound in the history of the account. Nothing in them is private.

Without a key, `go run ./bench/app elevenlabs` goes the same way with a stand-in. That says nothing about the real ElevenLabs.

### The sign-ins: only a stand-in

ChatGPT and Claude are used with the sign-in of a person, so there is no key to store for them. The same first start runs for both, up to an agent's change in the
project, but a **stand-in** on this computer plays the service: `bench/services/standin/signin.go` for ChatGPT, and `claude.go` beside it for the program `claude` and its models.
Their tests need no key, cost nothing, and have the words `chatgpt` and `claude`. They say STAND-IN in their names, also in `.tested`: that they passed is no proof for the real service.

- **What they show**: the buttons, waiting for the browser, coming back from it, that the first start then goes on by itself and says who is connected, choosing models, and that Swarm's own side goes together from there to the change.
- **What only a real sign-in shows**, for both: that the page of the service takes what Swarm asks for, that a person gets through it, and that the plan then allows these models and answers.
- **ChatGPT**: also whether the models of the account, its limits and the renewing of a sign-in are as the documentation says.
- **Claude**: also that Claude Code is found and installed, that `claude auth login` opens the browser when the app starts it, and that its version of today speaks as Swarm expects. The stand-in is written after
  what Swarm expects, so it cannot find a difference there. `go run ./bench/claudecode` tries a real Claude Code, without a sign-in.
- No Claude Code of this computer can be reached: its program is not in the `PATH` of these tests, and their home folder is a new one.

So before a release, somebody goes through the first start once with each real sign-in, on a PC that never had Swarm. For Claude, most of that can be [a test](#the-real-claude-code).

### The real Claude Code

The same way also runs with the installed Claude Code and the sign-in of a person: from the first page to an agent's change, then the picture and the PDF. The test has REAL in its name and runs
only if its word is there. The usual run and the word `providers` leave it out and never say that it passed:

    go run ./bench/release release/swarm-linux-x86_64.tar.gz real-claude

It is for a computer of that person, before publishing, on exactly the files of the release. Until it is published, they lie in a closed store at Google, so this needs somebody who may load them from there. Copy the archive and its `.sha256` to that computer, and compare the SHA-256 that the test prints with the one in
the pull request. Do that in a folder without `.tested`, because a run of only some tests removes it. The sign-in is never copied to another computer.

**Signing in**, once, by the person, also on a server without a screen. The command shows an address for the browser of any computer, and then takes the code from that page:

    (set -o pipefail; mkdir -p -m 700 ~/.config/swarm-release-claude && cd ~/.config/swarm-release-claude && env -i HOME="$PWD" CLAUDE_CONFIG_DIR="$PWD" PATH=/usr/bin:/bin TERM="$TERM" DISABLE_AUTOUPDATER=1 "$(command -v claude)" auth login 2>&1 | sed -unE 's|^https://\S+/oauth/authorize\?\S+$|Open this address in your browser:\n\n&\n\nThen paste the code from that page here and press Enter. You will not see it. To stop, close this terminal.|p; s/.*(That doesn.t look like the full code|That.s a web address, not the code|Login successful|Couldn.t log in).*/\1./p')

- **What is shown**: Claude Code itself writes the code on the screen, and can name the account. If an AI gave the command to the person in Swarm, it gets what the terminal shows. So `sed` lets through only the
  address to open and fixed words on how it went. The code is not seen while it is pasted. If it was not whole, paste it again. The exit code is that of Claude Code: 0 is signed in. Ctrl+C does not stop it, closing the terminal does.
- **Its own place**: the sign-in is only in `~/.config/swarm-release-claude`, where Claude Code itself keeps it. The one in `~/.claude` is not used, changed or signed out. If the folder
  leads to that one, or another program uses it, the test stops. It uses the sign-in where it is, as a copy could end the original when it is renewed.
- **Afterwards** only the files of the sign-in are left there. Conversations are removed. Claude Code is not updated by the test.
- **NOT RUN** without the sign-in, and if Claude Code gives no answer without Swarm either: the limit of the plan is used up, or Claude cannot be reached.
- **The account** is not in what the test prints. Claude Code tells the model its address, so no pictures are kept if the address is in any file of the run, or if the test ended as NOT RUN.
- **What it uses**: limits of the person's plan, with Claude Haiku 5.5 for threads and agents. By the way with a stand-in and the guess for a real model [above](#the-keys-for-the-providers) that is 80,000 to 230,000
  tokens read and 2,500 to 12,000 written, about 1 to 5 cents by the price list. Anthropic does not say how much of a plan that is. Each run prints its real tokens, and says so if some of it was
  beyond the plan: with extra usage turned on in the account, that costs money.
- **Not covered**: the click on "Sign in to Claude", the browser, and coming back from it, because the sign-in is there before the test begins: the page with the providers shows it as connected, and the test clicks **Go on**. Also not that Claude Code is missing or gets installed.
- **The terms**: Anthropic [says](https://code.claude.com/docs/en/legal-and-compliance) that the sign-in of a plan is for ordinary use of Claude Code, and that who builds a product should use an API key. It also
  says that a person may sign in to the unchanged Claude Code with their own plan. Whether a release test is ordinary use is not said there, so the person whose plan it is decides that.

To end it, run the same command with `auth logout` in place of `auth login`, and remove the folder.
