# One companion for the whole Swarm

**Built are steps 1 and 2**: the connection, and that the companion sees the servers. All other parts are the design. "PC" is the computer you sit at, "server" any other in the app's list.
The companion lives in the Swarm on your PC and works from there on every server. If no Swarm runs on your PC, each server keeps its own, as today. Until step 4 that is so everywhere.

## The connection (built)

- **One holder, one list.** Swarm on the PC starts `ssh` and has the list of computers, in `~/.swarm/computers.json`. The app reaches servers through it, and gave its own list away once.
- **No Swarm on the PC:** the app starts the same `swarm` program only as holder (`swarm hold`), without agents or companion. It uses the same list, listens to that app alone, and ends with it. When Swarm starts, the app goes over to that, and back 5 seconds after it is gone.
- **No open door.** The way to a server was a socket file that any program of yours could use. Now `ssh` starts a small part of the `swarm` that is on the server already (`swarm link`, found by the link `~/.swarm/program`), and only the holder can speak to it.
- **Older versions.** To an older server the holder makes the socket file as before, only while an app is open; it signs in twice for that, so a key that has to be touched is touched twice. An older app keeps its own `ssh`. A newer app beside an older Swarm holds the connections itself, and says so if its own `swarm` program is too old for that. Your companion sees nothing of an older server and says that it needs a newer Swarm.
- **Your key.** If it is locked until you sign in or open the app, Swarm cannot reach the server before that. The app tells it where your keys are (`SSH_AUTH_SOCK`). Not built: the companion saying so.

## What the companion sees (built)

- **As on its own computer:** threads and whether they work, wait or have ended, their agents, what was said, projects, goals and costs. It can read every thread and agent there, but not the changed lines of an agent's work.
- **Only looking.** What it uses to ask a server passes on `GET` and nothing else, whoever uses it. If it tries to write, stop or put on a goal what is on a server, Swarm says no and names the computer.
- **Nobody waits.** Swarm follows each server like an app does and keeps in memory how things are there: the last 1,000 threads and agents, and what changes from then on. Only reading a thread or an agent asks the server, for at most 10 seconds.
- **A server that is gone:** the companion is told since when, with what was known last marked as old. If Swarm there stands still, that is noticed within half a minute. After a new start of Swarm on your PC nothing is known until the server answers.
- **Names.** Each thread, agent and project is said with its computer. A project with the same name on two computers is shown once for each. The name is the short one of the address (`box` for `you@box.example.com`), or "Server" if that is a number, with a 2 behind it if it is there already. Not built: changing it.
- **What it costs.** With each message of yours the companion is told how all servers are; not again at each step, unless something changes on your PC meanwhile. With three servers, three goals and 50 threads on each, four of them working, that was 3,300 bytes, about 1,000 tokens, and as much with 17 threads on each: about 12 threads and 9 goals are told in all, with long texts cut, and at least two of each for every server. The rest is a number, and it looks that up when you ask. Its rules for servers are 900 bytes more, always.
- **It learns of servers only when you write to it.** Nothing that happens there wakes it, and it says so instead of promising. In a turn that you did not begin, Swarm shows it no server at all, so what a thread there says does not lead to work on your PC in such a turn.

## Who speaks

- What you do in the app arrives as yours. What the companion does is marked, and for that the server allows only reading and the companion's own requests. So it cannot answer a waiting command or change settings, permissions or keys. In the history it has the role `companion`.
- The server keeps today's limits: whose a thread is, your stop, five messages. For "did you say so after you last did something there?" the PC sends which change on the server it had seen when you spoke. Anything of yours after that, and the server says no.
- Models, events and logs get only a computer's name. What `ssh` says goes only to the app.

## News

1. The server notes what happened in the same change in which it happens, and keeps it.
2. When the companion is free, the PC asks for the next packet and says which number it saved last. Only then does the server drop that one.
3. The PC saves packet and number in one change, as a message to the companion.

After a kill at either end the same packet comes again with the same number, and is not taken twice. The live stream only says "ask now", so a gap in it loses nothing. What the companion starts or writes has a key that is saved first, so sending it again does it once. While a server is gone, the companion says so and since when, and works on elsewhere.

## Joining and taking off

- **Joining** happens by itself. The server's companion ends its turn and rests. Its chat can be read, not written to. Its threads, its tasks and what it had not heard yet go to yours, which keeps its own chat, name and character.
- **Never two.** Each joining has a number, and the server takes only the current one. A second PC sees the server in its app, but its companion does not get it.
- **Taking off** is "Remove" in the app: the server's companion wakes up with all threads and what nobody has fetched. If the server is away, it is told later. If the PC is gone for good, "Let this one work again" in the old chat does the same.
- **Goals** stay on the computer of their threads. The companion works on all of them, but at first one goal cannot span two computers.

## What a command of an agent could try

| Try | What stops it |
| --- | --- |
| Have Swarm on the PC pass something on, even only to read | It is known as a command, and refused |
| Read what the companion was told or said of a server | Swarm on the PC refuses its messages to commands, and leaves them out of the live stream |
| Get into the running `ssh` | No file leads there, and Linux does not let others open that kind of line. On the server the small part of `swarm` is closed to others too |
| On the server, use the small part of `swarm` | It is known as a command there: it can look, as at any Swarm, and change nothing |
| On the server, claim to be the companion (step 3) | The same |
| Go from the server to the PC | Only the PC opens anything |
| Change the list | Swarm reads the file only when it starts, and writes its own list over it |
| Change the joining in the database (step 4) | Swarm undoes it, like settings today |

The first four and changing the list through Swarm are tried by `go run ./bench/work person`.

**Nothing stops these for certain.** With Auto a model looks first, with Bypass nobody does:

- A command on the PC can run `ssh box` itself, with your key. The server takes that for you, as today.
- It can read the file of Swarm's database, with what the companion looked up on a server.
- It can read how your `ssh` names a server: in your `ssh` settings, in the list, and in the list of programs that run.
- It can change your `ssh` settings, or Swarm's files, such as the list, before Swarm starts. On a server it can do that to Swarm there, and send false news.
- Where programs may look into each other's memory (not on Ubuntu as it comes), it can take over the connection. On a Mac, Swarm does not recognise commands.
- **Words.** A thread on a server can talk the companion into starting work on the PC. This is the one indirect way from a server to your PC. You decided that Swarm itself refuses this, see below. What is left: you say yes to something that a thread put to it.

## The steps

Each is a commit that is useful alone, tried once with two Swarms in test folders on the build server.

| | What changes | How it is tried |
| --- | --- | --- |
| 1, built | Holder and list in Swarm; the app uses them | Use a thread on the second Swarm; cut `ssh`; the first three tries above |
| 2, built | The companion sees threads, projects, goals and costs everywhere, with the computer's name | Ask what goes on there, also while it is gone |
| 3 | It starts, writes to and stops threads there when you ask, **and Swarm refuses what you did not ask for** | Read the history there; answering a command or changing a setting is refused; so is every start, message and stop on another computer in a turn that news began |
| 4 | Joining, news, taking off | Kill each end at each point of a packet: all news is there once. News from the server asks for work on the PC: refused |
| 5 | It works on goals there; its name stands on its threads everywhere | One goal from start to end |

The app remembers whose companion you wrote to last (`companion` in `place.rs`). From step 4 the Swarms say that themselves.

## What you decided

**1. While the PC is off, threads on a server work on, and what they ask waits.** The server's companion does not step in. For step 4:

- Once joined, it rests until it is taken off or you say "Let this one work again". No time that passes, no restart and no lost connection wakes it.
- The server keeps what happened for as long as it takes, apart from its events, which go after 7 days. You can still open the server in an app and answer there yourself.

**2. News from one computer never makes the companion start anything on another without a word from you, and Swarm itself refuses it.** The server must not be able to reach the PC, and this would be a way.

- From step 3, the first commit in which the companion can do anything on another computer: in a turn that you did not begin, Swarm lets it start, write to and stop threads only on the computer that the news came from. It is decided by who began the turn, as saved, and not by what the companion says or a rule for the model.
- For step 4: news from two computers never go into one turn, so each turn belongs to one of them. In such a turn it also starts no agent and keeps no note, goal or automation on another computer, as these would act later. It can tell you, and your answer begins a turn of yours.
- In step 5 a goal is no word of yours for this: work that goes over from one computer to another waits for you.
