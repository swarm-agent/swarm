# Your Chrome for a thread: the plugin

A thread can ask to work in your own Chrome, where you are signed in. The plugin asks you, does what the thread wants in tabs of its own, and ends it when you say so.
What Swarm does on its side is in [chrome.md](chrome.md).

## Installing

On the computer where your Chrome is, also if your threads run on a server:

1. In the settings of the app, under **Your Chrome**, click **Add to Chrome**. It puts the plugin into the folder `Swarm for Chrome` in your home folder, lets Chrome start its helper for you alone, copies the address `chrome://extensions` and opens Chrome.
2. In Chrome, press Ctrl+V and Enter. Chrome opens this page for nobody but you, so no program can do that.
3. Turn on "Developer mode" at the top right.
4. Back in the app, click **Show the folder**, and drag the folder `Swarm for Chrome` onto the page in Chrome. Or click "Load unpacked" there, then Home, and choose the folder.

The app says by itself when it is connected. In a terminal, `swarm chrome` does the same as the button, but opens nothing, and says the steps. It is for the Swarm in `~/.swarm`; for another folder it is `swarm chrome --dir FOLDER`.

**More than one Swarm on this computer**, each in a folder of its own: Chrome knows only one helper, so the last click on **Add to Chrome** counts. It is for the Swarm of this PC that the app was started for, also while the app shows a server.
The Swarm in the other folder then stays at "Not connected", and its threads cannot use your Chrome, until you click the button in an app that was started for that folder. Do all steps again each time: only when the plugin is loaded anew, or Chrome is started again, does it take the new helper.

That is once for each Chrome profile. The plugin connects by itself from then on. Its icon is beside the address bar: click it to see which computers it is connected to, and what is wrong if one is not. If the icon is not there, pin Swarm behind the puzzle piece.

**Leave the folder where it is**, and leave "Developer mode" on: Chrome loads the plugin from that folder at each start. With "Developer mode" off, Chrome turns Swarm off, says that it "may be unsafe" and recommends to remove it, as it is not from the Chrome Web Store. Turn the mode on again to go on.

**Newer versions** come by themselves: when Swarm has one and no thread uses the plugin, the helper writes it into the folder, and the plugin loads itself anew. A plugin that was loaded from `~/.swarm/chrome`, where earlier versions put it, goes on working and is updated in the same way.
To move it to the new folder, do the steps above. It takes the place of the one before.

Chrome can stay open for that. A few seconds after an update has replaced the program of Swarm, the helper sees it and goes over to the new one: as soon as no thread uses this Chrome and nothing waits for your answer. The icon can show `!` for a moment.
If the new program is missing or does not start, the one before goes on, and tries again after ten minutes, or once the program is replaced again. A program that an update only tries is never taken.

**Once by hand:** a helper from a version that could not do this yet goes on with the old files after the update. Close Chrome and open it again, or click the round arrow at Swarm in `chrome://extensions`, while no thread uses it. From then on it goes by itself.

It works with Chrome and Chromium from version 120 on, on Linux and Mac. A Chromium from a snap or a Chrome from Flatpak is shut off from other programs, so it cannot start the helper. If you install another Chrome later, or start one with
`--user-data-dir`, it does not know the helper: for the first run `swarm chrome` again, for the second copy the file `NativeMessagingHosts/dev.swarmagent.chrome.json` into that folder.

## Allowing

- **A window opens** when a thread asks. It shows the computer, the thread and its reason. If you close it, that is no answer: the request waits behind the icon, which shows `?`.
- **The first time Chrome asks too**, whether Swarm may read and change pages. The plugin gives this right back whenever no thread uses it, and takes it again when you allow one. Chrome can ask again after a restart or a new version of the plugin.
- **It is for this one thread and its agents.** They see only the tabs that they opened since you allowed it, which are in a group named "Swarm: …". A tab that you put into the group stays yours. If you take a tab out of the group, it is yours again.
- **A critical step needs its own OK**, unless you chose Bypass: see [below](#auto-or-bypass). The window says what would happen, where, and what is in the form.
- **Passwords, cards and codes** stay yours. Their fields are never read out and never filled in by an agent. Do that yourself in the tab, then let the thread go on. It also does not choose files.

## Auto or Bypass

Click the icon of Swarm beside the address bar to see which one is on, and to change it. It counts for all threads in this Chrome, and stays after a restart. The window in which a thread asks for your Chrome shows it too.

- **Auto** is on until you choose. Ordinary work just happens: opening and reading pages, clicking, filling in, and sending and saving normal forms and settings. Only this asks you, in a window:
  - paying, or anything else that costs money,
  - deleting for good,
  - publishing something or sending it to other people,
  - giving or taking access or keys.
- **Bypass:** no step asks you and none is judged, not even those. A step that waits for your OK when you choose it goes on at once.

With Auto the plugin itself knows only a few names of buttons that are surely final, such as "Pay €49.00", "Place order" or "Delete forever". A model of Swarm judges nearly all the rest. So it can miss something, or ask once too often. If it cannot be reached, or can make no sense of a button, you are asked.

**What stays the same with both:** each thread asks once before it may use this Chrome, passwords, cards and codes are yours, and addresses on this computer or in your network follow [their own rules](#addresses-on-this-computer-and-in-your-network).

**Only your click there changes it.** No Swarm, server, agent or page can: the plugin takes the choice from nobody else. A program that runs as you on this computer is no longer held back by that: see [what is left open](chrome.md#what-is-left-open).

**With an older Swarm** on a server, Auto can still ask more often, as that one judges by earlier rules. Bypass works there too.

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

Remove Swarm in `chrome://extensions`, and run `swarm chrome off`. That takes away the helper and the plugin's files, whichever folder the helper was made for. What else you put into `Swarm for Chrome` stays, and the folder with it. A folder of that name that is not the plugin's is never changed.

## What it cannot do

- Its clicks and keys come from a script, and a few sites take only those of a hand. Pages that work only by dragging or drawing do not work either.
- Its tabs stay behind yours. Some pages load more only while one looks at them: bring the tab to the front then.
- A link for a new tab opens in the same one, and a page cannot open windows of its own. So signing in through such a window is for you.
- Its rules for final buttons go by names, and a page can name a button wrongly. They are no wall, and neither is the model that judges the rest.
- What agents read there is in their conversation, and goes to their model.
- Chrome has no right for single tabs. So while a thread has your Chrome, the plugin could reach all pages. It uses that only for the tabs of the thread.

## How it is built

    chrome/           the plugin
      background.js   hears a Swarm and the person
      threads.js      who has the permission; ending it
      mode.js         Auto or Bypass
      addresses.js    which addresses are barred, and the rules for Chrome
      steps.js        one step, from the check to the answer
      loads.js        whether a page came, and why not
      page.js         what runs inside a page
      asking.js       the window that asks, and its queue
      helper.js       the line to the helper
      icon*.svg       the drawings that the icons are made from; not in the plugin
    internal/chrome/  the helper, and installing

- Chrome starts the helper, `swarm chrome-helper`, for this plugin alone, by its ID. It opens no port. It connects to the Swarm here and through it to those on servers, or holds these connections itself while none runs here.
- When the program of the helper was replaced, the plugin says when it is free, the new program writes its files, and the plugin loads itself anew. With that Chrome ends the old helper and starts the new one, which connects to all computers again. See `internal/chrome/over.go`.
- Whose thread it is comes from the connection, never from what a Swarm sends.
- The permission is only in Chrome's memory. Auto or Bypass is in `chrome.storage.local`, which scripts in pages cannot open. It is changed only by a message from `popup.html`, which sends it only after a real click. The right to pages is `optional_host_permissions`. `declarativeNetRequestWithHostAccess` stops barred requests and `webRequest` shows which address answered and why a page did not load; neither can do anything without the right to pages, and neither adds a warning.
