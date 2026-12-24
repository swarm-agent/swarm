# The app

Swarm in a window: Rust and [GPUI](https://gpui.rs). It is one client of the
[API](../docs/api.md) and keeps nothing itself; if Swarm is not running, it starts it.

    cargo build --release
    go build -C .. -o app/target/release/swarm ./cmd/swarm
    ./target/release/swarm-app

`--try` opens a new, empty Swarm that is gone when the window closes, with a bar at the
bottom to go through the versions of the first start, begin again, see it without a
login, and switch between light and dark. It looks in your real home folder, or the one
given with `--home`. Agents that are started there do real work, in copies.

| File | What it does |
| --- | --- |
| `src/swarm.rs` | the connection: requests, the live stream, starting Swarm |
| `src/state.rs` | what the app knows and can do; no screen has knowledge of its own |
| `src/kit.rs` | colors and small parts |
| `src/chat.rs` | the conversation and the box to write in |
| `src/onboarding.rs` | the first start, in three versions made of the same parts |
| `src/home.rs` | the screen after it |
| `src/text_input.rs` | the text field |
| `patches` | two libraries of GPUI 0.2.2 with a small fix each; see `Cargo.toml` |
