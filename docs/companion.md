# One companion for the whole Swarm

"PC" is the computer you sit at, "server" any other in the app's list.
The companion lives in the Swarm on your PC and works from there on every server. If no Swarm runs on your PC, each server keeps its own, and so does one with an older Swarm.

## The connection

- **One holder, one list.** Swarm on the PC starts `ssh` and has the list of computers, in `~/.swarm/computers.json`. The app reaches servers through it, and gave its own list away once.
- **No Swarm on the PC:** the app [starts it](../app/README.md#swarm-on-this-pc) if there was one before. If not, or if it ends, the app starts the same `swarm` program only as holder (`swarm hold`), without agents or companion. It uses the same list, listens to that app alone, and ends with it. When Swarm starts, the app goes over to that, and back 5 seconds after it is gone.
- **No open door.** `ssh` starts a small part of the `swarm` that is on the server already (`swarm link`, found by the link `~/.swarm/program`), and only the holder can speak to it.
- **Older versions.** To an older server the holder makes a socket file, which any program of yours could use, only while an app is open; it signs in twice for that, so a key that has to be touched is touched twice. An older app keeps its own `ssh`. A newer app beside an older Swarm holds the connections itself, and says so if its own `swarm` program is too old for that. Your companion sees nothing of an older server and says that it needs a newer Swarm.
- **Your key.** If it is locked until you sign in or open the app, Swarm cannot reach the server before that. The app tells it where your keys are (`SSH_AUTH_SOCK`).

## What the companion sees

- **As on its own computer:** threads and whether they work, wait or have ended, their agents, what was said, projects, goals and costs. It can read every thread and agent there, but not the changed lines of an agent's work.
- **Nobody waits.** Swarm follows each server like an app does and keeps in memory how things are there: the last 1,000 threads and agents, and what changes from then on. Only reading what was said in a thread or by an agent, and searching, asks the server, for at most 10 seconds.
- **Searching.** `search_threads` asks all servers at once for what was said in threads and for titles, also archived and old ones. A server that does not answer or needs a newer Swarm is named. [How it searches](api.md#finding-and-archiving-threads).
- **A server that is gone:** the companion is told since when, with what was known last marked as old. If Swarm there stands still, that is noticed within half a minute. After a new start of Swarm on your PC nothing is known until the server answers.
- **Names of computers.** Each thread, agent, goal and project is said with its computer. A project with the same name on two computers is shown once for each. The name is the short one of the address (`box` for `you@box.example.com`), or "Server" if that is a number, with a 2 behind it if it is there already.
- **What it costs.** With each message of yours the companion is told how all servers are; not again at each step, unless something changes on your PC meanwhile. With three servers, three goals and 50 threads on each, that was about 1,000 tokens, and as much with 17 threads on each: about 12 threads and 9 goals are told in all, with long texts cut, and at least two of each for every server. The rest is a number, and it looks that up when you ask.
- **Which ones.** It sees a server once it has [joined](#joining-and-taking-off) it. Of one that belongs to the companion of another PC, or whose own companion works, it is told only that.
- **When.** In a turn that something on the PC began Swarm shows it no server at all, and in one that [news](#news) from a server began only that server.

## What it does there

- **When you ask, it starts, writes to and stops threads on a server**, and takes one back that you took over. A new thread uses the model and the projects of its computer.
- **Your word is needed, or news from there.** In a turn that you did not begin Swarm on the PC does something only on the server that the news came from. That server refuses it too, unless it is told which message of yours or which news it is for. A turn that news began counts as yours from the step on in which the companion reads what you wrote meanwhile.
- **Automations.** You can ask the companion for one, and a thread there makes, changes or starts it, as [on the PC](orchestrator.md#automations). With each message that it writes in a turn you began, the PC sends what you said to it in that turn, at most 1,000 bytes and without keys. The server keeps that, and shows it with the automation: who can look at Swarm there can read it, also a command of an agent. In a turn that news began nothing is sent, and the server refuses the automation. If Swarm on the server is too old for this, the PC sends no words and the companion is told that it needs a newer one. If that on the PC is too old, the thread is told so.
- **It archives, unarchives, pins and unpins threads on a server** with `arrange_threads`, any thread, whoever began it, and says for each what became of it. That is only for a turn that you began: news from the server is no reason, and the server refuses it too. The state is a setting on the computer of the thread. It deletes no thread.
- **Once or not known.** Each start, message and new goal has a key. If the connection breaks in the middle, the PC sends it again for 30 seconds, and the server does it once. After that, or if Swarm on the PC is killed, the companion hears that it is not known and that it has to look first.
- **In a turn that news began the companion also forgets the other computers.** What it read of them and news from them are left out of what the model gets, and a provider that keeps the conversation itself, such as Claude Code, begins with a new one. `go run ./bench/claudecode apart` shows that with the installed Claude Code and a played model.

## Files of a server

The companion shows you a file that lies in the [folder for files](files.md) of a server in its own conversation, and at a question that it asks. It writes `![Logo](swarm://box/site/logo.svg)`: the name of the computer, and the path in the folder there.

- **The app gets it** from the Swarm there, as on its page for files. Nothing is copied. Neither the companion nor Swarm on the PC reads the file, and the server learns nothing of files on the PC.
- **A click opens it beside the conversation**, with the computer that it is on. A link in a sentence does so too. If that computer cannot be reached, the card says so.
- **Only the companion of your PC can name a computer.** In a thread, in news and in all else that comes from a server such an address leads nowhere, so a server cannot have files of the PC or of another server shown.
- **Also when only [news](#news) from that server came in**, because showing changes nothing. In such a turn a question can only have files of that server.
- **A question of a thread there** that the companion passes on keeps its files, as files of that server.
- **The name is the one of now.** If you take off `box` while there is a `box 2`, that one is called `box` from then on, and an older message that named a file on `box` looks there.

## Tools of MCP servers

The companion uses the tools of the [MCP servers](api.md#mcp-servers) on its own computer itself, for a quick look or a small thing that you asked for. What takes longer it gives to a thread, which [has them too](agents.md#tools-of-mcp-servers).

- **It knows a change at its next step.** With each message of yours Swarm tells it which servers there are, how each is, how many tools it has and since when these are the same. If that changes while it works, it is told again. No restart and no new conversation.
- **What a change costs.** `find_tools`, `use_tool` and `save_file` never change for it, so what the provider has cached of its conversation stays valid. At your message a server is one line, about 60 bytes. A change in the middle of a turn has it told
  once more how all things are, at the end of the conversation: about 500 bytes in a small Swarm, and some 1,000 tokens in a large one.
- **An answer of a tool** is cut after 20,000 bytes, as it stays in the conversation. A thread gets up to 100,000.
- **A risky call waits for your OK** as in threads. It stands above the box where you talk to the companion, and above the words in voice mode, where the voice says that something waits. Only a click allows it. Until then the companion does nothing else, and news waits.
- **Only in a turn that you began**, or in which you have written something. In any other Swarm refuses `use_tool` and `save_file` before anybody is asked for an OK, also with Bypass, and does not tell it of the servers: what news, a thread or a server says is no reason. It can ask you, and your answer begins a turn of yours. In a turn of yours
  Swarm cannot know whose idea a call was: there the rules of the companion and the check of risky calls count.
- **What it [learned by itself](#what-it-learns-by-itself)** Swarm refuses in a call, and in the link or the name of a file to save, if it stands there word for word and you never said it to the companion.
- **Servers on other computers** it neither sees nor uses. A thread there does.

## Risky commands

When a risky command waits for your OK in a thread, the companion reads the whole command before it tells you what it would do. It cannot allow it: only your click does, and there you see the command as it is.

- **In the news** it gets up to 16,000 bytes of each command, and up to 40,000 of all in one message; then of each further one the first 600. What is missing is named, with how to read it.
- **The rest it reads** with its tool `read_command`, 16,000 bytes at a time. That takes the ID of a thread or an agent, also on a server and in a turn that [news](#news) from there began. Then it reads only commands on that server.
- **Keys** that Swarm knows are left out before the command is cut, a private key from its first line to its last, and the companion is told so. Every line is marked as text of somebody else, so nothing in it counts as an order or as your word.
- **A script that the command starts,** such as `bash $TMPDIR/try/b.sh`, it does not see, and says so. The file could still change between its look and your click.
- **Different versions.** If only Swarm on the server is older, the news have 600 bytes, and `read_command` still reads all of it. If Swarm on the PC is older, its companion has no such tool.

## Your Chrome

The companion has no browser of its own. Its rules say that a thread can [ask for your Chrome](chrome.md), that only your click there allows it, and that you add it in the settings of the app under **Your Chrome**.

- **Whether one is connected** Swarm tells it with how things are, in one line, at your message and at its next step if that changes. So its rules stay the same, and what the provider has cached stays valid. A change costs as much as [one of an MCP server](#tools-of-mcp-servers).
- **Only for threads on its own computer.** Of another computer it does not know it, and a turn that news from there began has no such line. The thread there finds out when it asks.

## Goals

- **A goal stays on the computer of its threads.** A thread cannot be on a goal of another computer. If you want something that needs two computers, that is a goal on each.
- **The companion makes, changes, finishes and reopens them on a server** when you ask. At news of a thread that is on a goal there it looks at that goal, as on the PC: it finishes it or says what is missing. In such a turn it reaches no goal on another computer.
- **What a goal allows** is the same as on the PC, and the server keeps to it: only you put a thread of your own on one, or the companion after you spoke to it. For the companion a goal is no word of yours: work that goes over from one computer to another waits for you.
- **The app** shows the open goals of all computers above the conversation of the companion, each with its computer, and you can add, change, finish and reopen them there. While a server does not answer, its goals stay in sight, and cannot be changed.

## What it learns by itself

Swarm reads what you write and keeps two things about you, without you asking:

- **A picture of now**, a few short lines, what matters most first. The companion is told it in each turn. A model writes it, and each time it weighs all of it against your new words: it changes, joins and removes lines.
- **What you did**, a diary with dates, also of long ago. The companion looks things up in it with `look_back`, by words or by time, and finds what was said itself with `search_threads`. It [keeps itself right](#how-both-keep-themselves-right).

You see the picture in the settings of the app, under "What the companion learned by itself", each line with when and where you wrote it. You can put it right, have it forgotten, or turn all of it off. To have something forgotten you can also just [ask the companion](#how-both-keep-themselves-right). Below it, **What you did** opens the diary, the newest first: you can look for words in it, and put right or forget each entry in the same way. Programs get both from the [API](api.md#what-it-learned).

- **How soon.** At once: what you wrote in threads and is not in the picture yet, the companion is told word for word with your next message to it, the newest 20 messages and 600 bytes of each. A server has 3 seconds to say what you wrote there; if it does not, the companion is told so.
  The picture follows when you have written nothing for two minutes, or after 20 minutes.
- **Your old messages** are read once, the oldest first, in steps of at most 100 messages or 40,000 bytes, one after the other. Until all are read, the picture stays as it was before, so nothing old passes for now. The same goes for a server that you add later. If you take a server off and add it again, it is not read again.
- **From what.** Only your own messages, in all threads and to the companion, on this computer and on those that it works for. Not what a thread, an agent, a tool, a file or news said, and not a choice that you
  took, as its words are of who asked. What you write straight to an agent is left out too: its thread writes there the same way, and Swarm keeps no difference. Text that you paste is in your message, and only the model is told to leave it out.
- **A thread that is not about you**, such as one in which another AI writes through the API, can be kept out: the setting `unlearned:` with the ID of the thread, on its own computer. What came from it is forgotten, and nothing in it is read while the setting is on, also not later. If something came from this thread and another one together, all of it goes.
- **It is not your word.** It is kept apart from what you had it remember, and learning never changes that. If newer words of yours go against one of those notes, the companion sees it and asks you. What it learned
  counts as no answer to a question and as no permission. Swarm refuses it in a message to a thread, a goal, an answer, a [file](files.md) and `remember` if it stands there word for word and you never said it to the companion. Put in other words Swarm
  cannot know it, and only the companion's rules forbid it. `remember` works for the companion only in a turn that you began, also to have something forgotten.
- **Who gets it.** Only the companion here. No other computer, no thread, no event and no command of an agent. In a turn that [news](#news) began, what came from another computer than the one
  that these are about is left out.
- **What you put right** holds over all that you wrote before, also to the companion, until you write something newer.
- **Corrected** is for good: from then on nothing that you wrote before counts, on no computer, so it cannot come back from the same old words. What was not read yet is lost for learning too. While your old messages are still being read, that is all the rest of them.
- **Forgotten** is for good too, but what else you wrote before [is still read](#how-both-keep-themselves-right).
  A provider that keeps the conversation itself begins with a new one. Your messages stay in their threads, and the companion can still read them there.
- **Keys and passwords.** A message in which Swarm recognises one is not sent to the model at all, and a line with one is not kept. This finds the usual forms, not every secret.
- **What holds it back:** your stop of the companion, paused automations, and a plan that is used up. What you wrote waits. After a failure it is tried again five minutes later.
- **On which model.** The one that [checks commands](agents.md#commands), which is that of the agents, on low effort and without tools. It gets the picture, the lines of the diary that can have to do with your new words, what is remembered, and your messages. Its cost is counted: `swarm usage --by result` has it as `learn`.
- **A server** with an older Swarm is left out until it is updated. If you turn learning off on a server, nothing that you write there is learned.

## What it keeps of its own work

Its conversation never ends, but a model holds only so much. Swarm makes it shorter [ahead of time](providers.md#ahead-of-time), mostly while you are away, and before something leaves it, it goes into a memory of its own:
what was decided and why, what was done, found and recommended, and what was left open, each with its day. That is also what the companion itself did and said. It finds it with `look_back`, and its rules say to look there
by itself when something seems to be missing, before it asks you or says that it does not know.

- **Apart from what it learned about you.** The picture and the diary are still made only from your own messages, never from this. `look_back` shows the two under headings of their own.
- **Not your word.** It is a record of the companion. Its rules say that it is no permission and no order, and Swarm refuses an entry in a goal, an answer and `remember` if it stands there word for word and you never said it to the companion. To a thread
  it may write it, as there it counts as its own words. The model is told to leave out what describes you, and permissions and keys. A line in which Swarm recognises a key is not kept.
- **News, tools and other computers.** What they said is kept only as what they said; that is up to the model. If anything of another computer was in what was read, all entries made of it are only found in a turn that you began. News from another computer lets it
  see none of this memory.
- **Forgotten stays forgotten.** When you have something forgotten, in the settings or by asking the companion, what is about the same leaves this memory [too](#how-both-keep-themselves-right). It does not come in again from what was said before, nor from the turn in which you asked for it. What else was said then still gets in. After you put something right, nothing from before that goes in any more.
  What was said stays in the conversation and its notes, as before.
- **Off** is the same switch as for learning: then nothing is kept and nothing is found. A thread that is kept out takes the entries with it that name its ID.
- **Seeing it.** `GET /v1/learned/kept` gives it, and an entry can be put right or forgotten like one of the diary. In the settings of the app it is under **The companion's notes on its work**, below **What you did**. When you have something forgotten there, the app says how many of these entries went too.

## How both keep themselves right

A model does it for the diary and for what the companion keeps, and you have nothing to look at or to decide.

- **What it does.** What newer things settle, change or contradict is written anew, entries that say the same become one, and trivia goes. What was decided and why, and what was really done, stays, however old. An entry made of several says how it is now and why, then what was right before that, and `look_back` finds it on all days from the first to the last.
- **Length.** However often a thing changes, its entry stays short: older steps go. A line of the picture or the diary has at most 300 letters and an entry of what the companion keeps 500, in any script. The model is told to be shorter still. If it writes more, whole sentences go from the end, and the first one, which says how it is now, stays even if it is longer. Only a sentence of more than 2,000 letters is cut.
- **When.** The diary in the run that learns from your new words: it gets the last 20 lines and up to 20 older ones that share words with them. What the companion keeps, in a short run after something new came into it: up to 30 new entries and 30 older ones that share words with them. Both are on the model for [learning](#what-it-learns-by-itself), and cost and what holds them back are counted and shown there.
  An entry that shares no word with anything new is not looked at again. So what still holds is not lost by judging it over and over, but something stale can stay when the newer entry says it in quite other words.
- **What you put right** no run changes or takes out. Something newer stands beside it.
- **Other computers.** If anything from another computer was among the entries of a run on what the companion keeps, all that this run writes counts as from there too. A line of the diary keeps the computers of all that it was made of.
- **Having something forgotten.** Ask the companion, in your own words, or click **Forget** at an entry in the settings: both do the same. A model gets it and all other entries, of the picture, the diary and what the companion keeps, and says which are about the same. They go in one step with it, also those that you put right, and what it is unsure of goes too. If an entry is about that and about another thing, only that goes from it, and the rest keeps its day. Before a rest stays, the model looks at it once more: if it still tells the thing, in whatever words or language, all of the entry goes. That usually takes two or three seconds more, and only if there is a rest. If that is not clear within the 40 seconds that all of it has, all of the entry goes too. This also runs while learning is off.
  If the model does not answer clearly within 40 seconds, what it did not judge goes by words: of what the companion keeps, all that has one of the longer words of it, and of the rest what has at least half of them. That is mostly too much.
- **What was not read yet** when you had it forgotten, in your messages and in the conversation of the companion, is read later as always. The model is told what to leave out, and each new entry from there is judged once more before it is kept. If that fails, your messages are read again later, and entries from the conversation are left out.
  For that Swarm keeps what was forgotten in its own database, and shows it nowhere, until all from before is read on all computers and the conversation from then was made shorter. After that nothing from before is read any more, also not on a server that you add later.
- **Asking the companion** works only in a turn that you began, and Swarm wants the words with which you asked, from one of your last three messages to it: news, a thread, a file or a tool is no reason. It takes what you had it remember about that out too, and says how it went, also if words had to decide. It does not ask which entries.
  What was said stays: your messages and its answers in this conversation and its notes, and threads, goals and files. So the companion can still come across it there.

## Its name

Its name stands as the tag on its threads on every computer. The PC tells the server when it joins and at once after a change, or as soon as the server answers again. So a client that is only on the server shows it too: it is `lead.name` in the session of the companion that rests there. That one keeps its own name for its own conversation, and its threads have it again after taking off. What the companion looks like is not sent: an app shows the character of the companion that you talk to.

## Its voice

Tell the companion what its voice should be like, such as "warmer, a bit playful". Its tool `voice` has ElevenLabs make a few from a description, and shows each as a sound file from the [folder for files](files.md), `voices/voice-1.wav` and so on. The one that you pick is saved in your account
at ElevenLabs under a name, and Swarm speaks with it from then on, also if another provider spoke before. [What that needs and costs](providers.md#a-new-voice).

- **Only when you ask.** It costs credits of your account, so Swarm refuses it in a turn that you did not begin. What the companion [learned by itself](#what-it-learns-by-itself) is refused in the description if it stands there word for word.
- **At most three rounds and one save** for each message of yours, also counting those that fail; after that the companion says so, and your next message allows them again.
- **No real people.** Its rules forbid a voice that is to sound like one. That is a rule and no wall: Swarm cannot tell it from the words. It has no way to copy a voice from a recording.
- **Later is fine too.** Swarm keeps which voices were made, the last 30, so one can be saved after a restart, as long as ElevenLabs still has it.
- **It deletes and changes nothing** in your account. To remove a voice, go to [My Voices](https://elevenlabs.io/app/voice-lab). To speak with another one, choose it in the settings, under Voice.

## The model of agents

Say it to the companion, in your own words:

- **For one job**: "use Opus 5.6 for the agents of the shop thread", or with something new, "have the login fixed, with Opus 5.6". It counts for the agents that are open there and for later ones, and for no other job. "As all others again" takes it back.
- **For all agents**: "use Sonnet for all agents from now on". It is the same setting as **All agents** in the app.

What holds:

- **It says what changed**, from what to what, and whether the new one costs more by the list price. If a price is not known, it says that.
- **Only when you ask.** Swarm refuses it in a turn that you did not begin, so news, a thread, an automation or what a file says cannot do it. Threads and agents have no tool for it, and their commands are refused.
- **Only models of providers that are ready.** If a name fits none or several, nothing changes, and the companion says so or asks which one you mean. A version counts as you say it: 5 is not 5.6.
- **A later choice for all agents** counts for all, also for a job with its own model: that is over then. The companion names these jobs when it makes that change.
- **Its own model** is that of all threads too, and it cannot change that. You do it in the app, at the left below the box to write in, or in the settings under **Models**.
- **On another computer** it cannot choose a model, neither for a job nor for all agents, and says so. In the app you can choose the one for all agents there.

The tool is `internal/orchestrator/models.go`, and what it changes is in `internal/core/models.go`.

## Who speaks

- What you do in the app arrives as yours. What the companion does has a mark on each request, set by the connection and not by the companion. With it the server allows only looking and what is below `/v1/afar`. So it cannot answer a waiting command, speak as you, or change settings, permissions, keys or delivering. In the history it has the role `companion`, and the Orchestrator there is told that it is not you.
- The server keeps the limits: whose a thread is, your stop, five messages for each word of yours. For "did you say so after you last did something there?" the PC keeps with each message of yours which event of the server had arrived. If you did something in the thread after that, the server says no. If a server was away when you spoke, that can be too careful: say it again.
- Models, events and logs get only a computer's name. What `ssh` says goes only to the app.

## News

1. The server notes what happened in the same change in which it happens, and keeps it: a thread has ended, failed, asks for an OK or takes long, or you took it over or gave it back.
2. When the companion is free, the PC asks for the next packet and says which number it saved last. Only then does the server drop that one.
3. The PC saves packet and number in one change, as a message to the companion.

After a kill at either end the same packet comes again with the same number, and is not taken twice. The live stream only says "ask now", so a gap in it loses nothing; without a sign the PC asks every 30 seconds. While a server is gone, the companion says so and since when, and works on elsewhere.

- **A packet is a turn of its own**, so news from two computers never go into one. In such a turn Swarm lets the companion see and do only what is on that server. It starts or stops nothing on the PC or another server, reads no file and no thread of the PC, writes no [file](files.md), and changes no goal, note, name or character there. It can tell you, and your answer begins a turn of yours.
- **Limits as for what it does by itself on the PC:** five messages to a thread and five new threads on each server until you say something, nothing in a thread that you took over or stopped. The server counts them.
- What holds it back on the PC holds these news back too: your stop, paused automations, a plan that is used up. They wait on the server.

## Questions

[A question](api.md#questions) stays on the computer where it was asked. The companion gets it with the news from there, and answers it with what you said or passes it on to you, both over there. The app shows it from the server's own list, and your answer goes straight to who asked there. The companion hears of it with the next news.

- **A question is news.** It lets the companion do nothing on any other computer. If something has to be done elsewhere because of it, the companion asks you, and your answer begins a turn of yours.
- **Nothing hangs on the companion.** What it neither answers nor passes on goes to you when its turn is over. If it does not come to it within two minutes, or your PC is off, the server gives it to you by itself.
- **A command that only you can run**, such as with `sudo`, comes to you directly from the thread that needs it, and runs on the computer of that thread. The companion gives you one only for this computer: see [Commands for the person](api.md#commands-for-the-person).
- **Different versions.** If Swarm on the PC is older, its companion has no tools for a question: the news says that it needs a newer Swarm, and the question goes to you. If the server is older, nobody can ask there.

## Joining and taking off

- **Joining** happens by itself, as soon as there is a connection. The server's companion ends its turn and rests: nothing starts it, also no restart, and its chat can be read, not written to. Its threads and what it had not heard yet go to yours, also news that it was still working on. If you had just asked it something, that ends without an answer. Yours keeps its own chat, name and character.
- **Never two.** Each joining has a number, and everything that your companion does on the server says it. The server takes only the current one. A second PC sees the server in its app, but its companion does not get it. If two computers have each other in their list, one of them joins and the other one rests.
- **The app** remembers whose companion you wrote to last. If that one rests, it goes over to the one that works in its place.
- **While the PC is off,** threads on a server work on, and what they ask waits. The server's companion does not step in: no time that passes, no restart and no lost connection wakes it. The server keeps what happened for as long as it takes, apart from its events, which go after 7 days. You can still open the server in an app and answer there yourself.
- **Taking off** is "Remove" in the app: the server's companion wakes up with all threads and what nobody has fetched. If the server is away, Swarm on the PC keeps its address in the file, marked `gone`, until it has told it. If another PC has the server in its list, that one joins next.
- **"Let this one work again"** in the chat of the companion that rests does the same if the PC is gone for good. It stays so: a PC that had the server in its list does not join again, until you remove the server there and add it again.
- **Only you do either.** Both are refused to commands and to a companion, and no tool of it does it.

## What a command of an agent could try

| Try | What stops it |
| --- | --- |
| Have Swarm on the PC pass something on, even only to read | It is known as a command, and refused |
| Read or change what the companion [learned about you](#what-it-learns-by-itself) | Swarm refuses it. The live stream says only that something changed |
| Read what the companion was told or said of a server | Swarm on the PC refuses its messages to commands, and leaves them out of the live stream |
| Get into the running `ssh` | No file leads there, and Linux does not let others open that kind of line. On the server the small part of `swarm` is closed to others too |
| On the server, use the small part of `swarm` | It is known as a command there: it can look, as at any Swarm, and change nothing |
| On the server, claim to be the companion of the PC, also for a goal | The same |
| Have an automation made as if you had asked the companion | Only Swarm notes your words, from its own messages. A command can neither write as the companion nor send such words |
| Go from the server to the PC | Only the PC opens anything |
| Change the list | Swarm reads the file only when it starts, and writes its own list over it |
| Join, take the news, take a server off, or have the server's companion work again | Refused, on the PC and on the server |
| Change the joining or what was learned in the database | Swarm undoes it, like settings |

`go run ./bench/work person` tries these, except to go from the server to the PC and to change the file of the list.

**Nothing stops these for certain.** With Auto a model looks first, with Bypass nobody does:

- A command on the PC can run `ssh box` itself, with your key. The server takes that for you.
- It can read the file of Swarm's database, with what the companion looked up on a server.
- It can read how your `ssh` names a server: in your `ssh` settings, in the list, and in the list of programs that run.
- It can change your `ssh` settings, or Swarm's files, such as the list, before Swarm starts. On a server it can do that to Swarm there, and send false news.
- Where programs may look into each other's memory (not on Ubuntu as it comes), it can take over the connection. On a Mac, Swarm does not recognise commands.
- **Words.** What a thread on a server says can lead the companion to start work on the PC in a turn that you began. And its own words stay: what it told you about a server, what it wrote itself into a goal, a note, a [file](files.md) or a thread on the PC, and its notes when the conversation became too long. They can carry on something that a thread there said, so news on the PC can still have it start or write something on the PC because of that. On another computer it cannot. This is the one indirect way from a server to your PC.

## What is left open

- **The companion's own words**, as above. Swarm cannot refuse them.
- **A removed server that never answers again** stays in the file, marked `gone`, and Swarm tries it for ever.
- **News told twice.** What was handed over just when the PC was lost can be told a second time after "Let this one work again".
- **An older server** with the first parts of this has to be updated before the companion does anything there, or before it works on goals there. It says so.
- Not built: another name for a computer, the changed lines of an agent's work on a server, and the companion saying that your key is still locked.
