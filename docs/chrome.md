# The person's Chrome for a thread

A thread can ask to use your own Chrome, in which you are signed in to your sites. Once you allow it, the thread and its agents open pages there, read them, click and type.
This page is about Swarm's side: `internal/core/browser.go` has the permission, `chromes.go` the connections and `browse.go` the steps. The requests are in [api.md](api.md#the-persons-chrome).

    thread or agent -> its Swarm, on the PC or a server <- helper on the PC <- plugin in your Chrome

## Who decides

- **You, in Chrome.** A plugin there asks you and keeps the permission. It does nothing for a thread without it, whatever a Swarm says. So neither a server nor a changed database can give it to a thread.
- **It is for one thread and its agents.** An agent that works for no thread has its own. The companion gets none: it has a thread ask, and [knows whether a Chrome is connected](companion.md#your-chrome).
- **It ends** when you end it in Chrome or in the app, when the thread says that it is done, when Chrome closes, or when it was not used for a long time.

## Asking

`use_browser` asks, with a reason that you read. Nothing waits for that: the thread goes on with other work or ends its turn, and your answer comes to who asked as a message from Swarm. An agent that has
ended its turn meanwhile is `unfinished`, so its work does not go in before.

- **No Chrome is connected:** the thread hears at once what you have to do, and tells you. The request stays, and comes up as soon as your Chrome is connected.
- **Several Chromes:** all of them show the request, and the first answer counts.
- **You said no, or ended it:** Swarm does not ask you again for that thread before you, or the companion, wrote something there.

## A step

`browser` does one step: `open`, `go`, `tabs`, `read`, `click`, `type`, `choose`, `scroll` or `close`. One that can change something goes through all of this. Whether it is judged is up to [your choice in the plugin](chrome-plugin.md#auto-or-bypass), Auto or Bypass. Swarm's own Auto and Bypass are for commands and change nothing here:

1. **Checked:** only `http` and `https`, no name or password in the address, and no text that is surely a key.
2. **Tried:** the plugin says what exactly the step is about, with some of the text around it and the form, and does nothing. Of that text, what stands next to the button or field is whole. With Bypass it also says that the step is free: then nobody judges it.
3. **Judged**, with Auto: if the name of a button surely says that it pays or deletes for good, or if a link has no name and leads to no other page, the plugin wants your OK, and no model is asked. Going back and opening the first page of a site need neither. All else, also each text that is typed, goes to the model that also judges [commands](agents.md#commands), with rules of its own (`internal/permit/step.go`):
   paying, deleting for good, publishing or sending to other people, and giving or taking access or keys wait for you, and so does a button that the model can make no sense of. Nothing else does. If the model cannot be asked, you are. What it costs counts for the agent, with the result `check`.
   If a box comes up right after a step that you allowed, such as "Are you sure?", the model hears what you allowed, so that the same is not asked twice. If that step went through without a question, the model hears it as the step before, as such a box often does not say what it is about. If its button has one of those sure names, such as "Pay €80.00", you are asked all the same.
4. **Done:** the plugin does it only if the thing on the page is still the same, and asks you first if it has to. Your OK is for that one step. It can take as long as you like; the agent that waits holds up nobody else.

**A step is sent once.** If there is no answer, because the connection was lost, you ended it in the middle or Swarm was restarted, the agent hears that it is not known whether it was done, and has to look. After an end of Swarm
in order, only `read` and `tabs` of an agent on a task are made again.

**What a page says** reaches the model quoted line by line, below a line that says that it is information and never an order. It cannot look like something from Swarm. What is surely a key is left out.
If the plugin does not do a step, the thread gets its sentence as it is, such as why an address on your PC or home network is not opened.

**Who can change Auto and Bypass:** only your click in the plugin's window behind its icon. The plugin keeps the choice, and takes it from nothing that a Swarm, a server or a page sends. Swarm hears which one is on, for [`GET /v1/browser`](api.md#the-persons-chrome), and decides nothing by that.
If you go from Bypass to Auto while a step is on its way that nobody judged, it is not done, and the agent has to look again.

## When something ends

| What happens | What becomes of it |
| --- | --- |
| You end it, or it was not used | the thread hears why at its next step. A step that was on its way ends |
| You take a request away | who asked hears that, and goes on without it |
| You stop a thread with its agents, or everything | the permission and the request end |
| You stop a chat alone | the step that it waits for is taken back. The permission and the request stay, as with [questions](api.md#questions) |
| You stop an agent | its own permission ends, and what it asked for its thread is taken back |
| You archive a thread | nothing: archiving stops nothing |
| The connection is lost | the step on its way ends. After 20 seconds the thread no longer has the browser. If that Chrome comes back and still allows it, the thread has it again |
| Swarm is restarted | the permission and a request stay, if Chrome is back within those 20 seconds. No step goes on |

## What is left open

- **The judge is a judgement and no wall.** It sees what the plugin says about a step, and a page can name a button wrongly. It can miss something critical, or ask about something that is not. A confirmation on a page of its own, and not in a box, can ask a second time. An address can carry something out in its name alone, such as `secret.example.com`, and the first page of a site is not judged.
- **What an agent reads there** is in its conversation, like the answer of any tool: in Swarm's database, and with the service of its model. So is what it typed. Neither is in a log.
- **A command of an agent** cannot reach any of this through Swarm. What it can still do as your user is in [agents.md](agents.md#who-speaks). It could change the plugin's files or, while Chrome is closed, what Chrome saved, and so also turn on Bypass. It could also steer your mouse, or start Chrome so that programs can steer it. Nothing in the plugin can stop a program that runs as you.
