# The app

Swarm in a window: Rust and [GPUI](https://gpui.rs). It is one client of the
[API](../docs/api.md) and keeps nothing itself but how it looks and where you were. If Swarm is
not running on this PC, the app [starts it](#swarm-on-this-pc), with few exceptions.

    cargo build --release
    go build -C .. -o app/target/release/swarm ./cmd/swarm
    ./target/release/swarm-app

`--try` opens a new, empty Swarm that is gone when the window closes, with a bar at the
bottom to begin again, fill it with a made-up busy day on two computers, and switch between the themes. It looks in your real home folder, or the one
given with `--home`. Agents that are started there do real work, in copies. Closing the window ends that
Swarm with its agents, and removes its folder from `swarm-try` in the temporary folder.

The panels beside the middle, threads and agents, each have a button in their head that folds
them away (also Ctrl B and Ctrl Alt B). Pull the edge of one to make it wider, and pull its
head to put it on the other side. The settings have five themes to choose from, and you can make your own.
Ctrl , opens the settings, Escape goes back. On a Mac it is Cmd instead of
Ctrl. How the window looks is the same for all computers.

**The bar of the window** is drawn by the desktop, as on X11. GNOME, the desktop of Ubuntu, draws none with Wayland, so there the app has its own, in the colors of the theme: pull it to move the window, click it twice to fill the screen and again to go back,
and its buttons minimize, maximize and close. The edges and corners make the window larger or smaller. The buttons are always at the right, also if GNOME is set to have them at the left.
With X11 the window has the logo as its icon. With Wayland the desktop takes the one of the program, which the installer puts there.

**The app is for talking to your companion.** It opens on its conversation, and goes there whenever nothing else is open: after the first start, and when the computer of the open thread was removed. Nobody begins a thread by hand here: the companion does, for what you ask, and so do automations, the [API](../docs/api.md) and the command line.
All threads stand [at the left](#the-left-side), also those from before, and can be opened, read and written in. If something is in the box when the app goes to the companion by itself, it stays there, a line says so, and Enter counts again after a second.

**The companion changes the look too**, such as after "make me a warm dark green theme", and you see it at once. For that theme, font and your own themes are kept by the Swarm whose companion you talk to, and every app that is connected to it shows the same: see [How the app looks](../docs/api.md#how-the-app-looks).
The first app hands over what it has, so an update changes nothing. Where the panels are and how wide stays in the app. While that Swarm is off or older, all works as before, and what you changed meanwhile goes there once it answers. A theme that only this app has is added to those that are there.
If there are more than the 20 that Swarm takes, the others stay in this app. If Swarm does not take a look, the settings say why.

**A theme of your own** comes from **New theme** in the settings, under "Look". It begins with the colors that are there now. It has a name of 1 to 24 letters and three colors, for the background, the text and what stands out: click one, or write it as `#2f6fe0`. Each change is seen at once, so there is nothing to save. The companion and other apps have it 2 seconds after the last one.
It stands beside the five. While it is on, **Change** and **Delete** are there too. After Delete, Graphite is on. There can be 20.
Everything else follows from the three colors. What could not be read on that background is made lighter or darker as far as needed, and so is a background on which neither white nor black is clear. The file keeps the colors as you chose them.

**Font** is as the theme has it, Lato or JetBrains Mono, with any theme. Commands and code are always in JetBrains Mono.

**In a narrow window** the middle keeps at least 420, on every page. A panel that you made wide first gives way, then the agents' side folds, and then the threads. With the usual widths that is below 960 and below 700, in a window that gets narrower up to 25 later.
Such a fold is never kept: when there is room again, all is as you had it.
Meanwhile the button of a folded panel, or its keys, open it over the middle, which stays as it is below. The same again, Escape, a click beside it, or opening something from it closes it. Below 512 even the strips leave less than 420.

**The first start** asks one thing on each page, and the companion asks it. All it says there is written in the app, so it needs no AI. Its steps are named at the top, **Back** goes one back, and at the end is the conversation with the companion.

- **Start** says what it does. **Skip for now**, here and on the next page, leads straight to the companion. There it says that it cannot answer yet, with the providers and with Auto or Bypass below.
- **Provider** has [the providers](#providers-and-models). Once one is connected it goes on by itself. A sign-in or a key that does not work says why, and the others stay there to be tried.
- **Companion** has the eighteen ready characters and the field for the name, as in the settings. Pip is chosen already, and until you write a name it has that of the character. The name is kept also if you change nothing. A look of your own needs an AI that sees pictures, so the page says that.
- **Projects** has the Git repositories in your home folder, last used first. Of the first eight, those used in the last 30 days are ticked. Another folder can be named. If there is none, you name one, start something new, or go on without.
- **Safety** is Auto or Bypass. If [the end is counted](../README.md#what-swarm-counts), that stands there above the button, and beside it the switch **Count that I finished this setup**. It is on at first, and what you choose stays, also if you close the app before the end. Later there is no setting for it.

Closed in the middle, it opens on the same page again. Only who begins with an empty Swarm sees it, and once: not with a server in the list, a project, a thread, or a companion that has a name, a character or was written to. `first_start` in `src/onboarding.rs` decides that.

**The companion** is the small picture above the threads, always, also while they are folded away. A **?** at it says that something waits for you, and a dot that it has news. Under the mouse are its name and one line that says how many of its threads work and how much waits for you, over all computers. That stands below the title of the page, and is gone after a click until the mouse comes back. A click
opens its conversation, which never ends and is not in the list of threads. While the conversation is open already, a click shows or hides [the threads](#the-left-side). A thread that it
began has a tag with its small face and its name at its top, and what it wrote there has its name too. It has the same model as all threads.

**A double click on its name**, above its conversation, makes that a field. Under the mouse the name lights up and says so, but not while it cannot be changed: its computer does not answer, its Swarm is too old, or it is the example. Enter keeps the new name, which can have 20 letters, and Escape or a click elsewhere leaves the old one. Nothing is no name: the field stays.
Swarm keeps the name, so every client has it, and the companion knows it: "you are Max now" does the same. The tag has this name on every computer that it works for; on one whose own companion works it has the name of that one. Until it has a name it is called Companion, and so it stays on a Swarm that is too old for this.

**Before anything was said** its page says what it can do, with three lines to begin with that fit your projects. A click only puts the line into the box, after what you wrote there, and Enter sends it. If nobody can think there yet, the page says so, with the providers to connect.

**It is one conversation.** The app keeps whose companion you last wrote to, and until you did it is the one of this PC. The picture, the key and voice mode all go to that one. If that one [rests](../docs/companion.md#joining-and-taking-off), because another one works in its place, they go to that one from then on. No connection that comes or goes changes it.
If its computer does not answer, its line under the mouse and its conversation say so, and what was said is there as far as this window had it open; no other companion takes its place. If nothing is known of it yet, it opens as soon as its computer answers.
If you remove that server from the list, it is the one of this PC again. The conversation of any other companion opens with **Its companion**, after a right click on the line of its computer at the bottom right. If it rests, a line in place of the box says who works there, with **Let this one work again**. Where no Swarm ever ran on this PC, it is the one of the first server in the list until you start one here. The first choice is `first_companion` in `src/companion.rs` alone.

In **3 threads working** in that line a thread counts if it or one of its agents works. Only those count that a companion began and that you did not take over, on all computers, each once. While it thinks itself, **Thinking** stands before that.

Pip shows how it is: he listens, thinks and speaks with it, works while something works, waves when something waits for you, is
glad for a moment when all has ended well, and has trouble if it failed or its Swarm does not answer. After 5 minutes in which nothing happens, or after a stop, he sleeps.

What waits for you is each command that needs your OK or your click, each thread with a question for you or that [waits for you in Chrome](#your-chrome), and each open goal that says so; a goal with such a command, question or wait in one of its threads counts once. While there is any, the line never says that nothing needs you or that all is done.
For a goal he waves for 5 minutes, and not while the companion works or answers you. After that he stands there awake, and the **?** stays.

The companion also begins by itself when one of its threads ends or needs something. If there is nothing to report, you see only that it worked. Otherwise what it says stands in its conversation,
and its picture has a dot until you have seen it. In voice mode with it, that is read aloud once nobody has spoken for 1.5 seconds and nothing is being thought about. After a stop it begins nothing by itself until you
write to it. If that or something else holds it back, the reason stands above its box. A risky command that waits in one of its threads can be allowed or refused from its conversation too.

**A command that waits for your OK** takes a click on **Allow** or **Don't allow** only once you had time to read it: when it has been in sight at that place, with its buttons, for 0.8 seconds. That is counted for each command by itself, and anew when it moves, when the window changes or comes to the front, and when it was out of sight, such as scrolled away, below a menu or behind another page. A click that comes sooner does nothing, and the command waits on. So the second click of a double click never answers the command that comes under the mouse.
With more than one computer, the one it runs on stands right at these buttons: beside them below the reason, or above them where the middle is narrow. A name that is too long loses its middle, and all of the address is under the mouse.

**Questions** stand above the box to write in: from which thread, what is asked, and two choices. With more than one computer, the one that asks stands right above the choices. A click on one is the answer, and the question is gone on every computer and in every window.
They are there in the thread that asks, and in the conversation of the companion, from all computers. In any other thread each is one line, and a click on it opens it there. Its computer is at the end of that line, or under the mouse where the middle is narrow. With more than one, the others are always lines above the one with its choices.
**What there is to look at** before you answer stands between the question and its choices, [as in an answer](#answers) but smaller: a picture as a picture, any other file as a card. One click opens it [at the right](#files-beside-a-chat) and answers nothing: the question stays, and you can answer beside the file. That also goes where the companion passed the question on, and for a question of another computer, which has its files.
With several files they scroll, and the choices stay below them. In a very small window all of the question scrolls too. A file that is not there any more or cannot be read says so on its card, and you can answer all the same.
A thread that asks has a **?** in the list and is never among the older ones.

The box says at its top what it does. In the thread that asks, what you write is the answer, until you click **Write a message instead**. Everywhere else it is a message, until you click **Answer in your own words**. The first letter decides: a question that comes while you write changes nothing.
If the question is over before you send your answer, your words stay and are a message from then on, never the answer to another question: the box says so, and why. Enter in the first second after that sends nothing, as you can still have meant the answer. If an answer does not arrive or comes too late, that is said with your words.
**After a message** the questions there are out of the way: each is one line, with "Waits for you" if somebody cannot go on without it, and a click opens it again. How many are open stands above them. An answer brings the next one with its choices, and so does a new question. In voice mode they stay as they are. This is kept until the app closes; then they are all shown again.
**A question that goes away without your answer** leaves a short line where it was: it was taken back and why, or the thread or the companion answered it and what. **OK** or your next message there puts the line away, and a day does too. While a computer does not answer, a line says how many questions are still open there.
The second click of a double click answers nothing, or it would be for the next question.

**A command for you** is one that an AI cannot run itself, because it needs you at a terminal, such as with `sudo` or for a sign-in. It is a block of its own, right above the questions and in the same places: from which thread, why, and all of the command. A long one scrolls. The computer it runs on stands beside the buttons, or right above them where the middle is narrow, and while it runs in the line that says so. A name that is too long loses its middle, and all of it is under the mouse. What nobody could see in it stands there in red, such as `<U+3164>`, `<tab>` or `·` for a space at the end of a line.

- **Run in a terminal** opens your own terminal program, and the command begins there at once. On a server the terminal goes there with `ssh -t`. Only this click does that: not the voice, a key, or what you write, which stays a message. A button that has been in sight in its place for less than 0.8 seconds takes no such click, as that was meant for what was there before.
- **The AI gets** what the terminal shows and how it ended, but not a password that you type at a hidden prompt. If you run a **Copy** yourself, it does not hear of that.
- **Don't run it** tells the AI so.
- **While it runs** the block says since when, and then how it ended, until you click **OK**, for 10 minutes at most. To end a command, close its terminal.
- **If no terminal opens**, or the command has not begun after 6 seconds, or 20 on a server, the block says so. You can try again, as a command runs only once. It also has a line with `run` to type in any terminal: with that the AI hears how it went. The same line is there if this PC has no terminal program.
- **Which terminal**: the one in `TERMINAL`, then that of `xdg-terminal-exec` if you have a list for it, that of your desktop (KDE, Xfce, GNOME, Cinnamon, MATE), `xdg-terminal-exec` without a list, `x-terminal-emulator`, and then the first common one that is there. If one does not start, the next one is tried. The list, and how each takes a command, is in `src/terminal.rs`.
- **Only on Linux**: elsewhere the app opens none, and says so. A computer with another system cannot run it for the AI at all, and one that does not answer has to come back first. The block says both.

**What next?** is the same block in a thread in which something is done, with two next steps. It waits for nobody and is counted nowhere. **Not now** puts it away, and so does any message there. Voice mode asks aloud in place of the block, from the same list, so what is answered in one is gone in the other.
Neither is ever the OK for a risky command, which stands above them in its own card. A server with an older Swarm says at the bottom right that it needs a newer one.

**What it looks like** you choose in the settings, under "Companion": one of eighteen, or your own with another body, colors, finish, eyes, headwear and hands. Its name is there too, and is not part of what it looks like: Enter keeps it, as after a double click. "Describe one" asks the companion for one.
Copy gives its text to share, and Paste puts on one that you got. The last ten are kept, to go back.

**What it learned by itself** is in the settings right under "Companion": what Swarm [concluded about you](../docs/companion.md#what-it-learns-by-itself) from what you wrote, what matters most first, each with when, on which computer and in which thread you wrote it. A click on the thread opens it.
**Correct** makes one a field, where Enter saves. If Swarm refuses the text, it says why and what you typed stays, also if something is learned meanwhile or you open another page. **Forget** takes one off for good. On and Off are above them, with what it has cost and why nothing is learned now, if so. While your old messages are still being read, it says up to when they are, and that a correction ends that.
**What you did** below them opens the diary: the newest first with dates, ten at first and twice as many with each click on **Show older ones**. The field above it finds entries by words, those with most of them first. Correct and Forget are as in the picture. It is closed each time you open the settings.
**The companion's notes on its work** below that opens in the same way what the companion [keeps of its own work](../docs/companion.md#what-it-keeps-of-its-own-work): what was decided, done, found, recommended and left open. Each says "noted by the companion", as you did not write it.
If you forget something in any of the three, all in them that is about the same goes too, which takes some seconds as a model judges it. The page says there how many notes and other lines that were. Off is also for these notes, which stands under the switch. With an older Swarm that does not keep them, this part is not there.
It is about the one companion that works, whatever computer you choose below. What you asked to remember is another part, "What Swarm knows about you", and is of each computer: if another one is chosen, the page says which one to choose there.

**Goals** are what you want to get done. The open ones stand above the conversation of the companion: where each stands, what waits for you, and its threads, which a click opens.
A click on the line above them, such as **1 open goal**, folds them to that line, which then says what waits for you, and another one unfolds them. They stay as you left them, also after a restart. Until you click it, they are folded while nothing waits for you.
The card shows all of the command, or of the call of a tool, and what nobody could see in it stands there in red, as in a command for you. Both buttons are always there in full. Where there is less room than the command and the reason need, these scroll above the buttons, **Scroll to read all** stands at the top of the card, and only one command is shown if two could not be read. A line says how many more wait.

The box to write in is always in sight. Where the window is too low for all of it, what waits above the box comes first and scrolls, and the goals are only their line, without **Hide**, until there is room again.
A long text stops after two lines. **More** shows all of it and what counts as done, and there you can change a goal, finish it, or open it again. **Add a goal** and **Done goals** are at the top. Without a goal nothing else is there. The goals are kept by Swarm, so every client has the same.
With servers, the goals of all computers are there, first those of this PC, each with its computer beside **More**. A goal stays on the computer of its threads, so for a new one the form asks where it will be worked on. While a server does not answer, its goals cannot be changed.

As soon as you write in a thread that the companion began, it is yours: a quiet line there says so, with **Give it back**. Both are also under **This thread** at the right, in sight however far you have scrolled, but not while that side is folded away. The tag with the name of the companion goes until you give the thread back. After you stopped a thread that it began, the line says
that the companion does nothing there until you say so. Why a turn of the companion failed stays in its conversation.

**Two keys work from any program** while the app runs, also when its window is hidden or on another workspace. The settings have both under "Keys from any program": **Change** takes the next key that you press, Escape leaves the old one, and **Off** gives it up.
A key needs Ctrl, Alt or Super with it, or is one of F1 to F24. If another program has it, the settings say so, and the app tries again whenever you come back to its window.

- **Ctrl Alt Space** brings the window to the front with the companion: in voice mode if somebody can hear and speak, and if not with its box. Pressed again it leaves voice mode, in whatever thread that is on.
  What is half written stays with the thread that it is for, and is there when you come back.
- **Ctrl Alt Enter** is for one request to the companion. Hold it, say what you want, and let go: that is sent. The window stays where it is, and the program that you work in keeps the keyboard. The answer is read aloud, and then it is over: nothing goes on listening.
  You can let go right after the last word, also if your microphone is late, as over a network: it stays on until that word is there.
  If the companion asks something, hold the key again and say your answer. If it asked with two choices, what you say within two minutes is the answer, by the same words as in [voice mode](#voice-mode), and Swarm does not say it back.

**One request** in detail:

- A small sign at the top of the monitor with the mouse shows that it listens, with the words, that it thinks, and what it says. If the companion asked something, the question stays there to be read, with its choices, and what is long is shortened. **Stop** there, or a short press of the key, ends it: the voice is silent at once, and if the companion still thinks, it is stopped. A click elsewhere on the sign opens the conversation.
  Who holds the key while something is said cuts that off, and the companion is told up to where you heard it.
- It is your own message, [spoken](../docs/api.md#messages-that-are-spoken) as in voice mode, so the companion answers in a few short sentences. If a command begins to wait for your OK meanwhile, wherever that is, the voice says so. Only a click allows it.
- If nobody can hear, a service fails or the message does not arrive, the sign says why, and what was heard is in the box of the companion. If nobody can speak, the sign has the answer to read. A click on it leads to what helps.
- The microphone in the box and what is read aloud end when you hold the key, and end a request when you use them. Voice mode in another thread pauses and then goes on. If it is on with the companion, it hears you already, and the key only cuts in.

**Where the keys work.** On Linux with X11 as above. With Wayland the app has no such keys: there the settings show a command, `swarm-app --request`, to bind to a key in the settings of your desktop. Nobody tells a command that a key was let go, so you press it once to begin and once more to send, and while the companion
thinks or speaks it ends that. `swarm-app --request stop` breaks off at any time. In place of the sign there are notifications of the desktop, because no window can stay without the keyboard there; that needs `gdbus`, which is part of GLib. The portal for shortcuts is not used: it was not in reach to try, and not every desktop has it or gives it to
a program that is not installed. The command works with X11 too. On other systems there is neither yet.

**How full the model is** stands at the top of an open thread, agent or companion, such as **300k of 1M**, with a bar if there is room. When the conversation is compacted, the model gets what was before in short, and you still see all of it.
Where Swarm does that itself, the line in the bar is the point from which it does. Claude Code compacts by itself and does not keep to one point, so its bar has no line, and under the mouse is what it named last, with the words that it can be earlier or later.
It is what the model counted at its last answer, and under the mouse is all that is known. What is not known is said: only the tokens if nobody knows how much it holds, **? of 1M** until the model has answered, such as after another one was chosen, and **Context not known** if it says nothing.
While it is compacted, **Compacting…** stands there. After that a line across the conversation, such as **Compacted by Claude at 390k tokens**, shows where that was, and stays.

## The left side

It is over all computers. Without a click and without the mouse it shows, from top to bottom:

- The companion, only as its icon.
- **Active today**, such as **2 of 9**: in 2 threads something works now, of the 9 in which something happened today. Agents that work without a thread count too. A right click has **Stop all**.
  Below it are how many agents work at this moment and what today cost, at list price. A click on that opens **Running now**.
- Each computer that does not answer.
- **What waits for you**: each command, each thread that waits for you in Chrome, each question, each open goal that waits for you, and each automation that needs you. A click opens it. It stays there however far all below it scrolls. With more than three, their number stands above them, and they scroll.
  A thread or an automation that has a line further down has its name there, and the line here says what it wants. A goal is there also if something in one of its threads waits, so there can be more lines than the companion counts, and also while its computer does not answer.
- **Automations**: one line each, with a clock, and when the next run comes, or **off** or **paused**. Those that need you come first, those that are off last. One that has ended is only on their page. If all are paused, that stands beside the word, with a button that lets them go on.
  A click opens the thread that it lives in, or their page while it has none yet. That thread is nowhere else at the left, also if the companion began it or you pinned it.
- **Waiting for**: what threads wait for outside Swarm, each with until when, or **rests** while Swarm does not look, and a line if the last look failed. Under the mouse is the address and when Swarm last looked. A click opens the thread, which also stands in its usual place.
- **Working now**: each thread in which something works, with how many of its agents do if it is more than one, and what it cost, and below it those agents: what each has to do, what it does now, and its cost once there is one. A click opens it. The agents of an automation are below that one.
  With more than 8 agents at work what they do is left out, and each thread shows its first 3, or 1 with more than 3 threads. At most 8 threads are there. **and 5 more** always says how many have no line, and leads to them.
- **Done today**: the last 4 things that agents finished today, and threads that did it without one, with how many there were and how many agents failed. **and 12 more** shows up to 60. No model writes any of that: they are the titles that are there. While all threads are shown it is not there, because they stand under **Today**.
- The pages, by their names: **Running now**, with each thread, what was done today, what it cost, **Stop all…**, and what comes next if nothing runs; then **Files**, **Archive**, **Automations**, **Usage** and **Settings**. Where the side is too narrow, their small pictures give way.

A part with nothing in it is not there. Text that is too long goes on in a second line, and ends in "…" if that is not enough. Under the mouse is all of it.

**How wide**: from 200 to a third of the window, and never more than 360. If the window gets smaller the side does too, and gets back the width that you gave it when there is room again. The agents' side goes to 520. What happens where there is no room for both is [above](#the-app), under a narrow window.

**A click on Active today**, or on the companion while its conversation is open, also shows all other threads below that, and another one hides them. It stays as you left it, also after a restart.

A thread is one line there: how it is, its title, and how long ago something happened in it. **?** says that it waits for you, **!** that it failed and **–** that you stopped it.
Under the mouse is who began it, its agents, its computer and what it cost.

**A right click on a line** opens a small menu with **Stop**, **Archive** and **Pin**, as far as they fit, and the name of what it is for. It is the same for every thread and agent: at the left, at the right, in **Running now**, in the archive and in a conversation. What is under the mouse there says so.
No button for that is in a line, and none comes up under the mouse: a click anywhere on a line only opens it, also when the lines have just moved. With several at work it says how many it stops. A click elsewhere only closes the menu, and so does Escape; any other key closes it too.
**Stop…** beside **This thread** and **Stop all…** at the top of **Running now** open the same menu, so one click there stops nothing either.

- **Pinned** are those that you pinned. The Swarm of the thread keeps the pin, also an older one, so every client that knows pins has it. While that Swarm does not answer, it cannot be changed.
- **Today** are those in which something happened today, or that have a question or work that cannot go in yet, or use your Chrome, the last changed first. If nothing stands above them, there is no heading.
- **Older** is one line that says how many others there are, however many. A click shows them until you hide them again or the app closes. The open one is there also without that.
  Of those that are not among the newest 1,000 threads and agents of a computer, the app only knows that they are there until you click. An older Swarm does not say so much: then they are neither counted nor shown.

All runs of an automation are in its thread, each with the time when it began, and what came of it. The page Automations shows how the last one went.

**Archive** shows the archived threads of all computers in the middle, last changed first: a click on one opens it, and **Unarchive** puts it back. That is also at the top of an archived thread while it is open. The second click of a double click on it does not take out the next one, which has just come up under the mouse.
**Archive** in the menu of a thread puts it there, and stops and deletes nothing. The thread is then not in the list, also if it is pinned, except while something in it works, waits for you, or has work that cannot go in yet.
When you write in it or to one of its agents, it is unarchived. The Swarm of the thread keeps it like a pin, as the setting `archived:<thread ID>`, so it cannot be changed while that Swarm does not answer.

**Folded away** the strip has the companion, how much waits for you, how many work, a **!** if a computer does not answer or automations are paused, files and settings. Under the mouse is what it is about.

## Swarm on this PC

When the app opens and Swarm is not running in its folder, it starts it, also if you have servers. If [`swarm autostart`](../docs/orchestrator.md) made a service for that folder and it is on, the app starts that one, so
that there are not two ways. If not, or if the service is for another folder, it starts `swarm daemon`, which goes on when the app closes. If it does not start, the app says why, with **Try again**.

It does **not** start it by itself

- **if you have a server, and Swarm never ran on this PC** (there is no `swarm.db` in the folder). Each server then has [a companion of its own](../docs/companion.md), and that of a Swarm here would take its place. **Start** beside **This PC** does it.
- **with `--server`**: these servers are reached without it.
- **if it ends while the app is open**, as you may have ended it. The app says that Swarm is not running on this PC, at the left, at the computers, and above the box while a server is not reached, each with **Start**. What is wrong with a server itself stands
  below that. A newer build of the app that takes over from an open one does not start it either.
- **while it is being updated**, by a release or by dev mode. The app says so and waits. Only if nobody has brought it back 15 seconds after it was gone for good, an app that was just opened starts it, and it puts right what the update left.

There are never two in one folder. Swarm has a lock on it as long as it lives, by which the app also sees that one is just starting or ending, and of several windows only one starts it at a time: `src/here.rs`. On a Mac a service is not started, as nothing keeps it running there: it is always `swarm daemon`.

## This PC and servers

All computers are shown together: one list of threads, one of agents, one of automations, and costs
over all. What is on a server has its name beside it, or in the list of threads under the mouse. A thread is talked to where it is. At the
bottom right are the computers, with what keeps one from being reached.

- **Add a server** asks for the name you give `ssh`. All of `~/.ssh/config` counts, and the app never
  sees a key or password. Because it cannot answer questions either, `ssh NAME` has to work in a
  terminal without any. Swarm has to run there, with its folder at `~/.swarm`.
- **Remove**, after a right click on a server, takes it out of this list. Nothing changes on the server.
- On which computer a thread works is up to the companion: tell it if you want one on a server.
- **Swarm on this PC holds the connections and the list of servers**, and the app reaches them through it: see [companion.md](../docs/companion.md). So they stay when the app closes, and another client
  sees the same list. If no Swarm [runs here](#swarm-on-this-pc), or an older one, the app starts the program `swarm` beside it only for that, and it ends with the app, also when that is killed. When Swarm here starts, ends or is
  updated, servers are away for a second or two, or for about 6 if it does not come back. Voice mode with a server is interrupted then.
- The servers that an older app kept go into that list once. They stay in `swarm-app.json` too, for the case that you go back to the older app.
- Each server has its own `ssh`, so one that is slow or lost holds up no other.
- When a connection is lost, the app says so and connects again by itself, after 1 second and then
  up to every 30. A network that is gone without a word is noticed after about 20 seconds. If the
  server refuses you, it only tries again when you say so. Until then what was there can be read, does
  not count as running, and nothing can be sent there.
- **Enter never does nothing.** What is in the box goes to the conversation on the screen, or a line in the box says why it was not sent, such as that the computer did not answer yet, and the words stay. The line is there until they are gone, also when the reason is over. Nothing is sent later by itself.
  If the app goes over to another companion while something is in the box, that line says so, and Enter counts again after a second: until then it could still mean the one before. If the open companion begins to rest, the words stand in place of the box, with a way to the one that works.
- **Stop** comes in the place of **Send** while something works and the box is empty. It takes a click once it has been in sight there for 0.8 seconds, so a double click on Send, or Enter and a click, sends once and stops nothing.
- Nothing is sent twice by itself. A message that got no answer is in the box again, or in the thread
  if it had arrived; sent again it arrives once. If something else is in the box by then, it stands above the box, with **Send it again**.
- If a provider needs a program there to sign in, the app shows the command for it. Starting with the computer is only for this PC.
- `--server NAME`, also more than once, shows these servers in place of those that the app knows, for
  this time only. With `--dir` alone they are those in the list of the Swarm in that folder.
- `~/.config/swarm-app.json` has whose companion you last wrote to, how the window looks, which first messages were read, and whether the first start still goes on (`companion_step`) and on which page (`step`), with the name from there until Swarm has it.

## Providers and models

The settings show every provider that Swarm knows on that computer, and each computer has its own. The first start leaves out those that
only hear and speak, because nothing can begin with them. All names, texts
and links come from the [API](../docs/api.md#connecting-a-provider): a provider that is new in Swarm needs nothing in the app, and no
name of one belongs into its code.

- **A key** is pasted into a field that shows only stars. Swarm asks the service first; if it says no, the reason is there, the field is
  empty, and an older key stays. The app keeps no key and never shows one again. **Change key** and **Remove** are beside it.
- **A page**: the browser opens, and the app waits on a free port of 127.0.0.1 for at most 15 minutes. It brings the answer to Swarm,
  also on a server, and neither shows nor keeps it. **Open the page again** and **Cancel** are there meanwhile.
- **Signed in, but it cannot be used yet** is a state of its own, with the reason, the button for what helps, and **Check again**.
- What a provider wants to be told while it is used, such as whose plan that is, stands below the box to write in when the model there is
  from it, and on the page Usage, with its link. After the first sign-in there is a message, once for each computer and provider:
  `swarm-app.json` keeps that it was read.
- The app asks again how the providers are when the settings open, every two seconds while none is ready, and for ten minutes after it sent
  somebody to a page or a program.
- **In use** marks the provider that new work goes to. Swarm says which one it is, and only the person changes it: each other one that
  is ready has **Use this one**, which stands out right after it was connected. It sets the recommended models of that provider for the companion and all threads, and for
  all agents, in place of those that were chosen by hand. While the one in use is not ready, the app says so and offers the others.
- What opens in the list of providers or models, and what goes wrong there, scrolls into view with its buttons.
- **Models**: there are [two](../docs/orchestrator.md#two-models) on each computer, each with how hard it thinks: **Companion and all threads**, and **All agents**. Every list changes one of these, wherever it is opened, and it counts for all of them, also for what is open. What is at work takes it at its next step. The list can be
  searched, also by maker or provider; Enter takes the first one. The provider of the chosen model comes first, then the one in use. Of each provider six are shown until you ask for all, and the
  chosen model is always in sight when the list opens. Prices
  are only there for providers with a key. If the provider of a chosen model is not ready any more, the settings say so.
- **The same list opens from the box to write in**, whose lower line says for whom the model is and which one it is: **Companion and all threads** with the companion or a thread, and **All agents** with an agent, also in a narrow box. It is for the computer that the words go to. Escape or a click
  outside closes the list, and what was typed is still there. At its top stand both models, the one that it changes is lit, and a line below says whose that is. A click on the other one shows the list for that.
  If the model cannot work now, its button says **Not ready**. With the companion or a thread the lower line also has the one of the agents while only that cannot, and a click there leads right to their list.
  If the person had the companion give the agents of one job [another model](../docs/companion.md#the-model-of-agents), the lower line has that one too, with the thread and with each of its agents, as **Only the agents of this job**. Its list still changes that of all agents, which ends the one of the job, and says so. If Swarm refuses a
  change, nothing is changed, and the reason stands above the box. In a narrow box the model has a line of its own.
- **Auto or Bypass** is the button on the right of the model, in red while Bypass is on. A click shows what [both](../docs/agents.md#commands) mean, for which computer, and how much waits for
  your OK and would run at once with Bypass; a click on one takes it. It is the same setting as in the settings: one for all threads and agents of the computer that the open thread is on.
  While that computer does not answer, it cannot be changed. If Swarm refuses it, the reason stands above the box.

## MCP servers

The settings have the [MCP servers](../docs/api.md#mcp-servers) of the chosen computer: programs there, or addresses, that give Swarm more tools.

- **Connect a server** asks for a name, a command or an address, and keys if it needs any: variables for a program, headers for an address. If Swarm refuses it, its words are at the form, and all that was typed stays there.
- **A value** shows only stars and goes with the form. Later the form has only the name of the key: an empty field leaves the value as it is, and another value replaces it. A value is one line.
- **A server that wants a sign-in** is added by its address without a key. Then it has the button **Sign in with the browser**: the page opens, the app says at which address it is, and after the person agreed there the server says that
  it works. That also goes for Swarm on a connected server, with the browser on this PC. Swarm stays signed in by itself; if that ends, the button is there again. **Sign in again** changes the account or what is allowed.
- Each server says how it is, with Swarm's own words if something is wrong. Then there is **Try again**, and **Enter a key** if the server wants one. **Show the tools** gives their names.
- **Turn off**, **Change** and **Remove** are beside its name. **Remove** asks once more.
- An older Swarm does not know this, and the app says so there.

## Answers

- **A link** is its name, underlined, and one click opens it in the browser. So is an address that stands alone, also one that begins with www., in code within a line, in what you or the companion
  wrote, in questions and in the small lines about what happened. Its address is shown under the mouse. Only http and https are opened, and www. as https: another link is only its name, with the address under the mouse.
  An address that was cut off with "…" is none.
- **A file from [the folder for files](../docs/files.md)** is shown where `![Logo ideas](site/logo-ideas.html)` stands alone in a line, with its path in that folder or all of its path, and `<` and `>` around one with spaces. A picture is seen as a picture, at most 420 wide and 300 high, with its name below.
  Any other is a card with its kind, its size and its name. One click opens it at the right, beside the conversation, also if another thread made it. So does a link to it, `[the plan](plans/shop.md)`, and its path is under the mouse. The Swarm of the conversation is asked for it, also on a server.
  A file that was not found, was deleted, is too large, or whose computer does not answer says so on its card, and one that changes is shown as it is now. A picture is read once it comes near to what is in sight, kept small, and freed a minute after it is far from that, or when something else is open.
- **A sound** from that folder, a WAV with 16 bits, one channel and at most 48 kHz, has a button on its card that plays and stops it right there, and how far it is. Starting one stops the other, none begins by itself, and Escape stops it too. So does opening something else.
  What reads aloud and the microphone in the box end when one is played, and the other way round. A WAV of another kind, a broken one, or a PC without sound says so on the card. Any other sound is a card as above. Voice mode [waits for it](#voice-mode).
- **A path that leads out of that folder**, `![Bakery page](/home/me/index.html)`, has a card too, with its name and all of its path. On this PC a click opens it as a link to it does, with the same rules, and if it is not there the card says so then.
  Nothing of it is looked up, read or shown before the click, and the card claims nothing: what an AI wrote must not become a way to look at private files. Where such a link leads nowhere, such as in a conversation on a server or for `../index.html`, the card only says that it is not in the folder for files.
  What is no file, such as `#top`, or names a computer that nobody knows, is only its name.
- **The card of a web page** has a small picture of it above the name: what the top of the page looks like in a window of 1000 x 625, with what lies beside it. The Chrome of this PC [draws it](#a-web-page-in-the-window) once the card is in sight, one page at a time, and ends before the picture is shown.
  It waits until the page is loaded, for 6 seconds at most, and 1.5 more for what comes late or moves. While there is only one color it looks again, 4 times in all, and after 20 seconds it gives up.
  The pictures are kept in `~/.cache/swarm-app/pages`, 30 MB of them, and those that nobody saw for longest go first. A page is drawn anew only if it or a file that it asked for has changed, once nothing of it changed for 5 seconds; until then the old picture stays.
  Before there is one, without a Chrome, or if a page hangs, breaks or stays empty, the card is there without it, and a click opens the page as always. What failed is tried again only after a change of the page or a new start of the app.
- **The full path of a file** on this PC, from / or ~/ on, is a link too, also as `code` or behind a name, `[the page](/home/me/index.html)`. A click opens it as [the page Files](#files) does, which never runs it, and what came of that is shown under the mouse. A path with a space
  in it has to be all of a piece of code. Folders, links and files that are not there are only text, and so are all paths in a conversation on a server. One in the folder for files opens at the right instead, as above, and with a name before it, `[the plan](/…/plans/shop.md)`, also from a server. Whether a file is there is looked up again after 5 seconds, when the conversation changes.
- **A file on another computer** is shown in the same way in the conversation with the companion of this PC, where it writes `![Logo ideas](swarm://box/site/logo-ideas.html)`. The Swarm of that computer is asked for it. A click opens it at the right, which says on which computer it is. A link in a sentence and a file at a question that the companion asks itself work the same.
  Written by anybody else, such as in a thread, it leads nowhere: `naming` in `src/leads.rs` has the computers only while a text of the companion is made. [What the name is](../docs/api.md#files-on-another-computer).
- **A table** can have lines at its sides or not. Its text wraps where there is little room, and where not even the words fit beside each
  other, each row is a list with the heads of the columns beside the cells.
- **A block** of code or of a command, between two lines of ``` or ~~~, has a frame. At its top is what stands after the first line of signs, such as the language or the file, and **Copy**, always in sight, which copies only what is in the block.
- **Changes** are a block that begins with ```diff, also with a file after it: added lines have one color and removed ones another, and the signs stay.
- **A note** is a quote that begins with `> [!NOTE]`, `[!TIP]` or `[!IMPORTANT]`, and with `[!WARNING]` or `[!CAUTION]` it warns. It has a line at its side and can have all the others in it.
- **A quote** is any other line that begins with `>`, with all such lines below it, also empty ones and quotes in it. It has a line at its side and can have all the others in it too. What is selected of it is copied with its signs, once that is more than one line, and nobody hears them.
- **A checklist** is a list with `- [ ]` and `- [x]`. Its boxes only show how it is.
- All of them are common Markdown, so an older app shows them as text. What the models are told of them is `internal/core/blocks.go`, one text for the companion, Orchestrators and agents.
- **The card of a file** is `Attached` in `src/attached.rs`. It takes the Swarm that has the file, so it can stand anywhere in the app, such as at a question.
- **A new kind of block** is a variant of `Block` in `src/written.rs`, shown in `prose` in `src/kit.rs` with `frame` from `src/block.rs`, which takes its name and its buttons. `src/aloud.rs` says what of it is heard. Then it gets its line in `internal/core/blocks.go`.
- While an answer is being written, half a link, half a table or half a block looks like a whole one already. That link opens once all of its address is there, and a file comes once its line is whole.
- In a block of code nothing of this counts, and in code within a line only addresses and paths.
- **No line begins with a mark** that belongs to the word before it, such as ? or a closing bracket or quote, also if that word is bold, code or a link, and none ends with an opening one. That is so for every text that wraps in the app,
  because it is in `patches`: `Marks` in `line_wrapper.rs` of GPUI, which took such a mark for a word of its own. Only where not even one word fits, or for a long row of nothing but marks, a line can still begin with one.
- **Hebrew, Arabic** and what else is read from the right begins at the right, line by line, in answers, in what you write and in the box. The first letter of a line decides, but a name or two in English before it do not. Code and addresses stay from left to right, and so does a block of code.
  In such a line the arrow keys go to the side that they point to. The columns of a table are still in the order from left to right.
- **Copy** at an answer comes under the mouse, but not over a block, which has its own. It gives the answer as it was written, with all its signs. What is selected with the mouse is copied as it is shown, a table with its lines, and a block without its frame and name.
- **A click on selected text**, left or right, opens a small menu at the mouse with **Copy**, and the text stays selected. A right click elsewhere offers what is there: **Copy message**, **Copy code**,
  **Copy link address**, or **Copy path** for a file, and **Select all**. It is the same in what you wrote and in a file. A click elsewhere, the wheel or any key closes it, and Escape does nothing else then. A left click on a link opens the link, also if it is selected.

## Long threads

A thread, an agent or the companion opens with its newest messages, about 200. The ones before them come, about 200 at a time, when you scroll to within two windows of the first one that is there, and what you read stays where it is.
As long as there are older ones, the top says so. In a thread that you took over in one of those, the line with **Give it back** is there too. An older Swarm can do all this as well: its messages have numbers without a gap.

- The first ones that are there never begin between a command and its answer, and with the companion never inside a turn, or something that was not for you would be shown.
- The last ones of the companion stay in memory while something else is open.

## Speaking and hearing

- **The microphone** beside **Send** begins to listen with a click. Another click or Escape ends it, and the last words still come. They appear
  in the box at the cursor while you speak, paler while they are only a guess, and what was typed stays. A line at the top of the box
  says that it listens, with bars for how loud it is. Nothing is sent by itself. Sending, or leaving the threads, ends it too.
- **Read aloud** is below each finished answer, and stops it as well. Only one thing is read at a time. Blocks of code, changes and what is shown as a table are left out, of a file that is shown its name is said, notes and points are said without their signs,
  of a link only the name is said, of a bare address the site, and of a path in code the file.
- The Swarm of the open thread does both if it can, else another connected one that can. The next one is only asked when nobody is connected or chosen there, or it
  does not answer, and not when a limit was reached or something else went wrong.
- If nobody can do it yet, a click says what to do, with a button that leads to the part **Voice** of the settings. There is who hears, who
  speaks, with which voice, a button to try each, and one to connect a provider that could. Each computer has its own.
- The button says **Connect** only if something is to be connected. If a provider is connected and does not work, such as without credit, it says **Settings**.
- What a provider keeps of the sound and the words is up to that provider. What is known about it stands in its line in the list of providers, before anybody connects it.
- What they cost is the line **Voice** on the page Usage.
- The app keeps no sound and writes neither sound nor words into a log. On Linux it loads `libasound.so.2` only when somebody wants to speak or
  hear, so it needs no package to build, and starts on a computer without sound. On other systems it says that it cannot use sound yet:
  that needs a file beside `src/sound_linux.rs`.
- Which providers there are comes from the [API](../docs/api.md#hearing-and-speaking), as with models.

## Voice mode

The waves beside the microphone turn it on in a thread of the Orchestrator: talk with it without typing or clicking. It stays on in that thread until
you leave it, with Escape while nothing is read aloud. It can only be on in one thread; turning it on in another one ends it in the first.

- **The words are the picture.** The talk is in the middle in place of the thread and the box. Yours appear while you say them, the part that is still a guess paler. Swarm's
  answer stands there pale and lights up word by word as you hear it, at most 4 lines at once. What was said before is in one line on top. Below runs the sound of the whole talk,
  yours blue and Swarm's warm. Many services only make words final when the turn is over, so until then all of yours can be pale. After Escape the thread is there with all of it.
- **What is lit is heard.** The app asks ALSA how much sound still waits in the loudspeaker, and [`/v1/speak`](../docs/api.md#hearing-and-speaking) says with which sound a piece of the
  text begins. Within a piece the letters share the time in which there is a sound. The rest of a piece that has begun is read from Swarm at once, because its length is needed; the next one
  waits until 4 seconds are left. While the length is not known, and with an older Swarm, the app guesses 11 letters a second.
- **What is not said** is not among the words: for code, tables and links a small line says that there is more in the thread. A command that waits, with its buttons, and
  what is wrong are above the words.
- **[Sounds](#answers) that an answer shows** stand above the words with their buttons, until you have said three other things. While one plays, voice mode pauses with the microphone off, and goes on by itself afterwards.
  The microphone comes back as much later as it is late, or 1.5 seconds if that is not known, and 0.5 more for the room and what still waits in the loudspeaker, so that nothing of the sound is taken for your words. Space goes on at once: it stops the sound, with the same wait for the microphone.
- **Begin to type**, and the box is back at once with what was heard. Enter sends it, and the words return. They do too when the box is empty again.
- It draws about 30 times a second while something moves, and not at all in silence or in a hidden window. The rest of the window is not built again for that.
- It goes round by itself. At the bottom it says whose turn it is: **Listening**, **Thinking**, **Speaking** or **Paused**. While the box is there, that is in a line at its top.
- **A pause sends** what you said, if you seem to have finished: 0.2 seconds after your last voice the app [judges that](#whether-somebody-has-finished) from the sound and the words, and asks for the final
  words. When they are there it is sent, about half a second after your last sound, and later with a Swarm or a service that is far away. If you do not seem to have finished, such as after "because", it waits
  until 4 seconds after your last voice, and judges each new pause anew. If nobody can judge it, 2 seconds. Noise that is no voice does not count. With a voice that never pauses it is 4 seconds after the
  last new word. If the final words do not come within 2.5 seconds, the guess is sent. If you change the words in the box, they wait for Enter. Nothing is sent when nothing was said.
- **The answer is read** while it is written, from its first finished sentence on, with the same things left out as with **Read aloud**. So is what the Orchestrator writes
  by itself when agents end. If a command in the thread waits for your OK, the voice says that and in which task, and if the companion or the thread itself waits with a tool of an MCP server, that something waits. Only a click allows it.
- **A [question](../docs/api.md#questions) that is with you** is asked aloud, in whatever thread voice mode is on, and of all connected computers: "Shop asks: Which bank? The one you have, or A new one?" It waits until nobody has spoken for a moment and nothing is read or
  about to be, or until something has been thought about for 10 seconds. Each is asked once, and again only if a noise cut it off or it could not be said. The next one waits 30 seconds for your answer, or 10 after an offer. One that is answered elsewhere is not asked any more.
  - **Say a choice** or its number, such as "a new one" or "the second". It is said back, and goes to the one who asked if you do not object: "no, the first".
  - **In your own words** too. Then Swarm asks whether that is your answer, and after a "yes" exactly your words go there. After a "no", or something else, they are a message to the thread as always, and the question stays open. So is a question of yours, if who hears writes a question mark, at once.
  - No model decides about this, but the rules in `src/asked.rs`. "Yes", "no" and numbers are known in English and German, and a few in other languages.
  - Once you talk about something else, a choice in its own words still counts, after a "yes". An answer never allows a risky command.
  - If there is something to look at, the voice says its name before the choices: "There is a file to look at: ideas.html." You see it at the question, in the text of the thread or of the companion.
  - Of a [command for you](../docs/api.md#commands-for-the-person) the voice only says once that it waits for your click. Nothing that you say then runs or refuses it. The same goes for a request with the key.
- **It gets ready early**, because a Swarm on another computer is some tenths of a second away for each way. While you speak, a connection for the message is opened, and
  once that is sent, `/v1/speak`. That costs nothing without a text. If no answer comes it is closed, after a minute too, and if it broke nobody hears of it: the first
  sentence opens another one. The loudspeaker begins with the first 0.08 seconds of sound.
- **You can go on** as long as nothing of the answer was heard: the microphone stays on while Swarm thinks. With your next word nothing is said, what the model does is stopped, your words are
  there again, and what follows them goes as the next message, which the model [reads as one](../docs/api.md#messages-that-are-spoken) with the one before. An agent that it had started
  goes on, and it knows of it. If you speak just before the answer begins, that waits up to 1.2 seconds for your words. A fan or a keyboard holds no answer back. What you said before the first sound still counts for 2 seconds after it.
  After 5 minutes of thinking without a word the microphone goes off, and Space turns it on.
- **To interrupt**, just speak: then it is your turn. The microphone stays on while Swarm speaks, and its own voice is taken out of it. At the first sign of a voice Swarm becomes 10 decibels softer, and at a clear one silent. If the voice goes on for 0.65 seconds
  and is louder than Swarm's own ever was in the microphone, or if a word is heard, also a single "yes" or "okay", Swarm stops for good: the rest of the answer is not read, and your words are the next message, however late they come. If no words come it stays quiet and listens, and Space has the rest read.
  After "uh-huh", "mm-hm", a cough or a short noise it goes on from the last comma, and never twice from the same place. Until it knows which it is, it stays quiet as long as your words usually took in this talk: 2 to 4 seconds after the voice.
  The bars show your voice in your color meanwhile. With headphones, where nothing of Swarm gets into the microphone, it is silent at the first sign.
- **If its loudspeaker is much louder than you**, or so loud that the microphone cannot take it, it cannot tell surely who speaks. Then it goes on speaking rather than answer itself. If it was silent for nothing three times in one talk, or heard words three times of which it cannot tell whose they are, it does not
  listen any more while it speaks, until voice mode is left: 2 seconds after the first sound the microphone is off, and what it says at the bottom changes to Space. A noise that was clearly louder than Swarm does not count for that, and neither does what happens before the echo was known for the first time, for at most 6 seconds of Swarm's voice.
- **If your words are lost** because of that while a question is read, Swarm says so once when it has ended: "I did not hear you while I spoke. What is your answer to Shop?" For this the microphone stays on during a question, but no word counts then, and who hears words gets silence.
  An answer that was said back waits for that too, because you may have said no. After anything else it says only the first sentence, and not again until it heard you. If the sound does not say that somebody spoke, it says nothing.
- **Space** while the box is empty, Escape, and a click on what it says at the bottom always interrupt at once. The rest of that answer is not read, and the model is told with your next message up to where you heard it. If the microphone is late, Swarm's last words can still come out of it
  afterwards. Without a voice of yours since it began to speak no word counts, however late, and for some seconds after a voice of yours those that it said last do not.
- **30 seconds of silence** change nothing, also while Swarm speaks. After 5 minutes with the microphone on and without a word it pauses, says so, and Space goes on. What came meanwhile is read first.
- **When a service fails** it pauses and says why. What was heard is still there: Enter sends it, and a click on "Paused" listens on. An answer that was not read to its end is in the thread.
- **Something else can be looked at** meanwhile. A line at the bottom of the window says where voice mode is on, whose turn it is and what it hears, and a click leads back. The
  thread has the waves in the list too. **Read aloud** and the microphone elsewhere make it pause. So does one request to the companion with a key, and after that it goes on by itself.
- It uses the model of the thread and how hard that thinks as they are. The model knows that a message was spoken from a [mark](../docs/api.md#messages-that-are-spoken); one that is typed has none.

### Whether somebody has finished

`src/finished` says how sure it is that the person has finished speaking, and whether a sound is a voice. Voice mode sends by the first, and finds pauses with the second, which also lets somebody speak who begins just before an answer. It runs in the
app, on the processor and without a network, and nothing has to be installed.

- **To ask**: keep one `Finished::new(tell)`. When a pause has lasted 0.2 seconds, call `ask(n, turn, words)` once, with all sound of the turn at 16 kHz and the words
  so far. `tell` gets an `Answer` with that `n` on the thread of `Finished`: `sure` is from 0 to 1. If the person went on meanwhile, ask again at the next pause and
  ignore the old `n`. It can be wrong both ways, so below 0.5 wait longer, but not without end.
- **The sound** goes to [Smart Turn v3.2](https://github.com/pipecat-ai/smart-turn), run by [rten](https://github.com/robertknight/rten), which is only Rust. Another model
  takes its place with the trait `Listens` and `Finished::with`.
- **The words** (`words.rs`) know English and German endings that leave a sentence open, such as "why don't you", "because" and "um". In other languages they say next to nothing, and the
  sound decides. A new language is one more list there.
- **A voice or a noise**: `Voiced::hear` takes the next sound at 16 kHz and gives a number for every 16 milliseconds; from `VOICE` on it is a voice. That is
  [Earshot](https://github.com/pykeio/earshot). A cough, and a noise as loud as the voice, still pass for one.
- It makes the app 12 MB larger, 9 of them the model. `swarm-app --licenses` shows the licenses.
- `go run ./bench/finished` counts both kinds of errors, compares the voice detection with loudness, and takes the time. **Its speech is made by a computer voice**, so
  it says less than a real microphone does. `bench/finished/clips.tsv` has every clip.

## Automations

The page says for each one what starts it, when it runs next and how the last run went. By the
clock it shows the next time. One that starts after work went into a project says which project
that is, and where it works if that is somewhere else. Instead of a time it shows

- **Waits for new work** while nothing is due. It is on, and has not ended.
- **Next** with a time once work went in, and how many pieces wait. The time moves when more goes in.
- **Held up** when the run cannot begin, such as after the last run of the day, and why. The work is kept.

New ones are made by asking the companion, which has a thread make them, or by asking in a thread. If it was the companion, the page says so:
**Made through** it for you, when, and from which words of yours. A click on the automation shows long ones in full. The thread has a line that says the same.
It is so with the last change that was made through the companion, too.

**What a thread waits for** outside Swarm, such as a page that changes, is on the same page and comes first. It says what that is, its address, until when, when Swarm last looked, and why that failed if it did. A click shows all of the address.
**Stop waiting** ends it at once, and the thread is told but does not go on. While all automations are paused, or after you stopped the thread and until you write there, Swarm does not look, and the page and the left side say that it rests.

## Your Chrome

A thread can ask to use the Chrome on your PC, with a plugin there. **The app allows nothing**: you do that in a window of the plugin, for that one thread and its agents.
In such a thread, and in its agents, one line stands above the box, with all of it under the mouse:

- **Asks for your Chrome**, and why, with **Answer in Chrome**. **Don't allow** takes the request away here too. While no Chrome is connected to the computer of the thread, **No Chrome is connected · Set up** is there instead, and leads to the settings. The request stays, and comes up in Chrome as soon as one is connected.
- **Uses your Chrome**, since when and what it does there, with the site at most. **End** ends it.
- **A step in your Chrome waits for your OK**: with [Auto](#your-chrome-auto-or-bypass) that one step pays, deletes for good, goes to other people, or gives or takes access or keys. You answer it in Chrome, or **End** all of it here.

In the list, one that asks or waits has the sign of a command that waits for you, and one that uses it a small window. Swarm counts the first two as waiting, so the line of the companion does too. While a computer does not answer, nothing of this is shown for it.

**Your Chrome** in the settings is about this PC, whatever computer is chosen below. It says for each computer that answers which Chromes are connected to it, asked every 3 seconds while the settings are open.
That can also be the Chrome of another PC that uses the same server.

<a id="your-chrome-auto-or-bypass"></a>
Beside each connected Chrome stands whether **Auto** or **Bypass** is on for the steps there, Bypass in red, and below what that means:

- **Auto**: everything just happens, and only paying, deleting for good, publishing or sending to others, and giving or taking access or keys ask.
- **Bypass**: no step asks.

With both, each thread still asks once before it may use your Chrome, and passwords, cards and codes stay yours. It is not the setting for [commands](../docs/agents.md#commands): each of the two can be on Bypass without the other.
The app only shows it, as a command of an agent could do whatever the app can. You change it in the window of the plugin, which opens from the Swarm icon beside Chrome's address bar. From an older plugin or Swarm the app does not know it, and says nothing about it.

**Add to Chrome** runs the program `swarm` beside the app with `chrome --json` and the folder of the Swarm on this PC that the app was started for, copies the address `chrome://extensions` and opens Chrome with an empty tab. Then it shows the three steps that are left to you, each with a small picture of what to look for:
paste the address, turn on "Developer mode", and drag the folder onto the page. **Show the folder** opens the file manager with it chosen. Once a Chrome connects, the steps go and it says so. [Installing](../docs/chrome-plugin.md#installing) has more.
A `swarm` that is too old, or what went wrong, is said there. With `--try` nothing can be added.
A server with an older Swarm is left out, and nothing in its threads is about Chrome.

## Files

**Files**, at the bottom left above Archive, has what agents and chats [made to last](../docs/files.md), of all computers together, last changed first. Each file has its folder, size, tags, when it changed and by whom, and on a server the name of that.
Changes show by themselves. Nothing can be changed, deleted or restored here: that is done in the folder, with any program.

- **To find one**, type parts of its name or folder, or click tags, there or in a row: a file has to have all of them. **Deleted ones too** also shows files that were deleted. The app reads the list to its end, however long it is, once the page was opened for the first time, and draws 200 until you ask for more.
- **A click opens the file** with the program that this PC has for that kind. This page shows no content itself, and below the file it says which program it was, or why none.
  - On this PC that is the file itself, so what you change and save there is the next version.
  - From a server it is a copy, named such as "plan (copy from box).md".
- **The versions** open with the button at the right: when each one came up, its size and who made it. **By** is certain. **Perhaps** is only that an agent had a command running that names the folder, and **Not known by whom** means that Swarm does not know. The same goes for a deletion. What an agent does in one turn is [one version](../docs/files.md#one-turn-is-one-version), which changes here while it works. If it replaced states that can have been yours, a line says that they are kept.
- **Open old version** gives a copy named such as "plan (old version 3 of 5).md", and the page says that it is not the file as it is now. A click on a deleted file shows its versions.
- **Copies can only be read**, so nobody edits one by mistake. They are in `~/.cache/swarm-app/opened`, where only you can look. Those older than a week go when the next one is made.
- **The folder** on this PC opens at the top of the page, and that of a file among its versions. For a server the path is there, to copy.
- A computer that does not answer, a Swarm too old for files, and what Swarm says is `wrong`, such as a full disk, each have a line above the list. What was read before stays, and files of this PC still open. That something is `wrong` is asked every 5 seconds while the page is open, because no event tells it.

**Opening never runs a file.** The app does not ask the system to "open" one, because a desktop can run a script, a `.desktop` file or a program for Windows then. `src/opening.rs` decides what a file is and starts the program for that:

- Known kinds go by the end of the name: pages, PDF, pictures, sound, video, documents without macros and archives.
- Everything else that is text goes to the program for plain text, so scripts and `.desktop` files too.
- What is neither is not opened, and the page says so. Links are not followed.
- On Linux the program is the one in `mimeapps.list` and `mimeinfo.cache`. One that needs a terminal is passed over. A snap that may not read hidden folders gets a copy in its own folder, `~/snap/NAME/common/swarm-opened`. On a Mac it is `open`, with `-t` for text.
- A page opens in your browser, as any page on your disk does: its scripts run there, and it can reach the network. What a page or a copy needs from beside it, such as a picture, is not there in a copy.

## Files beside a chat

What was made in the open thread, task or conversation with the companion stands at the right, above its agents, last changed first. A thread has the files of its tasks too. New ones come by themselves.
**perhaps** means that it is not certain that a file was made there. While the panel is folded, its strip says how many files there are.

**A click opens a file** in that panel, in place of the list. Chat and file stay side by side, and each thread keeps its own open file until the app ends or you open another one of that computer.
A question can have files of another computer. They open here too, beside the conversation that you are in, and the line below the name says on which computer they are.

- **Back:** "‹ Agents" leads to the agents and files, and says how many work. **Close** and Escape close the file, and the button in the head folds it away.
- **Width:** pull the edge, and fold the threads for more. The chat keeps at least 420. Where that leaves less than 420 for the file, the threads are folded away meanwhile; open them, and the file folds instead.
  Where not even 320 are left, below a window of 786, the file folds meanwhile and opens over the chat, as [the panels do](#the-app).
- **What it shows:** pictures (PNG, JPEG, GIF, WebP, BMP, TIFF, ICO, SVG), Markdown laid out, and all other text as it is, which can be selected and copied. Of a picture that moves it is the first one. In Markdown, pictures are only links.
- **What it does not show** it says, with a button for the program that the page Files would take: other kinds, Markdown over 150 KB, other text over 300 KB, an SVG over 3 MB and pictures over 40 MB. An SVG that needs other files or does not say its size is not drawn either.
- **A web page** is there [as it really looks](#a-web-page-in-the-window), and can be used. **Open in the browser** stays above it, also if this PC has no Chrome to draw it.
  - It gets the files in its own folder and below, such as `style.css`, and no others. A page that is in no folder can so get all files. One over 40 MB counts as not there.
  - When the page or a file that it asked for changes, all of that is read first and then drawn anew, and it stays where it was scrolled to. What was typed into it is gone then. If the new state does not arrive, the old one stays, and a line says so.
  - With an older version, what it uses from beside it is as it is now, and the frame above says that.
  - Escape closes a list or a question of the page first, and then the file. The other keys of the app, such as Ctrl B, never reach the page.
  - Its Chrome runs only while the page is in sight: it ends when the file is closed or folded away, and with another version, file, thread or page of the app. If it only folded because the window got too narrow, it goes on, so what was typed into it stays.
- **A video** plays there, with sound. A click on it or Space starts and stops it, and the line below it winds. It never begins by itself.
  - **Kinds:** what the Chrome of this PC knows. MP4 and MOV with H.264 and AAC, WebM, and MKV with the same in it played. H.265 depends on Chrome and the graphics card; without it only the sound plays. AVI does not play, and of a video with AC-3 only the picture does. The place says each of these in words, and **Open with a program** stays above it.
  - **Size:** it is read from Swarm in pieces of 1 MB while it plays, so it can be as large as it wants, and nothing of it is kept on the disk.
  - **On a server** it plays well if the connection carries more than the video needs. If not, it stops now and then to load. If a piece does not arrive, the place says why, with **Try again**, which leads back to where it last played.
  - A new version comes in place of the old one, at its beginning and stopped. Older ones play too.
  - Its Chrome ends like that of a page, and the sound with it. Who comes back finds the video at its beginning.
  - **Needs** Chrome [as for a page](#a-web-page-in-the-window), and nothing else. Chrome plays the sound itself, through PulseAudio, PipeWire or ALSA. If it finds no loudspeaker, the place says so.
- **Versions** are a click away, with when and who as on the page Files. An older one has a frame above it that says so, and leads back to the file as it is now.
- **When the file changes** the new state comes by itself, and the text that you read stays in place: `src/document.rs` names each piece by what is in it. A deleted file says so, and offers the version before.
- **On a server** it is the same. If one does not answer, a line says so and what was read stays. A Swarm too old for this is named in place of the list.
- That something is `wrong`, such as a full disk, only the page Files says.

## A newer build

The app looks at its own program file every two seconds. When a newer build is there, it says
so in one line at the left, or below everything while the left side is folded away or on the first
start. A file that still changes, has the same in it, is older, or cannot say its `--version` does
not count. Not with `--try`: that Swarm ends with its window.

**Open** starts the new build with the same folders and servers, tells it over a socket where the
person is, and ends the old one only when the new one has loaded the same: the page, the thread or
agent, how far it was scrolled, the text that was not sent, and the window. Who was at the end is
at the end again and follows; so is who read something that is not there any more. What is typed
meanwhile goes along. If the new one ends, cannot load, or takes more than 20 seconds for a step, it
is ended, and the old one says why and stays.

Swarm itself runs on through all of this, and so do the agents. That also means that a new `swarm`
beside the app is not used yet: the one that runs goes on until it is ended, and the app starts the
new one the next time it finds none running. The app does not say so.

With [dev mode](../docs/dev.md) on, Swarm builds both by itself and goes over to its own new
program. It puts the new app here too, and the line above appears. Dev mode belongs to one Swarm, so its
line is in the part of the settings for each computer: it turns dev mode on for the Swarm there, and
says which commit runs there, whether a newer one is being built, and why one was not taken. On a server
this app is not touched. The line is not there with `--try`.

A Swarm that was [installed ready-built](../docs/updates.md) says in the same place that a newer release is there, on this PC or on a server.
**Update** on this PC goes over with Swarm and then opens the new app by itself, in the way above, once that version of Swarm runs. Any
other new build waits for **Open**. The line then says what became of the click: that Swarm goes over, or why it did not work. The reason stays
until that version runs or another one can be had. **Try again** is there while Swarm would take it. With servers there is a line for each
click, and one more for a release that can be had. The settings of each computer have a part for it, **Updates**. Neither is there with `--try`.

## Checked work goes to a remote

In the settings, each project has a line that says whether Swarm [delivers](../docs/delivering.md) its work: off, waits,
checks a commit and since when, up to which commit it is on the branch of the remote, or what is not good, why, and which task repairs it.
**Change** opens a small form with the check command, the remote and the path of the key. **Try again** lets it go on after
something went wrong. Each computer has its own. While Swarm says no to something in the form, that stays open and says why.

## Checking it

    go run ./bench/app             # from the top folder; builds the app and Swarm first
    go run ./bench/app pictures    # also keeps a picture of every step
    go run ./bench/app voice       # only voice mode, with pictures
    go run ./bench/app over        # only talking over Swarm, with five minutes in which nobody does; it takes 12 minutes
    go run ./bench/app itself      # only Swarm that hears its own voice; it takes two minutes
    go run ./bench/app key         # only the key that opens the companion from any program
    go run ./bench/app late        # only requests with a late microphone, about 45 seconds
    go run ./bench/app request     # only one request to the companion from any program, with pictures; it takes a minute
    go run ./bench/app chats       # only that the companion stays one chat, and chats with 2,500 messages, with pictures
    go run ./bench/app asks        # only questions that are asked aloud, of two computers; it takes a minute
    go run ./bench/app designs     # only choosing a character, with pictures, and bad designs; it takes two minutes
    go run ./bench/app sounds      # only sounds in the conversation, also in voice mode, with pictures; it takes a minute
    go run ./bench/app made        # only that the companion makes a new voice, which then speaks, also after a restart, with pictures; it takes about two minutes
    go run ./bench/app files       # only the page with files, of two computers, with pictures
    go run ./bench/app update      # only going over to a newer release with a click, and back from one that does not start, with pictures
    go run ./bench/app counted     # only what is sent at the end of the first start, to a stand-in on this computer, with pictures; it takes about two minutes
    go run ./bench/app newcomer    # only the first start of somebody new, with a stand-in for each provider, and a small change, with pictures; it takes about a minute
    go run ./bench/app elevenlabs  # only that ElevenLabs is connected, speaks, and hears what it spoke, with a stand-in, with pictures; it takes 25 seconds
    go run ./bench/app companion   # only the companion, with pictures, also in a light theme

An agent runs at most the one part that shows its change, if that takes no more than about two minutes: see
[Rules for changes](../README.md#rules-for-changes).

`bench/app` starts the app on a screen that nobody sees and does with mouse and keyboard what a person does:
the first start with a wrong key at the last provider, a thread, copying text from it into the box, a task whose work goes in, another model for its agent, a command that
waits for an OK, another model for an agent that works, stopping it, speaking to Swarm and letting it read aloud, voice mode, the pages, another theme and back, signing in on a page without
and then with the use of the plan, connecting with a wrong and a right key, using that provider in place of the first, searching for a model and choosing it and its effort, folding both panels with their
buttons and with the keys, pulling the edge of the threads, putting the agents on the other side and
back, opening links in answers and copying these, tables in a wide and a narrow window and while they are written, choosing models in the box to write in, with a refusal, from the list of the thread to that of the agents, with a model that is not ready and in four sizes of the window, and both models in windows 760 and 500 wide, pressing Ctrl Alt Space in another window, closing the window. After each step it checks whether the right thing happened, and looks
whether the window shows it. What happened it asks Swarm; how the window looks only the app knows,
so that it reads in `swarm-app.json`. It takes about three and a half minutes after the building, and ends with PASS
or FAIL and the reason. After five minutes it is cut off: then the step that fails is only the one that ran at that moment, and the
time of each step says what took long.

- The app starts its Swarm by itself, in a new folder with a home and a repository of its own. A script
  plays every model, and the `claude` that Swarm finds is one that is signed out. The services to connect are the stand-in of
  `bench/services`, and the browser is only a script. Afterwards no file but Swarm's own has the keys or a part of the sign-in. So no plan is used, and
  nothing of yours is seen or changed.
- The microphone and the loudspeaker are made up: ALSA in the app reads and writes pipes, and the script hears words in tones and
  speaks so that the words can be read back. It checks the words at the cursor, that nothing is sent by itself, that a word only spoken is in no file, and what is read
  aloud word for word. It also takes the microphone away.
- What voice mode looks like is measured in each theme: where the words, the sound and the hints are, how large, and in which color. The voice there has loud and soft words and pauses: the bars have to show them in Swarm's color, and no word may be half lit. It compares the words that are lit with what came out of the loudspeaker, and says how far they are
  apart, and how much of a core the app takes while it listens to silence, thinks and speaks. Without a graphics card Mesa draws the whole window for each picture, so moving costs far more there than on a PC.
- The steps are shared among eight windows at the same time, each with a Swarm, a home and a screen of its own. One has only voice mode. It talks in rounds, is cut off in each way, goes on speaking while Swarm thinks and at 12 moments around the pause and the first sound, has a service that breaks, a command that waits and another page in sight. It also says how long after the last sound something is sent that is finished and that is not, and how long it takes from the
  first finished sentence to the request to speak.
- In one more window somebody talks over Swarm, first with headphones and then with a microphone that hears the loudspeaker: "wait, stop", a whole sentence, which has to arrive as the next message with every word, "uh-huh", nothing, short noises like a voice, after which it goes on, and a long one without words, after which it stays quiet until Space.
  Before that somebody talks over the first answer one second after it began, with words that come 3 seconds later, and says a single "yes": Swarm says nothing in between and answers that. `go run ./bench/app first` does only this window. The microphone has the person and the echo 0.78 seconds late in all windows, as a real one over the network; times are from when the app could hear it. The person's words sound like a voice there. Who hears them takes each louder sound for the next word of the person, so the loudspeaker is softer than that: louder ones are only in `examples/over`.
- In another window nobody speaks, and Swarm hears its own voice out of a loudspeaker that is overdriven. Who hears there does not listen to the sound: it gives the words that a real one made of Swarm's voice, some of them wrong, right after Swarm
  began and after it stopped for them. None of them may be sent. When that goes on it does not listen any more while it speaks. With headphones words stop it of which nothing is left at the end: it stays quiet, and Space has the rest read from where it was.
- `go run ./bench/app asks` has questions of this computer and of a server while voice mode is on: one that comes while an answer is read, a choice, own words, something else, one that is answered before it is said, an offer, and a "yes" while a command waits. It is not among the windows of the whole run.
- `go run ./bench/app sounds` has the companion show WAV files: they are played, stopped and compared by what comes out of the loudspeaker, one is broken, one is missing, and once there is no loudspeaker. In voice mode the microphone hears them 780 milliseconds late, and none may become a message, but what is said after them has to. It is not among the windows of the whole run.
- `go run ./bench/app made` has the companion make a new voice with the stand-in for ElevenLabs, whose voices say their number: reading aloud says that the account has none yet, one of three is played, three others are made, one of these is picked in voice mode, and the answer to that
  already has to come with it, and so has all that is read aloud after a restart of Swarm and the app. It goes by what the stand-in was asked and what came out of the loudspeaker. It is not among the windows of the whole run.
- `go run ./bench/app files` has a thread, an agent and nobody known change files here, and 1,100 files on a server. The programs that show files are scripts that note what they get: the file here, a copy that can only be read of an old version and of a file on the server, the folder, and a script and a `.desktop` file as text, neither of which may run. It is not among the windows of the whole run.
- In a window of its own nobody says anything for 30 seconds while an agent works, and after that until voice mode pauses: `SWARM_APP_FORGOTTEN` lets it do that after 40 seconds in place of 5 minutes.
- Another window talks with a Swarm that is far away: 0.2 seconds for each way, and a whole way there and back for a new connection, as with `ssh`. The service and the model take as long as
  real ones did. It says when the message, the first words, the first sentence and the first sound came after the last sound of the person, with Google and both ways of ElevenLabs. It also
  breathes for 0.8 seconds after "what is", while the app knows late (`SWARM_APP_JUDGES_LATER`) whether the person has finished, has steady noise, which must not hold an answer back, and answers that take a minute or never come. The times and the long answers are two windows, one after the other in `go run ./bench/app far`, which does only this, and there the first sound has a limit of 4.5 seconds.
  What the loudspeaker holds back is not in it: the made-up one takes everything at once.
- Ctrl Alt Space is pressed while another window has the keyboard: beside it, from another workspace, with the app hidden, and with Caps Lock and Num Lock. Each time it opens the companion, and with somebody who hears and speaks it is in voice mode then. What is written
  then has to arrive at the companion, and none of it in the other window. Held down it counts as pressed once. While i3 has the key the app starts without it, and gets it when i3 gives it back.
  While nobody presses it, the thread that waits for it must not wake up. `SWARM_APP_SAYS_KEY` has the app write down when the key goes down and up.
- `go run ./bench/app request` holds the key for a request while another window has the keyboard: the message has to arrive as spoken, the answer has to be read, and the other window has to get what is typed and nothing of the key. It answers a question, with and without choices, says "yes" while a command waits, ends the voice with a short press and with a click,
  uses the command, has voice mode on in another thread, has nobody who speaks and nobody who hears, and takes another key in the settings. It is not among the windows of the whole run.
- `go run ./bench/app late` lets go of that key 0.1 seconds after the last word, in four windows with a microphone that is 0, 780, 985 and 1500 milliseconds late: with the first request after the start, a pause of 0.4 seconds near the end, one word, words that cut Swarm off, and one word right after Swarm. No word may be missing, and none of Swarm's may be there: when Swarm is cut off the microphone begins with silence, as one over the network that only runs while somebody listens.
  With one that runs all the time, what Swarm said last comes out of it after that, and gets into the request. Nothing keeps it out yet. It ends with FAIL for now: with the quick microphone two of Swarm's words are in the request that cuts it off, as they were before `tail.rs`.
  It says how long it takes from letting go until the message is there. It is not among the windows of the whole run either.
- The companion has a window of its own, with its goals and its character. Its whole way, with the scripted model: the person writes, it begins a thread, the thread ends, it wakes, and what it says stands in its conversation, while Pip thinks, works and is idle again.
  It gets other names with a double click above its conversation, and from another client. Escape, a click elsewhere and an empty field must leave the old one, and one click must change nothing. The tag of a thread has to go when it is taken over and come back.
  A turn with nothing to report must not show, and in voice mode its news must not come while it speaks.
- In a small window, once that of what voice mode looks like is closed, the person chooses a character: a ready one, another finish and colors, a slider that Swarm hears of only when it is let go, the name of the companion, which must not change the character, copying, pasting a good and a bad one,
  another body for one with a shape of its own, and back to the last one. Another client puts one on, and one that cannot be drawn. It is there in voice mode, after a restart of the app, and without Swarm, where nothing can be chosen.
  "Describe one" has to arrive at the companion. The colors on the screen say whether it is the right one.
- In another window the person has a second computer. Its `ssh` is a script that comes in when the benchmark wants it, and its way takes 0.2 seconds each way. They write to the companion before that server is connected, after it, while it goes and comes with the companion open and closed,
  after a thread of each computer was open, while this PC does not answer, and after a new start: all has to arrive at the same companion. Who wrote to that of the server last presses Enter before the server is there: the app has to say that nothing was sent, go over to the companion that works in its place, and send it there once at the next Enter. Then a thread and a companion with 2,500 messages each open with the last answer, the companion also in voice mode, and the wheel leads to the first.
  From the server the older ones come late, and nothing that is read may move.
- A small window has Pip alone, once that of voice mode is closed, from `examples/designs.rs`, and gives him 22 bad designs one after the other. Each has to be refused with its reason. While each is tried and after it the screen
  has to show Pip, and he has to move. All bad ones are red, and at the end so is a good one that he does put on: that shows that the screen would tell.
- After a FAIL the screen before the step and at its end are kept, with the logs, and it says where.
- Nothing goes on running afterwards, also when it is interrupted or killed. Several can run at once.
- A thread that is the person's is given back from the conversation, by another client, and from the right side after an answer so long that the line in the conversation is out of sight. While a goal waits, alone, beside work and beside a command,
  the line of the companion has to say that something waits, and Pip has to wave; when nothing waits both have to stop.
- An answer whose lines all end with a mark is looked at in 25 widths of the window, 5 apart: no line may be only a mark.
- Main buttons are found by their color, and panels by theirs, in the usual theme: when `src/theme.rs`
  gives it or Sand other colors, they change in `bench/app` too. The other places it clicks are at the top of
  `bench/app/steps.go`: when something moves in the window, they move too, in a commit of their own.
- It does not read what the window says: a wrong word, or a color that is hard to see, passes.
- Not tried: both keys with another window manager than i3, `swarm-app --request` and its notifications with Wayland, the sign on more than one monitor, a request while something is read aloud or while voice mode is on with the companion, a key whose end gets lost while it is held, the other three themes, except with voice mode, the buttons for the place of the panels in the settings, the edge of the agents, removing a key, signing out, a real microphone, another Swarm that hears in place of the first, a computer without `libasound.so.2`, and a real server with a real `ssh`.
- A window that stays black at the start until the mouse moves is a FAIL too, also with many at once. GPUI
  did that on X11 until it was changed in `patches`.
- This needs Linux with Xvfb, i3, xdotool and Mesa's software driver for Vulkan, and ALSA's `libasound.so.2`. If that is not the
  `lvp_icd` in `/usr/share/vulkan/icd.d`, name its file in `VK_ICD_FILENAMES`.

## Measuring the echo

    curl -L https://www.openslr.org/resources/31/dev-clean-2.tar.gz | tar xz -C FOLDER    # 126 MB of recorded speech, CC BY 4.0
    cargo run --release --example echo -- FOLDER [SOUNDS]
    cargo run --release --example own

The first mixes two people, one of them as Swarm out of a loudspeaker in a room, and says how much of each is left: with a microphone that is late,
uneven, loses sound, or has another clock, and with Swarm up to 20 decibels louder. It takes some minutes. The room, the delays and the loudspeaker are made up, so a real one can be
worse. SOUNDS keeps every mix to listen to.

In these mixes the first 1 to 3 seconds of Swarm's first answer, and some seconds after the delay jumps, still have echo in them. While both speak and Swarm is 10 decibels
louder, a speech recognizer got only about a third of the person's words, so a voice can be noticed there, but not understood: Swarm has to stop first.

The second needs no sound: it gives `src/own.rs` Swarm's words with mistakes, and the person's in between. `cmd/check` runs neither.

## Measuring talking over Swarm

    cargo run --release --example over -- ../bench/finished    # SHOW=1 says what happens when, STILL=1 is a microphone without offset and rumble, FIRST=1 does only the first answers, WHOLE=1 only whole sentences over them, LEAVES=1 only those who stop Swarm with a key, leave or open voice mode, OPENS=1 only Swarm that speaks before anybody has, LINE=room only the lines with that

`examples/over` has Swarm speak for five minutes into a made-up room, with a microphone that is late, uneven and has another clock, and somebody who says "wait, stop", "yes", "okay" and coughs. It uses the files of the app: `ears.rs` notices a voice
over Swarm's, `reel.rs` makes Swarm softer or silent, and `over.rs` decides from the words. `cmd/check` does not run it.

The microphone has what a real one gave: an offset of 0.043 of full scale that wanders by up to 0.005 from second to second, and rumble below 20 Hz. Who hears words does not hear that. `deep.rs` takes both out of all
that the app gets from a microphone, before anything else. Without that Swarm became silent for nothing 90 to 200 times in 5 minutes in all cases but the overdriven one, also with headphones. The numbers here are with this microphone and `deep.rs`.

Swarm's voice can come out of the microphone up to 1.5 seconds after it was played: `LATEST` in `echo.rs`. If it is later, Swarm hears itself and sends its own words. The inaudible echo is at -73 dB, under the noise of the microphone, which is at -65.
In that case and in the one with 1300 milliseconds the time is all of the way from the app to the loudspeaker and back; in the others the loudspeaker holds 80 milliseconds more.

In one case the microphone is overdriven: the echo is 250 milliseconds late and 6 decibels louder than the person, and the sum of both is cut off at the largest number of 16 bits. There who hears also makes wrong words of what is not clear of Swarm's voice.
Each case counts the messages that have words of Swarm which the person did not say.

Each case has four different runs of five minutes in which nobody says anything, and four in which somebody does. The seconds are from the beginning of the voice, the middle one and the longest. Nobody spoke when it
became softer or silent for nothing:

| | missed | silent for nothing in 5 minutes | softer for nothing | stopped for nothing | silent after | stopped after "wait, stop" | after other words |
| --- | --- | --- | --- | --- | --- | --- | --- |
| wanted | 1 of 83 with headphones and as loud | 1 | 5 | 0 | 0.5 | 1.2 | 1.2 |
| headphones | 1 of 83 | 0 | 0 | 0 | 0.4 (1.0) | 1.0 (1.0) | 0.9 (1.3) |
| good, as loud | 16 of 83 | 0 | 0 | 0 | 0.7 (3.2) | 1.0 (2.9) | 1.2 (3.2) |
| good, 10 dB louder | 55 of 83 | 0 | 3.5 | 0 | 0.9 (2.9) | 1.0 (2.9) | 0.9 (3.2) |
| network, as loud | 29 of 83 | 2.8 | 5 | 0 | 1.1 (3.3) | 1.3 (3.0) | 1.5 (3.3) |
| network, 6 dB louder | 36 of 83 | 4 | 5 | 0 | 0.8 (3.3) | 1.7 (3.0) | 1.6 (3.3) |
| network, 12 dB louder | 74 of 83 | 7.2 | 13.2 | 0 | 1.1 (2.3) | 1.3 (2.0) | 1.5 (2.3) |
| overdriven, 6 dB louder | 83 of 83 | 1.5 | 14.8 | 0 | - | - | - |
| inaudible, 985 ms late | 0 of 83 | 0 | 0 | 0 | 1.1 (2.0) | 1.8 (1.8) | 1.7 (2.4) |
| 1300 ms late, as loud | 17 of 83 | 0 | 0 | 0 | 1.6 (4.0) | 2.1 (4.0) | 2.3 (3.3) |

A single "yes" or "okay" is a turn, so all of these want to be heard. If the echo is as loud as the person or louder, a single word is often not told from it.

What would be sent, and after how many seconds it does not listen any more while it speaks, in each of the four runs:

| | only Swarm's words, while nobody speaks and while somebody does | with some of them | not listening any more, while nobody speaks | while somebody does |
| --- | --- | --- | --- | --- |
| wanted | 0 | 0 | never, overdriven 60 | never with headphones and as loud |
| headphones | 0 of 0, 0 of 82 | 0 | never | never |
| good, as loud | 0 of 0, 0 of 68 | 0 | never | never |
| good, 10 dB louder | 0 of 0, 0 of 36 | 2 | never | 142, 106, 181, 180 |
| network, as loud | 0 of 0, 0 of 59 | 4 | 123, 130 in 2 | never |
| network, 6 dB louder | 0 of 0, 0 of 49 | 3 | 184, 124, 186 in 3 | 78, 184, 96, 252 |
| network, 12 dB louder | 0 of 0, 0 of 17 | 0 | 188, 183, 124, 185 | 65, 99, 55, 53 |
| overdriven, 6 dB louder | 0 of 0, 0 of 9 | 0 | 24, 17, 38, 22 | 22, 17, 31, 23 |
| inaudible, 985 ms late | 0 of 0, 0 of 82 | 0 | never | never |
| 1300 ms late, as loud | 0 of 0, 0 of 67 | 1 | never | never |

- Swarm must never send its own words, and words alone do not always say whose they are: "I want to" was made of its voice. So with a loudspeaker the sound has to say it too, in `Ears::whose`. Until Swarm was noticed in the microphone at all, every word is the person's. Words count if the echo is known and not louder than the person, or if there was a voice after the loudspeaker had been silent for 0.6 seconds, or with a late echo for 0.2 more than that is late. If the echo is
  louder and known, a word that says stop is enough while Swarm is silent for a voice, unless it sounds like one that Swarm just said. If the echo is cut off, no word counts for 30 seconds while Swarm speaks. The words that would have stopped it count as one time for nothing, so it soon does not listen any more.
  Before all that comes the loudness: `louder.rs` knows from what was played how loud the echo can be at each moment. For 6 seconds after a voice 6 decibels above that every word is the person's, also if the echo counts as unknown.
- Two nets are for Swarm's words that come late, as a "one" after an answer that began with "One." and a "to go" 6 seconds after a stop. Without a voice of the person since Swarm began to speak no word counts at all. After one, the words that Swarm said last do not count for as long as the echo is late and words usually take, and a second more.
- Swarm's words passed as the person's once in "network, as loud" with a shorter `LATEST`, 5 seconds after a jump of the network, while the echo was taken as known. Probably it was somewhere else by then. It did not happen in these runs, but nothing rules it out.
- In the case with wrong words, "no" and "wait" are among them, so a word that says stop can be Swarm's own there.

- When Swarm stops only for words of its own, the person was missed.
- It counts on after the third time for nothing, when the app does not listen any more while it speaks.
- A voice shows best in how loud it still is after all steps of AEC3, together with how much more there is before the last step than the echo that was found, and with how little that is like what was played. The numbers in `Ears::evidence` were found with other rooms than those of this table, but the same few voices.
- The last step of AEC3 can take all of a voice, now and then even with a soft echo. So far more sound than the echo that was found, nearly as loud as the person, is a voice too. This changes nothing in the table; without it `bench/app` failed to notice a voice in about one of eight runs with a loudspeaker.
- Likeness is looked for only around the known delay: over all delays two voices are always a little alike.
- With headphones nothing is taken out and nothing compared: there the comparison took the person's voice for Swarm's.

### Over the first answer

`examples/over/first.rs` has a question, the answer to it, and one thing that is said over that: 0.3 to 8 seconds after the first echo, with words that are known 0.5 to 3 seconds after they were said, but never before their sound
has arrived. The answer begins when all of the question has arrived, as in the app. The person comes through the same microphone as the echo, so both are as late; the loudspeaker holds the echo 80 milliseconds more. That is so in the cases above too. The echo is 985 milliseconds late there, and 779 in "their room", which has the loudness that was measured
with a real person who talked over Swarm: an echo of -51 with moments of up to -43 (there -42), and single words. The steady noise is 1.5 seconds of a fan or of hiss at -52. Each has two different answers and rooms, and eight where nobody speaks.

"Two short words" are what a real person did most: two pieces of 0.2 to 0.4 seconds out of real sentences with a gap of 0.1 to 0.2, 6 to 10 decibels above the echo of that moment, between -46 and -34. Length, gap, loudness and moment are different each time: 72 times with each delay,
12 of them in the first second. Their words are known 1.5 seconds later, so what is noticed before was noticed by the sound.

Quiet by the sound or stopped by words counts as noticed. It stayed quiet if it did not go on in the 9 seconds after. An answer is lost for nothing if it does not go on
after a "hmm", a cough, a noise or nothing. Who hears words here does not mind what the filters of the app do to the waves below 200 Hz (`WAVES`): before that "okay" was often not heard although all of it was there. Words are counted if the person is more than 9 decibels louder than the echo, so louder than it ever was.

| | stayed quiet | spoke again | not noticed | noticed without words | answers lost for nothing (quiet for a moment or for good) | words not sent (heard, and thrown away) | own words sent |
| --- | --- | --- | --- | --- | --- | --- | --- |
| wanted | all where the person is not softer than the echo | 0 | 0 | - | 0 | 0 | 0 |
| echo -60, person -35 | 48 of 48 | 0 | 0 | 46 | 0 of 60 (54) | 0 of 96 (0) | 0 of 108 |
| echo -60, person -45 | 48 of 48 | 0 | 0 | 46 | 0 of 60 (50) | 4 of 96 (0) | 0 of 108 |
| echo -60, person -52 | 32 of 48 | 0 | 16 | 20 | 0 of 60 (26) | - | 0 of 108 |
| echo -60, nobody speaks | - | - | - | - | 0 of 8 (0) | - | 0 of 8 |
| echo -51, person -35 | 48 of 48 | 0 | 0 | 46 | 0 of 60 (51) | 0 of 96 (0) | 0 of 108 |
| echo -51, person -45 | 48 of 48 | 0 | 0 | 30 | 0 of 60 (27) | - | 0 of 108 |
| echo -51, person -52 | 40 of 48 | 0 | 8 | 18 | 0 of 60 (17) | - | 0 of 108 |
| echo -51, nobody speaks | - | - | - | - | 0 of 8 (0) | - | 0 of 8 |
| echo -42, person -35 | 44 of 48 | 4 | 0 | 40 | 0 of 60 (32) | - | 0 of 108 |
| echo -42, person -45 | 40 of 48 | 0 | 8 | 28 | 0 of 60 (21) | - | 0 of 108 |
| echo -42, person -52 | 32 of 48 | 0 | 16 | 24 | 0 of 60 (16) | - | 0 of 108 |
| echo -42, nobody speaks | - | - | - | - | 0 of 8 (0) | - | 0 of 8 |
| their room: "no", "stop", "wait", "why", -35 to -38 | 192 of 192 | 0 | 0 | 192 | - | 0 of 192 (0) | 0 of 192 |
| their room: "yes", "okay", -38 | 96 of 96 | 0 | 0 | 96 | - | 0 of 96 (0) | 0 of 96 |
| their room: "stop", -45 | 48 of 48 | 0 | 0 | 48 | - | - | 0 of 48 |
| their room: "hmm" and a cough | - | - | - | - | 0 of 60 (56) | - | 0 of 60 |
| their room: steady noise | - | - | - | - | 0 of 24 (0) | - | 0 of 24 |
| their room: six in one talk | 46 of 48 | 0 | 2 | 31 | - | 0 of 48 (0) | 0 of 8 |
| their room: an answer that begins with "One." | - | - | - | - | 0 of 16 (0) | - | 0 of 16 |
| their room: two short words, in the first second | 24 of 24 | 0 | 0 | 19 | - | - | 0 of 24 |
| their room: two short words, later | 108 of 120 | 0 | 12 | 84 | - | - | 0 of 120 |
| their room: a soft "okay", -42 to -45 | 110 of 144 | 6 | 28 | 90 | - | - | 0 of 144 |

| noticed by the sound alone | all | of | in 0.5 s | the middle one and the longest, s |
| --- | --- | --- | --- | --- |
| echo -51, person -35 | 46 | 48 | 44 | 0.12 (1.18) |
| echo -51, person -45 | 30 | 48 | 20 | 0.18 (1.18) |
| echo -51, person -52 | 18 | 48 | 12 | 0.19 (1.18) |
| their room: "no", "stop", "wait", "why", -35 to -38 | 192 | 192 | 192 | 0.12 (0.20) |
| their room: "yes", "okay", -38 | 96 | 96 | 96 | 0.12 (0.22) |
| their room: "stop", -45 | 48 | 48 | 48 | 0.15 (0.42) |
| their room: six in one talk | 14 | 48 | 14 | 0.15 (0.35) |
| their room: two short words, in the first second | 19 | 24 | 17 | 0.21 (0.88) |
| their room: two short words, later | 84 | 120 | 74 | 0.15 (0.83) |
| their room: a soft "okay", -42 to -45 | 90 | 144 | 90 | 0.25 (0.35) |

| stayed quiet / spoke again / all, seconds from the first echo | 0.3 | 1 | 1.5 | 3 | 5 | 8 |
| --- | --- | --- | --- | --- | --- | --- |
| echo -51, person -35 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 |
| echo -51, person -45 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 |
| echo -51, person -52 | 4 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 4 / 0 / 8 |
| their room: "no", "stop", "wait", "why", -35 to -38 | 32 / 0 / 32 | 32 / 0 / 32 | 32 / 0 / 32 | 32 / 0 / 32 | 32 / 0 / 32 | 32 / 0 / 32 |
| their room: "yes", "okay", -38 | 16 / 0 / 16 | 16 / 0 / 16 | 16 / 0 / 16 | 16 / 0 / 16 | 16 / 0 / 16 | 16 / 0 / 16 |
| their room: "stop", -45 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 | 8 / 0 / 8 |

| stayed quiet / spoke again / all, seconds until words are known | 0.5 | 1 | 2 | 3 |
| --- | --- | --- | --- | --- |
| echo -51, person -35 | 12 / 0 / 12 | 12 / 0 / 12 | 12 / 0 / 12 | 12 / 0 / 12 |
| echo -51, person -45 | 12 / 0 / 12 | 12 / 0 / 12 | 12 / 0 / 12 | 12 / 0 / 12 |
| echo -51, person -52 | 10 / 0 / 12 | 10 / 0 / 12 | 10 / 0 / 12 | 10 / 0 / 12 |
| their room: "no", "stop", "wait", "why", -35 to -38 | 48 / 0 / 48 | 48 / 0 / 48 | 48 / 0 / 48 | 48 / 0 / 48 |
| their room: "yes", "okay", -38 | 24 / 0 / 24 | 24 / 0 / 24 | 24 / 0 / 24 | 24 / 0 / 24 |
| their room: "stop", -45 | 12 / 0 / 12 | 12 / 0 / 12 | 12 / 0 / 12 | 12 / 0 / 12 |
| their room: six in one talk | 12 / 0 / 12 | 12 / 0 / 12 | 10 / 0 / 12 | 12 / 0 / 12 |

- Before an interruption was the next turn Swarm spoke again after 94 of 192 single words in their room and 60 of 96 times after "yes" and "okay", and none of those two was ever sent.
- If the person speaks more than 2 decibels louder than the echo ever was, 2 above the echo of that moment are enough: `STRONGER` and `NEARER` in `ears.rs`. Before that it was always 6 above the loudest within a third of a second, and of the 144 "two short words" 51 were noticed by the sound, 21 of them within half a second. Now it is 105 and 93.
  Without the 2 of `STRONGER` it is 126 and 111, but then Swarm was silent for nothing once in the eight answers with an echo of -42 where nobody speaks. In the five minutes above nothing changed.
- It costs a few more moments of silence after a "hmm" or a cough: 26 instead of 15 of 60 with an echo of -60 and a person of -52, 4 more in two other lines.
- A soft "okay" of 0.4 seconds at -42 to -45 fails in 36 of 144: 30 are not noticed, and after 6 no word was heard. It is no louder than the loudest moments of the echo. With a `STRONGER` of 1 or 0 only 14 or 12 fail, but then Swarm is silent for nothing once in the eight answers with an echo of -42 where nobody speaks, also if such a voice has to be there twice as long.
- At -60 it depends on what who hears can still understand, which is a guess here: down to -62. With FAINT=-56 it is the same but for "echo -51, person -52", where 12 are not noticed instead of 8.
- One message after "two short words" had a word of Swarm's behind those of the person.
- The voices here are clearer than a real one. Of 60 real interruptions a version before `STRONGER` noticed 41, and the one before that 16.

### A whole sentence over the first answer

`examples/over/whole.rs` has the person say a whole sentence, 42 times each: in silence, and at moments from 0.3 to 8 seconds after the first echo. The room is "their room", with the echo 0.78 or 0.985 seconds late. Swarm can be saying the same just then, in another voice:
every second sentence of its answer is that one, whole or without its first two words. The sentences are some of which each word is heard in silence.

| | arrived whole | first words missing | only others missing | first words taken for Swarm's | first words not heard | not noticed | own words sent |
| --- | --- | --- | --- | --- | --- | --- | --- |
| wanted | all | 0 | 0 | 0 | 0 | 0 | 0 |
| in silence, -37 | 42 of 42 | 0 | 0 | 0 | 0 | 0 | 0 |
| in silence, -45 | 42 of 42 | 0 | 0 | 0 | 0 | 0 | 0 |
| over Swarm, -37 | 39 of 42 | 3 | 0 | 2 | 2 | 0 | 0 |
| over Swarm, -45 | 32 of 42 | 3 | 6 | 2 | 2 | 1 | 0 |
| over Swarm, which says the end of it too, -37 | 34 of 42 | 1 | 7 | 0 | 2 | 0 | 0 |
| over Swarm, which says the end of it too, -45 | 25 of 42 | 4 | 11 | 14 | 4 | 2 | 0 |
| over Swarm, which says all of it too, -37 | 36 of 42 | 4 | 1 | 26 | 0 | 1 | 0 |
| over Swarm, which says all of it too, -45 | 26 of 42 | 8 | 4 | 46 | 1 | 4 | 0 |

- That Swarm said the same words is no proof of whose they are. If a voice louder than the echo ever was lasts as long as a turn, all words since it began are the person's: `Ears::is_theirs`. For that time the app sends only what is louder than the echo of the moment, up to 2 seconds of it from before the voice was noticed.
  Without that rule 36 and 31 of 42 arrived whole over Swarm, 1 and 1 if it said the end of the sentence too, and 3 and 3 if it said all of it.
- What is still missing: a voice that is not surely louder than the echo, as many at -45, or that was noticed only by its words, is still compared with what Swarm said. Doing so without this condition sent Swarm's own words after a cough and with a loud echo.
- A voice lasts only if it is there for two pieces in a row, `AGAIN`: after a cough one piece of 25 milliseconds was Swarm's, which made the cough a turn and sent "page,". This costs one of 42 sentences, at -45 where Swarm says all of it too.
- In the first second, before the echo is known, the last step of AEC3 still takes parts of the first words: "which one" at 0.64 seconds.

## The avatar

The companion has a body that moves. It is Pip until you choose another character in the settings. `src/companion.rs` places it and is the one place that says its state and how loud each voice is; `cargo run --release --example avatar` shows Pip alone.

- `src/avatar.rs` has the nine states, and how it glides from one to the next. A place for it is a view of its own in a box of a fixed size:
  `cx.new(|_| Avatar::new(color_behind_it, false))`. His light ends round and softly before the edge of that box, whatever its size, so nothing of the box is to be seen. `is(state, agents, cx)` says what it does and how many cubes go
  round it while it works, `hears(loud)` and `says(loud)` how loud the person and its own voice are, from 0 to 1.
- `patches/gpui-0.2.2/src/avatar.rs` is the thing to paint, and `src/platform/blade/blade_avatar.rs` with `avatar.wgsl` there draws it, so far only on Linux. On other systems the place stays empty.
- Each picture puts the whole window on the screen again. In the real one, 1180 by 800 on software graphics, the small Pip took 47 % of one core while he
  only stood there with 12 pictures a second. So a small one now only moves to blink, and that is not to be told from one that sleeps, about 3 %.
  Without a graphics card a small one also gets only 4 pictures a second while something lasts, such as work.
- The cubes of Pip are thinner than a dot of a small picture. With one ray for each dot, single dots lit up and went out, and his hands had a pale rim as thick as themselves. So below 96 dots each of his is made of 4 or 9 rays: `rays` in `src/avatar.rs`.
  Up to 64 pixels he also waves with his left hand, because the "?" covers the right one, and no cubes go round him: they were white balls there.
- A character is one text, see [docs/avatar.md](../docs/avatar.md); those of Swarm are in `src/looks`. `src/design.rs` reads it. `Avatar::wear(text, cx)` puts it on: a thread beside the one that draws checks it and makes the pipeline,
  until then the character before stays, and the answer says why if it does. `design::pictures(text, side, ground)` gives its nine states as a PNG.
  The companion tries a design with these: Swarm asks the app over the live stream, and `App::draw` in `src/companion.rs` answers, also while the window is behind others. What it puts on then is worn in every client, as if the person had chosen it.
  `avatar_check.rs` beside `avatar.wgsl` reads the shape before any graphics see it, and `blade_avatar.rs` tries it on a device of its own.
  Pip is only compiled there and not judged: when he was, and 24 windows began at once without a graphics card, he was too slow for every one of them and never came. Now he came to all, after 70 seconds.
  None of the eighteen is judged for its speed, and they get all the time that they need. `design.rs` knows them by their exact shape, not by a name. One of anybody else is compared with Pip: both are drawn in turns, and only if it is
  still too slow after a second is it refused. What Swarm keeps and was too slow, or where the graphics broke off, is tried again after 3 seconds, and then after twice as long each time.
- Another character does not jump in: the one that is seen turns into it, in 0.75 seconds. `put_on` in `src/avatar.rs` begins that, and `blade_shift.rs` with `shift.wgsl` beside `avatar.wgsl` draws it.
  It only knows the pictures of both, so it works between any two and is compiled once, beside the window. What was seen last stays as a picture, also in the middle of another turn, and the new one goes on moving in its state.
  Each picture becomes a field of 64 by 64: how far every place is from the edge of the figure. The edge goes from one to the other and takes the dots along, so there is one figure all the time. In the middle it is a smooth mass without a face.
  For that the light around a figure is never as thick as the figure itself: `avatar.wgsl` ends it at 0.9.
- `Character::dressed` says when: for another character that the person or the companion put on, and for another body. Not for colors, numbers, eyes or what is being written, not for the first one, and not for what was put on while the app was closed.
- Graphics that need more than 8 ms for a picture of the new one draw it once, and it moves again when it is there. If the turn alone would take them more than 16 ms at that size, it changes at once.
  Without a graphics card it always changes at once: Mesa's software graphics took 2 seconds for the first picture of each turn, and the window waited for that. When nothing turns, nothing of this is drawn or kept.
  It is tried on a device of its own first. If that goes wrong, all change at once.
- `src/character.rs` has everything wear what Swarm keeps, and `src/home/character.rs` is the page. What the person changes shows at once, and goes to Swarm 1.2 seconds after they let go, 3 seconds after they wrote. If it cannot be shown, all stay who they were and the page says why.
  Other colors, energy and glow need nothing compiled, so they show with the next picture. The text worn last is also in `swarm-app.json`, so that Pip is not seen first at the start.
- The small pictures of the eighteen are files in `src/looks`, for a dark and a light theme, 430 KB in all. After a change to one of them make them again: `cargo run --release --example designs -- stills src/looks`. Those of other characters are drawn when the page opens. A new one also needs its name in `looks!` in `src/design.rs`, which is the order in the gallery. The companion finds it by its text alone.
- `cargo run --release --example designs` gives Pip 22 bad designs, such as an endless loop, a binding and what is far too slow. Each was refused with its reason, and Pip stayed. The slowest answer took 2.7 seconds, and the window never waited longer than 29 ms; alone it was 16.
- With `-- times` it says how long a picture takes. On software graphics with 8 very busy cores that was 0.5 to 1.9 ms at 40 dots and 6 to 26 at 260, with Pip and Oona the slowest.
- It moves without any view being built again, but the window is put on the screen anew. Its picture is drawn again only when it has changed, not when something else moves.
- With a graphics card a large one, wider than 64, has about 60 pictures a second, also when it is idle or turns into another character: one with each picture of the window, or with every second or third on a screen that has many more.
  A small one has about 30 while it does something, 12 while nobody speaks, and a few for each blink when it is idle. None has any asleep, in a hidden window or without a place.
  The graphics are tried first with a small picture. If 60 of a large one would take them more than about 3 eighths of the time, it gets at most 30, and any gets fewer if drawing would take more than about a quarter of the time.
- Without a graphics card a large one gets about 30 while it does something and 12 when it is idle or nobody speaks, and fewer by the same rule, because Mesa draws the whole window for each.
- On software graphics with 8 busy cores one picture took 1.4 to 2 ms at 40 px, 5 ms at 112 and 17 to 25 at 260. In a window of 300 by 300 dots an idle one used 6 to 15 % of one core,
  asleep and hidden less than 1 %.

### Escape, and voice mode opened again

`examples/over/leaves.rs` has the person press Escape at six places in an answer, or leave voice mode with it and open it again 0.2 or 0.4 seconds later, and speak 0.5, 1 or 1.5 seconds after Escape, while Swarm's last words are still on their way to the microphone.
Or they open voice mode while an answer comes, and speak from 0.7 seconds before its first sound to 1.2 after it: a sentence or a single word, a breath of 0.8 seconds, and another sentence. The room is "their room", with the echo 0.78 or 0.985 seconds late. "Both in silence" is the same words without any answer.
In the two lines after that Escape comes 1.5 to 2.7 seconds into the first answer since voice mode is on, with an echo of -34 and a person of -23, and words are known 0.5 to 1.5 seconds after their sound. In the second of them Swarm's words of the second before Escape are heard as others.
In the last line the person goes on, and their first word is known 0.01 or 0.03 seconds after the first sound of the answer, before the app knows of that.

| | as it was said | words of theirs missing | words of Swarm's beside theirs | only Swarm's words |
| --- | --- | --- | --- | --- |
| wanted | all | 0 | 0 | 0 |
| Escape | 33 of 36 | 3 | 0 | 0 |
| Escape, and nobody speaks | 12 of 12 | 0 | 0 | 0 |
| left and opened again | 34 of 36 | 2 | 0 | 0 |
| left and opened again, and nobody speaks | 12 of 12 | 0 | 0 | 0 |
| opened as an answer begins | 28 of 36 | 8 | 0 | 0 |
| one word and the rest as an answer begins | 35 of 36 | 1 | 0 | 0 |
| Escape in a new voice mode | 33 of 36 | 3 | 0 | 0 |
| both in silence | 72 of 72 | 0 | 0 | 0 |
| Escape in the first answer, late words | 86 of 90 | 4 | 0 | 0 |
| the same, and some are heard wrongly | 86 of 90 | 4 | 0 | 0 |
| their first word is known with the first sound | 28 of 28 | 0 | 0 | 0 |

- Who hears does not say when a word was said, and can write it otherwise than Swarm said it: "life" for "files". So after Swarm fell silent, only what is louder than its echo goes to them until that has gone by. That is so if the person is louder than the echo, or if nobody knows yet how loud they are.
- After Escape Swarm's words can only come before the person's: from the first one on that is theirs, all are.
- Whoever leaves voice mode and opens it again finds the same room: the app keeps what `ears.rs` knows and what Swarm said last, in memory only. It takes the default microphone and loudspeaker each time, and does not notice if these are others by then: it learns them anew as in a talk that goes on.
- Before this 31 of 36 were as they were said after Escape, 15 of 36 and 2 of 12 after leaving, and 84 and 81 of 90 in the first answer.
- The beginning of a word alone can seem to be like what is played, so the first time an echo counts only if both halves of a third of a second are like it. Before that the last step of AEC3 is not used: it takes the person's words away as long as it does not know the echo.
- Until the echo is found, and after the person's words stopped Swarm, what begins after a pause waits for a third of a second. If it is like what was played it is Swarm's, and else all of it goes on.
- A guess that was given to the person stays theirs when Swarm stops for it. Before, "three" was dropped and only "four" arrived.
- If the person stops an answer that has said at most five words, each of these that comes in time is Swarm's, once, also alone between the person's words. The word in which it was stopped counts too: the loudspeaker still says its beginning. The price is a word that the person says just then as well: "you" and "the" in 2 of 72.
- Before this 15 of 36 were as they were said as an answer begins, 18 of 36 with one word first, and 0 of 28 in the last line.

What is still wrong:

- One word at the beginning that Swarm also said lately is taken for Swarm's: "I" think, "is" there.
- When an answer has just begun, a word of theirs can be missing (9 of 72): some are not heard, and some are taken for Swarm's.

### Swarm speaks first

`examples/over/opens.rs` has voice mode just opened and nobody has said anything, as when an open question is read first. The echo is 0.78 or 0.985 seconds late. Nobody speaks for 14 seconds, or somebody says "The second one looks much nicer." 0.4 to 5.5 seconds after the first echo, 28 times each.
"Second" is the word that answers the question. In the last column Swarm does not listen while it speaks, and it should notice that somebody spoke.

| | "second" arrived, before | now | silent for its own voice while nobody speaks, before | now | own words sent | told that they were not heard: somebody spoke, nobody did |
| --- | --- | --- | --- | --- | --- | --- |
| echo -34, person -23 | 22 of 28 | 27 of 28 | 60 times in 28 | 0 | 0 | 28 of 28, 0 of 28 |
| echo -34, person -30 | 19 of 28 | 24 of 28 | 60 times in 28 | 0 | 0 | 28 of 28, 0 of 28 |
| echo -51, person -37 | 27 of 28 | 28 of 28 | 43 times in 28 | 0 | 0 | 28 of 28, 0 of 28 |
| echo -60, person -37 | 25 of 28 | 26 of 28 | 0 | 0 | 0 | 28 of 28, 0 of 28 |

- The echo was gone by 30 decibels and its delay was known. What was missing is how loud the person speaks: until they had spoken they were taken to be as soft as silence, so what was left of Swarm's voice, and the noise in its pauses, seemed to be a voice.
  For the same reason the echo counted as unknown for 10 seconds, and no word was the person's. Now they are taken to be at `USUAL`, -40, until they are heard, also over Swarm. With -35 or -45 it was the same, with -52 Swarm was silent 14 times.
- In 20 seconds it was silent 80 times in 28 with an echo of -34, and did not listen any more in 22 of them.
- "The" is often missing in front of "second", because Swarm says that word too. Words in the first half second can still be lost without a sign: twice with an echo of -60.

## Files in a message

Drop files on a thread, an agent or the companion, or paste a copied picture or copied files. They wait at the box, a picture as a small
one, and go with the next message, also without text. See "Files in messages" in [docs/api.md](../docs/api.md).

- **What the model gets** is said before sending, and changes with the model. The app takes that from `takes` and has no list of its own. What the model does not get goes along as a file.
- **On this PC** only the place of the file is sent. What was pasted, and everything for another computer, is brought there first. Until all of it is there nothing leaves the box, and what arrived is not brought again after a failure.
- **Files and words stay together**: in another chat, after a failed message, and when a newer build takes over.
- An answer to a question and voice mode take no files. They stay at the box for the next message, and it says so. The same with a Swarm that is too old.
- A folder cannot go along, and a message has at most 20 files.

## A web page in the window

`src/page` shows a web page as it really looks, in any part of the window. The app has it [beside a chat](#files-beside-a-chat), where `Paper` in `src/beside.rs` gives it its files, and `shot` gives [the card of a page](#answers) its picture; `examples/page` shows it alone:

    cargo run --release --example page                      a page with a form, scripts and a style.css beside it
    cargo run --release --example page -- walls.html        a page that tries what it must not reach
    cargo run --release --example page -- plan.html FOLDER  another one, with all that lies beside it

The Chrome of this PC draws the page without a window of its own, and the app paints the picture like anything else. So menus go over it, and it is the same with X11 and Wayland.
The mouse and the keys go to Chrome. A webview of the system would be a window of its own: it covers menus, does not work in a GPUI window with Wayland, and has to be installed.

- **Use.** Make one `Page` for a place and give it a box. A `Site` has a name, the path of the page, and a function that gives each file by its path. That one runs on threads of its own, so it can ask a server.
  `show` puts a new state in place of the old one: the same page stays where it was scrolled to. Chrome runs from when the box is first painted until the `Page` is dropped. One that is only hidden keeps its Chrome.
- **Needs** Chrome, Chromium, Brave or Edge, not as a snap. If there is none, if it breaks, or if a page hangs for 5 seconds, the place says so with **Try again**, and the app goes on.
- **Costs.** No library is added. Chrome takes 350 to 420 MB, and the first picture about a second. When nothing moves, Chrome used less than 1 % of a processor. A page that moves all the time is a new picture up to 30 times a second:
  60 % of one for Chrome, and on software graphics two processors for the app.

**A video** uses the same Chrome with the same wall. The page is then `src/video.html`, which the app wrote, and `src/video.rs` gives it the pieces. Two things are different for it: Chrome is told
where the sound of this PC is (`XDG_RUNTIME_DIR` and `PULSE_SERVER`), and its pictures are JPEG, which is quicker. A page from a file never gets either.
With 1280 x 720 at 30 pictures a second, in a place 510 wide on software graphics, all 30 arrived. Chrome took 410 MB and half a processor, the app 200 MB and 2.6 processors. With a graphics card that was not measured.

**The wall**, in `src/page/chrome.rs`:

- The app and Chrome talk through two pipes, so there is no port. Chrome ends when they close, also if the app is killed.
- Chrome gets an empty profile and home folder in the temporary folder, which only this user can open, and no screen, keyring, clipboard or variables of the app. The folder goes with it; after a kill, with the next page.
- No name and no number has an address for it, but those in `LIBRARIES`: ten places that give libraries and letters to everybody, such as jsDelivr, unpkg, cdnjs, Tailwind and Google Fonts. So pictures and data from elsewhere on the internet are
  missing, and what is typed into a page cannot be sent to anybody. Besides, the app sees each request and refuses the others. WebRTC is off, and camera, microphone, place and downloads are refused.
- Files come only from the function of the site, and never from above its folder.
- A link opens in the normal browser within a second after a click or Enter, once for each. One that leads to this PC or into a home network by its address or name is not opened, and the app says so.
  A public name that somebody gave a private address is not noticed, as with any link on the web.
- Chrome's own sandbox stays on. Whoever breaks out of that is on this PC as you, as with any page in a browser.

What is not there:

- The calendar, the colors and the suggestions of a field open in no window: a day can be typed, a color cannot be chosen. The list of a `<select>` is drawn by the app.
- A right click, choosing a file, tooltips, printing, sound, and a field for `prompt()`, which gets its usual text.
- Pasting puts in text as if it were typed, so a page gets no `paste` event.
- What a page keeps in the browser is gone when Chrome ends.

It was tried with Chrome 159 on software graphics: X11 at 1, 1.5 and 2 dots for a pixel, and Wayland at 2.

## In a fresh copy

From nothing, Cargo builds the app's libraries for minutes and fills gigabytes, in every copy.
`libs.sh` puts them into `target` already built, so that only the app is left to build. An
environment for agents that work on Swarm has

| | |
| --- | --- |
| Setup | `bash app/libs.sh` |
| Check | `go build -o app/target/release/swarm ./cmd/swarm && go vet ./... && cd app && cargo build --release` |
| Variables | `CARGO_PROFILE_DEV_DEBUG=line-tables-only`, `GOFLAGS=-trimpath` |

- The libraries are for `cargo build --release`, `cargo build`, `cargo test` and `cargo check`. They
  are built once, which takes minutes, and kept in `~/.cache/swarm-app-libs`: about 5 GB for each
  state of `Cargo.lock`, `Cargo.toml`, `patches`, `libs.sh`, compiler and variables. When a new
  one is built, those that no copy asked for in a week go. The folder can be deleted at any time.
- Copies share the libraries as hard links, and never the app. Your own `target` is not touched.
- With the first variable debug builds are smaller. With the second, Go builds the same code only
  once for all copies.
- Cargo builds GPUI again, for about a minute, when the files in `patches` are new on the disk: after a
  change there, and after Swarm made a copy small and filled it again. `bash app/libs.sh` puts it right.
- This needs the programs of GNU, so it is for Linux.

| File | What it does |
| --- | --- |
| `src/swarm.rs` | the connection: requests, the live stream, the program `swarm` |
| `src/here.rs` | Swarm on this PC: whether it runs, is on its way or is gone, and starting it once |
| `src/remote.rs` | the way to servers: through Swarm on this PC, or through the program `swarm` that the app starts for it |
| `src/place.rs` | where a Swarm is, and the small file with what the app keeps |
| `src/state.rs` | what the app knows of one Swarm and can do there; no screen has knowledge of its own |
| `src/computers.rs` | all of them together: what is asked over all computers is answered here |
| `src/theme.rs` | the themes: colors, corners, lines and a font. A new one is one more line there. `own` makes one from the three colors of a person, and says how clear each has to be |
| `src/fonts` | the two fonts that the themes use, Lato and JetBrains Mono, unchanged, with their licenses. They are built in and are drawn also where the computer has another version of them. Letters that they lack, such as Hebrew, Chinese or emoji, come from the fonts of the computer |
| `src/kit.rs` | small parts |
| `src/chat.rs` | the conversation, and the box to write in with the model |
| `src/reading.rs` | where you are in the conversation: at the end it follows, further up the text stays in place |
| `src/leads.rs` | where a click on text leads: a page, or a file of this PC |
| `src/select.rs` | text that wraps, and in a thread can be selected with the mouse and copied |
| `src/select/menu.rs` | the small menu at the mouse in such a text, and how any such menu is drawn |
| `src/bidi.rs` | a line with Hebrew or Arabic in it: where it wraps, and the order in which it is seen |
| `src/voice.rs` | hearing and speaking with one Swarm after the other, without any window |
| `src/sound.rs` | the microphone and the loudspeaker: `src/sound_linux.rs` with ALSA, `src/sound_other.rs` says that there is none |
| `src/written.rs` | what in an answer is a block of code, a table or a link, for showing it and for reading it aloud |
| `src/table.rs` | a table, as columns or as a list |
| `src/aloud.rs` | what of an answer is said |
| `src/unmarked.rs` | a short text without the signs of Markdown, such as a question in a notification |
| `src/growing.rs` | what of an answer can be said while it is still written |
| `src/heard.rs` | which letter of a text that is read aloud is heard now, and how loud it is |
| `src/deep.rs` | takes the offset and the rumble out of what a microphone gives, once, for all who use it |
| `src/echo.rs` | takes what the loudspeaker plays out of what the microphone hears, with WebRTC's AEC3 in Rust |
| `src/ears.rs` | what the microphone of voice mode hears: whether that is the person, when they pause, and when they talk over Swarm |
| `src/louder.rs` | how loud Swarm's own voice can be in the microphone at each moment: what is louder is somebody else |
| `src/over.rs` | whether somebody who talks over Swarm wants it to stop. It knows only words |
| `src/reel.rs` | the sound of an answer on its way to the loudspeaker: loud, softer, silent, and from where it goes on |
| `src/own.rs` | which of the words that were heard are the person's and not Swarm's |
| `src/spoken.rs` | what a talk looks like. It is given the words, how loud it is and whose turn it is, and knows no thread |
| `src/turns.rs` | voice mode: whose turn it is, and when it goes on. It knows no window, no thread and no sound |
| `src/finished` | how sure it is that somebody has finished speaking, and whether a sound is a voice |
| `examples/finished.rs` | asks that for `bench/finished`; not part of the app |
| `src/asked.rs` | questions in voice mode: which one is asked when, and whether what the person says answers it. It knows no window, no sound and no model |
| `src/mode.rs` | voice mode in the window: the thread, the box, the microphone and the voice do what `src/turns.rs` says |
| `src/talk.rs` | the microphone in the box, reading an answer aloud, and what is wrong with them |
| `src/hotkey.rs` | the keys that work from any program, the command for a desktop that gives none, and the one place that decides what they do, `App::key`: `src/hotkey_x11.rs` with X11, `src/hotkey_other.rs` where there is none |
| `src/request.rs` | one request to the companion while a key is held: hearing it, sending it and reading the answer, with `src/turns.rs` |
| `src/tail.rs` | when the last words of a request are there, however late the microphone is |
| `src/pill.rs` | the small sign of that over all programs, which never has the keyboard |
| `src/home/keys.rs` | the keys in the settings |
| `src/onboarding.rs` | the first start, a page for each question |
| `src/found.rs` | its page with the repositories, and the cards for projects that a thread suggests |
| `src/played.rs` | a sound from the folder for files: reading the WAV, its card with the button, and playing it |
| `src/providers.rs` | connecting, changing and removing a provider on one computer |
| `src/shown.rs` | scrolls so that what was opened is in view |
| `src/signin.rs` | waiting for the browser after a sign-in on a page, of a provider or an MCP server |
| `src/permit.rs` | Auto or Bypass, and the commands that wait for you |
| `src/chrome.rs` | that a thread asks for your Chrome or uses it, ending that, and adding the plugin |
| `src/named.rs` | the computer at the buttons of a command and at the choices of a question, so that it is in sight before a click |
| `src/questions.rs` | questions and "What next" above the box, and whether the box holds an answer or a message, in `box_goes` alone |
| `src/seen.rs` | a button that comes up in the place of something else, and takes no click before it was in sight for 0.8 seconds; and since when each command that waits for your OK is in sight |
| `src/given.rs` | the commands that an AI gives you to run, above the box: the block, and the click that runs one |
| `src/terminal.rs` | which terminal program this PC has, and opening it with such a command. It knows no window |
| `src/home` | the main screen: threads on the left, the open one in the middle, its agents on the right; automations, usage and settings |
| `src/home/computers.rs` | the list of computers, adding and removing a server |
| `src/home/providers.rs` | the list of providers, and the field for a key |
| `src/mcp.rs`, `src/home/mcp.rs` | the MCP servers of one computer: the list and what the person does with one, and its part of the settings with the form |
| `src/home/models.rs` | choosing a model and its effort, with a search: in the settings, and from the box to write in |
| `src/home/bypass.rs` | the button for Auto or Bypass beside the model, and its list |
| `src/home/own.rs` | making, changing and deleting an own theme, and the font |
| `src/home/character.rs` | the page where you choose what the companion looks like |
| `src/home/left.rs` | the left side, also folded away: how it stands, what waits for you, the automations, and the names that lead to the pages |
| `src/home/does.rs` | the menu of a line: stop, archive, pin, and removing a server |
| `src/home/today.rs` | what works now, what today cost and what was done, at the left |
| `src/home/list.rs` | which threads there are and which of them work, the open list of them, and the archive |
| `src/bar.rs` | the bar, the edges and the icon of the window, where the desktop leaves them to the app |
| `src/icons.rs` | the small pictures on buttons |
| `src/look.rs` | theme, font and own themes as Swarm keeps them: following what is changed there, and sending what the person changes here |
| `src/logo.rs` | the logo in the colors of a theme: they follow from its areas and its accent, so any theme has a fitting one |
| `src/logo` | the shape, the light and the depth of the logo in each size that `mark` in `src/logo.rs` draws, also for dense screens (`-2x`). Their blue is not seen in the app |
| `src/home/goals.rs` | the goals of all computers above the conversation of the companion, and the form for one |
| `src/learned.rs`, `src/home/learned.rs` | what the companion learned by itself, the picture, the diary and the notes on its own work: getting and changing it, and its part of the settings |
| `src/home/voice.rs` | who hears and who speaks, in the settings |
| `src/beside.rs`, `src/home/beside.rs` | the files of the open chat, and the one that is shown beside it |
| `src/attached.rs`, `src/cover.rs` | the card of a file in a conversation, and the small picture on that of a web page: when it is drawn, and where it is kept |
| `src/dropped.rs` | files that are dropped or pasted: where they go while they are held over a chat, those at the box, and bringing them to another computer before they are sent |
| `src/sent.rs` | what a model takes, what a message says of its files, and the way of a file to a Swarm. It knows no window |
| `src/document.rs`, `src/picture.rs` | what a text or a picture from a file looks like |
| `src/video.rs`, `src/video.html` | a video from a file: how it gets to Chrome, and the page that plays it |
| `src/home/sides.rs` | the panels beside the middle: folding, moving, widening |
| `src/world.rs` | projects, threads, agents and what was used, on one computer |
| `src/example.rs` | the made-up busy day, only for `--try` |
| `src/text_input.rs` | the text field |
| `src/release.rs` | newer releases of Swarm: the line at the left, its part of the settings, and what becomes of a click |
| `src/update.rs` | a newer build of the app: seeing it, and going over to it |
| `libs.sh` | the libraries for a fresh copy, already built |
| `src/avatar.rs` | the avatar of the companion: its states and how it moves |
| `src/character.rs` | the character that is worn: choosing, changing, copying and pasting it, and keeping it in Swarm |
| `src/companion.rs` | the companion: its icon, its conversation, its state, its name and how loud each voice is |
| `examples/over` | measures `src/ears.rs`, `src/over.rs` and `src/reel.rs`; not part of the app |
| `src/page` | a web page in a part of the window: the view, the Chrome that draws it with the wall around it, `shot.rs`, which takes one picture of a page, and `beside.js`, which runs beside the page |
| `examples/page` | shows it, with a page that tries what it must not reach; not part of the app |
| `src/design.rs`, `src/looks` | reads a character, has it checked and made, and draws pictures of it; the eighteen of Swarm |
| `examples/designs.rs` | tries bad designs, measures the characters and makes pictures of them; not part of the app |
| `examples/avatar.rs` | shows `src/avatar.rs` in all states, and measures it; not part of the app |
| `examples/echo.rs`, `examples/own.rs` | measure `src/echo.rs` and `src/own.rs`; not part of the app |
| `patches` | GPUI 0.2.2 and two libraries of it, with a small fix each, and in GPUI the drawing of the avatar, and on Wayland no blurred windows and that GNOME draws no bar; see `Cargo.toml` |
