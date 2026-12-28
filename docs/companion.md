# One companion for the whole Swarm

**Built are steps 1 to 4.** Step 5 is the design. "PC" is the computer you sit at, "server" any other in the app's list.
The companion lives in the Swarm on your PC and works from there on every server. If no Swarm runs on your PC, each server keeps its own, and so does one with an older Swarm.

## The connection (built)

- **One holder, one list.** Swarm on the PC starts `ssh` and has the list of computers, in `~/.swarm/computers.json`. The app reaches servers through it, and gave its own list away once.
- **No Swarm on the PC:** the app starts the same `swarm` program only as holder (`swarm hold`), without agents or companion. It uses the same list, listens to that app alone, and ends with it. When Swarm starts, the app goes over to that, and back 5 seconds after it is gone.
- **No open door.** The way to a server was a socket file that any program of yours could use. Now `ssh` starts a small part of the `swarm` that is on the server already (`swarm link`, found by the link `~/.swarm/program`), and only the holder can speak to it.
- **Older versions.** To an older server the holder makes the socket file as before, only while an app is open; it signs in twice for that, so a key that has to be touched is touched twice. An older app keeps its own `ssh`. A newer app beside an older Swarm holds the connections itself, and says so if its own `swarm` program is too old for that. Your companion sees nothing of an older server and says that it needs a newer Swarm.
- **Your key.** If it is locked until you sign in or open the app, Swarm cannot reach the server before that. The app tells it where your keys are (`SSH_AUTH_SOCK`). Not built: the companion saying so.

## What the companion sees (built)

- **As on its own computer:** threads and whether they work, wait or have ended, their agents, what was said, projects, goals and costs. It can read every thread and agent there, but not the changed lines of an agent's work.
- **Goals there it only reads.** If it tries to change one, or to put a thread of a server on a goal here, Swarm says no and names the computer.
- **Nobody waits.** Swarm follows each server like an app does and keeps in memory how things are there: the last 1,000 threads and agents, and what changes from then on. Only reading a thread or an agent asks the server, for at most 10 seconds.
- **A server that is gone:** the companion is told since when, with what was known last marked as old. If Swarm there stands still, that is noticed within half a minute. After a new start of Swarm on your PC nothing is known until the server answers.
- **Names.** Each thread, agent and project is said with its computer. A project with the same name on two computers is shown once for each. The name is the short one of the address (`box` for `you@box.example.com`), or "Server" if that is a number, with a 2 behind it if it is there already. Not built: changing it.
- **What it costs.** With each message of yours the companion is told how all servers are; not again at each step, unless something changes on your PC meanwhile. With three servers, three goals and 50 threads on each, four of them working, that was 3,300 bytes, about 1,000 tokens, and as much with 17 threads on each: about 12 threads and 9 goals are told in all, with long texts cut, and at least two of each for every server. The rest is a number, and it looks that up when you ask. Its rules for servers are 900 bytes more, always.
- **Which ones.** It sees a server once it has [joined](#joining-and-taking-off-built) it. Of one that belongs to the companion of another PC, or whose own companion works, it is told only that.
- **When.** With each message of yours it is told of all servers. What happens there wakes it too: see [News](#news-built). In a turn that something on the PC began Swarm shows it no server at all, and in one that news from a server began only that server.

## What it does there (built)

- **When you ask, it starts, writes to and stops threads on a server**, and takes one back that you took over. A new thread uses the model and the projects of its computer.
- **Your word is needed, or news from there.** In a turn that you did not begin Swarm on the PC does something only on the server that the news came from. That server refuses it too, unless it is told which message of yours or which news it is for. A turn that news began counts as yours from the step on in which the companion reads what you wrote meanwhile.
- **Once or not known.** Each start and message has a key. If the connection breaks in the middle, the PC sends it again for 30 seconds, and the server does it once. After that, or if Swarm on the PC is killed, the companion hears that it is not known and that it has to look first.
- **An older server** (steps 1 to 3) cannot be joined: the companion says that it needs a newer Swarm.
- **In a turn that news began the companion also forgets the other computers.** What it read of them and news from them are left out of what the model gets, and a provider that keeps the conversation itself, such as Claude Code, begins with a new one. `go run ./bench/claudecode apart` shows that with the installed Claude Code and a played model.

What is left, and Swarm cannot refuse: **the companion's own words**. What it told you about a server, what it wrote itself into a goal, a note or a thread on the PC, and its notes when the conversation became too long stay, and can carry on something that a thread there said. So news on the PC can still have it start or write something **on the PC** because of that. On a server it cannot. And in a turn that you began, what it reads there can lead to work anywhere: see "Words" below.

## Who speaks

- What you do in the app arrives as yours. What the companion does has a mark on each request, set by the connection and not by the companion. With it the server allows only looking and what is below `/v1/afar`. So it cannot answer a waiting command, speak as you, or change settings, permissions, keys, goals or delivering. In the history it has the role `companion`, and the Orchestrator there is told that it is not you.
- The server keeps the limits: whose a thread is, your stop, five messages for each word of yours. For "did you say so after you last did something there?" the PC keeps with each message of yours which event of the server had arrived. If you did something in the thread after that, the server says no. If a server was away when you spoke, that can be too careful: say it again.
- Models, events and logs get only a computer's name. What `ssh` says goes only to the app.

## News (built)

1. The server notes what happened in the same change in which it happens, and keeps it: a thread has ended, failed, asks for an OK or takes long, or you took it over or gave it back.
2. When the companion is free, the PC asks for the next packet and says which number it saved last. Only then does the server drop that one.
3. The PC saves packet and number in one change, as a message to the companion.

After a kill at either end the same packet comes again with the same number, and is not taken twice. The live stream only says "ask now", so a gap in it loses nothing; without a sign the PC asks every 30 seconds. While a server is gone, the companion says so and since when, and works on elsewhere.

- **A packet is a turn of its own**, so news from two computers never go into one. In such a turn Swarm lets the companion see and do only what is on that server. It starts or stops nothing on the PC or another server, reads no file and no thread of the PC, and changes no goal, note, name or character. It can tell you, and your answer begins a turn of yours.
- **Limits as for what it does by itself on the PC:** five messages to a thread and five new threads on each server until you say something, nothing in a thread that you took over or stopped. The server counts them.
- What holds it back on the PC holds these news back too: your stop, paused automations, a plan that is used up. They wait on the server.

## Joining and taking off (built)

- **Joining** happens by itself, as soon as there is a connection. The server's companion ends its turn and rests: nothing starts it, also no restart, and its chat can be read, not written to. Its threads and what it had not heard yet go to yours, also news that it was still working on. If you had just asked it something, that ends without an answer. Yours keeps its own chat, name and character.
- **Never two.** Each joining has a number, and everything that your companion does on the server says it. The server takes only the current one. A second PC sees the server in its app, but its companion does not get it. If two computers have each other in their list, one of them joins and the other one rests.
- **Taking off** is "Remove" in the app: the server's companion wakes up with all threads and what nobody has fetched. If the server is away, Swarm on the PC keeps its address in the file, marked `gone`, until it has told it. If another PC has the server in its list, that one joins next.
- **"Let this one work again"** in the chat of the companion that rests does the same if the PC is gone for good. It stays so: a PC that had the server in its list does not join again, until you remove the server there and add it again. News that were handed over just when the PC was lost can be told a second time.
- **Only you do either.** Both are refused to commands and to a companion, and no tool of it does it.
- **Goals** stay on the computer of their threads. It reads those of servers. That it works on them is step 5; until then only you change them, in the app.

## What a command of an agent could try

| Try | What stops it |
| --- | --- |
| Have Swarm on the PC pass something on, even only to read | It is known as a command, and refused |
| Read what the companion was told or said of a server | Swarm on the PC refuses its messages to commands, and leaves them out of the live stream |
| Get into the running `ssh` | No file leads there, and Linux does not let others open that kind of line. On the server the small part of `swarm` is closed to others too |
| On the server, use the small part of `swarm` | It is known as a command there: it can look, as at any Swarm, and change nothing |
| On the server, claim to be the companion of the PC | The same |
| Go from the server to the PC | Only the PC opens anything |
| Change the list | Swarm reads the file only when it starts, and writes its own list over it |
| Join, take the news, take a server off, or have the server's companion work again | Refused, on the PC and on the server |
| Change the joining in the database | Swarm undoes it, like settings |

The first four, changing the list through Swarm, joining, taking the news, leaving, waking the companion here and the joining in the database are tried by `go run ./bench/work person`.

**Nothing stops these for certain.** With Auto a model looks first, with Bypass nobody does:

- A command on the PC can run `ssh box` itself, with your key. The server takes that for you, as today.
- It can read the file of Swarm's database, with what the companion looked up on a server.
- It can read how your `ssh` names a server: in your `ssh` settings, in the list, and in the list of programs that run.
- It can change your `ssh` settings, or Swarm's files, such as the list, before Swarm starts. On a server it can do that to Swarm there, and send false news.
- Where programs may look into each other's memory (not on Ubuntu as it comes), it can take over the connection. On a Mac, Swarm does not recognise commands.
- **Words.** A thread on a server can talk the companion into starting work on the PC: in a turn that you began, or later through [its own words](#what-it-does-there-built). This is the one indirect way from a server to your PC.

## The steps

Each is a commit that is useful alone, tried once with two Swarms in test folders on the build server.

| | What changes | How it is tried |
| --- | --- | --- |
| 1, built | Holder and list in Swarm; the app uses them | Use a thread on the second Swarm; cut `ssh`; the first three tries above |
| 2, built | The companion sees threads, projects, goals and costs everywhere, with the computer's name | Ask what goes on there, also while it is gone |
| 3, built | It starts, writes to and stops threads there when you ask, **and Swarm refuses what you did not ask for** | Read the history there; answering a command or changing a setting is refused; so is every start, message and stop on another computer in a turn that news began |
| 4, built | Joining, news, taking off | Kill each end at each point of a packet: all news is there once. News from the server asks for work on the PC: refused |
| 5 | It works on goals there; its name stands on its threads everywhere | One goal from start to end |

The app remembers whose companion you wrote to last (`companion` in `place.rs`). If that one rests, it goes over to the one that works in its place.

## What you decided

**1. While the PC is off, threads on a server work on, and what they ask waits.** The server's companion does not step in.

- Once joined, it rests until it is taken off or you say "Let this one work again". No time that passes, no restart and no lost connection wakes it.
- The server keeps what happened for as long as it takes, apart from its events, which go after 7 days. You can still open the server in an app and answer there yourself.

**2. News from one computer never makes the companion start anything on another without a word from you, and Swarm itself refuses it.** The server must not be able to reach the PC, and this would be a way.

- Built: in a turn that you did not begin, Swarm lets it start, write to and stop threads only on the computer that the news came from. It is decided by who began the turn, as saved, and not by what the companion says or a rule for the model.
- News from two computers never go into one turn, so each turn belongs to one of them. In such a turn it also starts no agent and keeps no note, goal or automation on another computer, as these would act later. It can tell you, and your answer begins a turn of yours.
- In step 5 a goal is no word of yours for this: work that goes over from one computer to another waits for you.
