# The app

Swarm in a window: Rust and [GPUI](https://gpui.rs). It is one client of the
[API](../docs/api.md) and keeps nothing itself; if Swarm is not running, it starts it.

    cargo build --release
    go build -C .. -o app/target/release/swarm ./cmd/swarm
    ./target/release/swarm-app

`--try` opens a new, empty Swarm that is gone when the window closes, with a bar at the
bottom to begin again, fill it with a made-up busy day, and switch between light and dark. It looks in your real home folder, or the one
given with `--home`. Agents that are started there do real work, in copies.

Both sides of the main screen fold away: Ctrl B the threads, Ctrl Alt B the agents. Ctrl N
begins a thread, Ctrl , opens the settings, Escape goes back. On a Mac it is Cmd instead of
Ctrl. How the window looks is kept in Swarm, as the setting `app`.

## A newer build

The app looks at its own program file every two seconds. When a newer build is there, it says
so in one line at the left, or below everything while the left side is folded away or on the first
start. A file that still changes, has the same in it, is older, or cannot say its `--version` does
not count. Not with `--try`: that Swarm ends with its window.

**Open** starts the new build with the same `--dir` and `--home`, tells it over a socket where the
person is, and ends the old one only when the new one shows the same: the page, the thread or
agent, the text that was not sent, and the window. What is typed meanwhile goes along. How far a thread was
scrolled does not. If the new one ends, cannot load, or takes more than 20 seconds for a step, it
is ended, and the old one says why and stays.

Swarm itself runs on through all of this, and so do the agents. That also means that a new `swarm`
beside the app is not used yet: the one that runs goes on until it is ended, and the app starts the
new one the next time it finds none running. The app does not say so.

| File | What it does |
| --- | --- |
| `src/swarm.rs` | the connection: requests, the live stream, starting Swarm |
| `src/state.rs` | what the app knows and can do; no screen has knowledge of its own |
| `src/kit.rs` | colors and small parts |
| `src/chat.rs` | the conversation and the box to write in |
| `src/reading.rs` | where you are in the conversation: at the end it follows, further up the text stays in place |
| `src/onboarding.rs` | the first start: a conversation that ends with your projects |
| `src/permit.rs` | Auto or Bypass, and the commands that wait for you |
| `src/home` | the main screen: threads on the left, the open one in the middle, its agents on the right; automations, usage and settings |
| `src/world.rs` | projects, threads, agents, computers and what was used |
| `src/example.rs` | the made-up busy day, only for `--try` |
| `src/text_input.rs` | the text field |
| `src/update.rs` | a newer build of the app: seeing it, and going over to it |
| `patches` | two libraries of GPUI 0.2.2 with a small fix each; see `Cargo.toml` |
