# The plugin in the Chrome Web Store

The plugin is not in the store yet. This page says how its package is made, and what has to change in Swarm before the plugin from the store works. Until then it is loaded as in [chrome-plugin.md](chrome-plugin.md).

## The package

    go run ./cmd/chromestore FOLDER

It writes `swarm-chrome-VERSION.zip` into that folder, and uploads nothing. In it are exactly the files that are built into Swarm, with one difference: `key` is taken out of `manifest.json`. That line gives the plugin that is loaded unpacked its fixed ID, and the store signs with a key of its own.

- **Each upload needs a higher `version`** in `chrome/manifest.json` than the one before.
- **`description`** there is the short description in the store, with at most 132 characters. It can only be changed with a new package.
- **What the plugin does with data** is in [chrome-privacy.md](chrome-privacy.md). Who changes that in the plugin changes the page too, and the answers in the store.

## The ID from the store

The store gives the plugin another ID than the one it has unpacked. It is known after the first upload, before anything is submitted: in the Developer Dashboard, on the tab Package of the item.

**Swarm does not know that ID yet**, so the plugin from the store cannot connect. A later change has to put it in:

| Where | What |
| --- | --- |
| `chrome/chrome.go` | the ID from the store, beside `ID`, which stays for the unpacked plugin |
| `internal/chrome/install.go`, `Install` | `allowed_origins`: Chrome lets only these IDs start the helper |
| `internal/chrome/helper.go`, `Help` | `from`: the helper itself refuses every other one |
| `internal/chrome/helper.go`, `Help`, `internal/chrome/over.go`, and `background.js` | `newer` and `refresh` write the plugin's folder anew and load it again. That is for the unpacked one: the store updates its own |
| `chrome/helper.js`, `plain` | says to load the plugin from a folder |
| `internal/chrome/install.go`, `cmd/swarm/chrome.go`, `app/src/chrome.rs`, `internal/core/browser.go` | how the person installs it |

Who has registered the helper before that change has to do it again, as Chrome reads the allowed IDs from the file that `swarm chrome` wrote.
