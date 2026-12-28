# One companion for the whole Swarm

A design; nothing of it is built yet. "PC" is the computer you sit at, "server" any other in the app's list.
The companion lives in the Swarm on your PC and works from there on every server. If no Swarm runs on your PC, each server keeps its own, as today.

## The connection

- **One holder, one list.** Today the app starts `ssh` (`app/src/remote.rs`). That moves into Swarm on the PC, with the list of computers. The app hands its list over once, and reaches servers through that Swarm.
- **No Swarm on the PC:** the app starts the same `swarm` program only as holder, without agents or companion. It uses the same list, listens to that app alone, and ends with it.
- **No open door.** Today the way to a server is a socket file that any program of yours can use. Now `ssh` starts a small part of the `swarm` that is on the server already, and only the holder can speak to it.
- **Older versions.** To an older server the holder makes the socket file as today, only while an app is open. Its own companion goes on, and yours says that it needs a newer Swarm. An older app keeps its own `ssh`; a newer app beside an older Swarm starts the holder.
- **Your key.** If it is locked until you sign in or open the app, the companion cannot reach the server before that, and says so.

## Who speaks

- What you do in the app arrives as yours. What the companion does is marked, and for that the server allows only reading and the companion's own requests. So it cannot answer a waiting command or change settings, permissions or keys. In the history it has the role `companion`.
- The server keeps today's limits: whose a thread is, your stop, five messages. For "did you say so after you last did something there?" the PC sends which change on the server it had seen when you spoke. Anything of yours after that, and the server says no.
- Models, events and logs get only a computer's name: at first the short one (`box` for `you@box.example.com`), or "Server" if there is only a number. You can change it. What `ssh` says goes only to the app.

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
| Get into the running `ssh` | No file leads there, and Linux does not let others open that kind of line (tried) |
| On the server, use the small part of `swarm` or claim to be the companion | It is known as a command there, and refused |
| Go from the server to the PC | Only the PC opens anything |
| Change the list or the joining in the database | Swarm undoes it, like settings today |

**Nothing stops these for certain.** With Auto a model looks first, with Bypass nobody does:

- A command on the PC can run `ssh box` itself, with your key. The server takes that for you, as today.
- It can change your `ssh` settings, or Swarm's files while Swarm is off. On a server it can do that to Swarm there, and send false news.
- Where programs may look into each other's memory (not on Ubuntu as it comes), it can take over the connection. On a Mac, Swarm does not recognise commands.
- **Words.** A thread on a server can talk the companion into starting work on the PC. This is the one indirect way from a server to your PC. The companion's rules say that such words are no orders, but a model can be fooled: see question 2.

## The steps

Each is a commit that is useful alone, tried once with two Swarms in test folders on the build server.

| | What changes | How it is tried |
| --- | --- | --- |
| 1 | Holder and list in Swarm; the app uses them | Use a thread on the second Swarm; cut `ssh`; the first three tries above |
| 2 | The companion sees threads, projects, goals and costs everywhere, with the computer's name | Ask what goes on there, also while it is gone |
| 3 | It starts, writes to and stops threads there when you ask | Read the history there; answering a command or changing a setting is refused |
| 4 | Joining, news, taking off | Kill each end at each point of a packet: all news is there once |
| 5 | It works on goals there; its name stands on its threads everywhere | One goal from start to end |

"The companion is one chat", soon in dev, has the app remember whose companion you wrote to last (`companion` in `place.rs`). From step 4 the Swarms say that themselves.

## What only you can decide

1. **While your PC is off, nobody looks after threads on servers.** They work on, but what ends or asks waits for the PC. That follows from "it lives on the PC" and "never two". *Proposal: leave it so.* If the server's companion stepped in meanwhile, two could act on one thing.
2. **May news from one computer make the companion begin something on another without a word from you?** *Proposal: no, and Swarm itself refuses it.* Then you say "go on" when work moves between computers. That narrows the indirect way above, but does not close it: you can say yes to something that a thread put to it.
