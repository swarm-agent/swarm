# Your Chrome for a thread: the plugin

A thread can ask to work in your own Chrome, where you are signed in. The plugin asks you, does what the thread wants in tabs of its own, and ends it when you say so.
What Swarm does on its side is in [chrome.md](chrome.md).

## Installing

On the computer where your Chrome is, also if your threads run on a server:

1. Run `swarm chrome` in a terminal, or use the settings of the app. It writes the plugin to `~/.swarm/chrome`, and lets Chrome start its helper for you alone.
2. Open `chrome://extensions` and turn on "Developer mode" at the top right.
3. Click "Load unpacked" and choose the folder. It is a hidden one: click Home on the left, press Ctrl+L and paste the path. On a Mac press Cmd+Shift+G and paste it.
4. Pin Swarm behind the puzzle piece beside the address bar, to see when it is in use.

That is once for each Chrome profile. The plugin connects by itself from then on, and gets a newer version by itself when Swarm has one and no thread uses it. Click its icon to see which computers it is connected to, and what is wrong if one is not.

It works with Chrome and Chromium from version 120 on, on Linux and Mac. A Chromium from a snap or a Chrome from Flatpak is shut off from other programs, so it cannot start the helper. If you install another Chrome later, or start one with
`--user-data-dir`, it does not know the helper: for the first run `swarm chrome` again, for the second copy the file `NativeMessagingHosts/dev.swarmagent.chrome.json` into that folder.

## Allowing

- **A window opens** when a thread asks. It shows the computer, the thread and its reason. If you close it, that is no answer: the request waits behind the icon, which shows `?`.
- **The first time Chrome asks too**, whether Swarm may read and change pages. The plugin gives this right back whenever no thread uses it, and takes it again when you allow one. Chrome can ask again after a restart or a new version of the plugin.
- **It is for this one thread and its agents.** They see only the tabs that they opened since you allowed it, which are in a group named "Swarm: …". A tab that you put into the group stays yours. If you take a tab out of the group, it is yours again.
- **One step can need its own OK.** The plugin asks before a form is sent, a file is downloaded, or something is clicked whose name says buy, send, delete and the like, in English and ten other languages. Swarm judges each step as well and can want your OK for more. The window says what would happen, where, and what is in the form.
- **Passwords, cards and codes** stay yours. Their fields are never read out and never filled in by an agent. Do that yourself in the tab, then let the thread go on. It also does not choose files.

## Addresses on this computer and in your network

A page on your own computer, your router or another device at home may trust whoever sits in front of it. So:

- **A thread on another computer never gets to one.** Chrome itself stops the request before it goes out: when the thread opens it, by a link, a form, a script of the page, a redirect or in a frame. If a tab ends up there all the same, it is closed and nothing of it is read.
- **A thread on this computer asks you first**, once for each address with its port, such as `localhost:3000`. That holds as long as the thread has your Chrome.
- **What counts:** `localhost`, all addresses of private networks and of this computer however they are written, those of Tailscale, names without a dot, and names that end with `.local`, `.localhost`, `.internal` or `.ts.net`.
- **A public name can lead there too.** Before a thread opens an address, the helper looks the name up on your computer. If it leads there, a thread on another computer is refused, and one on this computer asks you first, as above. Nothing goes out before you allow it. The lookup comes after your OK for the step, if it needs one, and takes three seconds at most.
- **What the lookup misses** shows only when the first answer comes: a name that cannot be looked up, one that changes its address, and one behind a link or a redirect. One request has gone out by then, and scripts of that page can have begun. Nothing of it is read, the tab is closed or waits for you, and from then on the name is stopped like the others.
- **With a proxy** on this computer or in your network, every page seems to come from there. Then a thread on another computer can open nothing, and one on this computer asks you for each site.

## If a page does not load

The thread hears that it did not load, and why, such as "the name was not found" or "Chrome does not trust the certificate of the site". This holds when it opens an address and when a click leads to one. The tab stays, so you can see it too. If a site has not answered after about 12 seconds, the thread hears that, and can look again later.

## Ending

While a tab is in use it has a blue edge and a bar with "End". The icon shows `on`; click it and then "End" for the thread. Either ends it at once, also in the middle of a step. What the page had already begun is not taken back.

It also ends when the thread is done, when Chrome closes, after 30 minutes without use, or from the app. The tabs stay, and are yours. Their group goes, also for a tab that you put into it: they are normal tabs again.

Chrome saves each tab group by itself and shows it as a button in the bookmarks bar. That button goes with the group:

- **When the use ends**, or the last tab of the thread is closed. If you close that one yourself, Chrome can ask whether to delete the group: say yes.
- **If Chrome was closed or the plugin loaded anew during use**, as soon as the plugin runs again and the tabs are open again.
- **If the tabs did not come back**, or you closed their whole window during use, the button "Swarm: …" stays, as no plugin can reach a group that is not open. Click it: its tabs open, and the button goes. Or right-click it and delete the group. The same right-click removes buttons named "Swarm (ended)" from earlier versions.

## Removing

Remove Swarm in `chrome://extensions`, and run `swarm chrome off`.

## What it cannot do

- Its clicks and keys come from a script, and a few sites take only those of a hand. Pages that work only by dragging or drawing do not work either.
- Its tabs stay behind yours. Some pages load more only while one looks at them: bring the tab to the front then.
- A link for a new tab opens in the same one, and a page cannot open windows of its own. So signing in through such a window is for you.
- Its rules go by names, and a page can name a button wrongly. They are a second look beside that of Swarm, and no wall.
- What agents read there is in their conversation, and goes to their model.
- Chrome has no right for single tabs. So while a thread has your Chrome, the plugin could reach all pages. It uses that only for the tabs of the thread.

## How it is built

    chrome/           the plugin
      background.js   hears a Swarm and the person
      threads.js      who has the permission; ending it
      addresses.js    which addresses are barred, and the rules for Chrome
      steps.js        one step, from the check to the answer
      loads.js        whether a page came, and why not
      page.js         what runs inside a page
      asking.js       the window that asks, and its queue
      helper.js       the line to the helper
      icon*.svg       what the icons are drawn from, and how; not in the plugin
    internal/chrome/  the helper, and installing

- Chrome starts the helper, `swarm chrome-helper`, for this plugin alone, by its ID. It opens no port. It connects to the Swarm here and through it to those on servers, or holds these connections itself while none runs here.
- Whose thread it is comes from the connection, never from what a Swarm sends.
- The permission is only in Chrome's memory. The right to pages is `optional_host_permissions`. `declarativeNetRequestWithHostAccess` stops barred requests and `webRequest` shows which address answered and why a page did not load; neither can do anything without the right to pages, and neither adds a warning.
