# Privacy: the Swarm extension for Chrome

This page says what the browser extension "Swarm" does with your data. It connects your Chrome with Swarm, a program that you run on your own computers and that lets AI agents work for you.

**In short:** the extension does nothing on websites until you allow an agent to use your Chrome. What agents then read there goes to your own Swarm, and from there to the AI service that you chose in it. The makers of Swarm get none of it: the extension has no ads, no analytics and no server of theirs.

## What it handles, and when

Only while you allow a thread, which is one conversation with its agents, to use your Chrome, and only in the tabs that this thread opened:

- **What a page says:** its visible text, its title, and the names of buttons, links, lists and fields. That can be personal, such as messages, names, or money and health matters, if the thread opens a page that shows them. You are signed in there as always.
- **What is in form fields**, also what you typed there yourself in these tabs. For fields that it recognizes as being for passwords, payment cards and one-time codes it only says whether they are filled in. It recognizes them by how the page describes them, so a badly made page can mislead it. A code or a card number that stands on a page as ordinary text is read like other text.
- **Addresses of these pages.** Before one leaves the extension, sign-in names, the part after `#`, and long random parts that look like keys are taken out as far as it recognizes them.
- **What the agent does there:** what it clicks, types and chooses.

It does not read cookies, saved passwords, bookmarks or your browsing history, and takes no pictures of pages.

While a thread has your Chrome, Chrome's permission covers all websites, as there is none for single tabs. Chrome then also tells the extension about tabs and network requests that are not the thread's. It uses them for nothing, keeps nothing of them and passes nothing of them on. When no thread uses your Chrome, the extension gives this permission back.

## Where it goes

1. **To Swarm's helper on your computer.** Chrome starts it, and no website can reach it.
2. **To the Swarm whose thread you allowed:** on this computer, or on another one that you connected yourself, through an encrypted SSH connection. The window that asks you names the computer.
3. **To the AI service that you chose in Swarm**, such as Anthropic for Claude: what an agent reads and does in your Chrome becomes a part of its conversation, and a model can only work with what it is sent. With Auto, Swarm also sends a model what a step would do before most of them, to find out whether you have to be asked first. It gets the text that an agent wants to type, the address to open, the address and title of the page, some of the text around the button or field, the names and contents of the form around it, what was done right before a box came up, the title of the task and why the thread wanted your Chrome. Of passwords, cards and codes that the extension recognizes it only says whether they are filled in. With Bypass this is not sent. That service handles this by its own terms and privacy policy.
4. **To the websites themselves**, when an agent opens pages, types or sends something there, as if you did it.

Before an agent opens an address, the helper looks its name up with the name service (DNS) that your computer uses.

Nobody else gets it from the extension. It is not sold, not used for ads, and not used to judge whether somebody gets credit.

## What is kept

- **In Chrome:** whether you chose Auto or Bypass, a random number that tells this Chrome from others, and the names of up to 50 tab groups that the extension made, which contain the beginning of the title of a thread. Until Chrome closes, also which threads are allowed, with their titles and tabs, and which addresses on your own network you allowed or turned out to lead there.
- **In Swarm:** what agents read and did is in their conversations, in the folder `~/.swarm` on the computer where they work. Swarm does not encrypt it itself. It stays until you delete that folder; there is no button yet that deletes a single conversation.
- **At the AI service:** as its own terms say.

## What you decide

- Nothing happens on a website before you press **Allow**, for each thread.
- With **Auto**, which is on until you choose, a step that pays, deletes for good, publishes or sends something to other people, or gives or takes access or keys waits for your OK, as far as this is recognized. Other steps do not, also if they send a form. With **Bypass** no step waits. You change that in the extension's window.
- **End** in the extension's window or on the page ends it at once. It also ends when the thread is done, when Chrome closes, or after 30 minutes without use.
- Removing the extension in Chrome deletes what it kept there. The conversations in Swarm stay.

## Limited use

The use of information received from Google APIs will adhere to the Chrome Web Store User Data Policy, including the Limited Use requirements.

## Changes and contact

If the extension begins to handle data in another way, this page changes with it, and the extension has to say so. Its history is public in the repository of Swarm.

Contact: not set yet. It has to be filled in before the store links to this page.
