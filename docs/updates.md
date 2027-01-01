# Updates

A Swarm that was installed ready-built looks for a newer release, loads and tries it, and says that it is there. It goes over
only when you say so. A Swarm that you built yourself does none of this: for that there is [dev mode](dev.md).

- **In the app** a line at the lower left says "Swarm 0.2.1 is there". One click on **Update** goes over, Swarm and the app.
  The settings have the same for each computer, under **Updates**. Only the app on this PC is replaced; for a server the click is for Swarm there.
- **On a server without the app**, `swarm status` says whether there is a newer one, and this looks at once and goes over:

      swarm update

Agents go on by themselves where they were: [what becomes of the work](dev.md#what-becomes-of-the-work).
Commands of agents cannot do this.

## What happens

1. At the start and then every six hours, Swarm asks GitHub which release is marked as the latest one. If that did not
   work, it asks again after half an hour. That needs no login.
2. If its version is higher than the one that runs, Swarm loads `swarm-linux-x86_64.tar.gz`. Up to v0.1.59 releases are of
   an older Swarm, and never taken. A release that GitHub does not mark as the latest, such as a pre-release, is not seen.
3. The checksum has to be right, the new programs have to start and say the right version, and the new Swarm
   [updates a copy of the database](dev.md#the-try-on-a-copy). Only then it is offered.
4. With the click it is tried on a copy of the database once more. Then everything is as [in dev mode](dev.md#what-happens): what
   runs has 10 seconds to end, and the new Swarm has to answer within 30 seconds and go on for three more. If not, the old
   one comes back with the database from before, and says why. The app opens its new version by itself.

A release that did not work here is not offered again by itself. **Try again** in the settings, or `swarm update`, does.
If it was your click, the line at the left has **Try again** too, and the reason. Once a newer release is ready, it offers that one.

Without a network, or if a download is broken, everything stays as it is. Only `swarm status`, the log and the settings say so.

## How a download is known to be genuine

It comes over https from GitHub, and its SHA-256 has to be the one in `swarm-linux-x86_64.tar.gz.sha256` of the same release. So it
arrived whole, and as it lies there. It does **not** show who put it there: both files come from the same place, and there is no
signature. Who can change a release of `swarm-agent/swarm` can change both.

## What has to be right

- The folder with `swarm` and `swarm-app` can be written to by who runs Swarm. The disk needs 1 GB and three times the size of the database.
- A systemd service needs `Restart=on-failure` or `always`, as [in dev mode](dev.md#why-nothing-gets-lost-halfway). `swarm autostart on` makes one that has it.
- If something is in the way, `swarm update` and the settings say what.

## Other ways

While dev mode is on, releases are not looked at. The Swarm that dev mode builds is not a release any more, also after dev mode
is turned off: to get back to releases, install one again.

`swarm daemon --releases https://example.com/swarm` looks somewhere else than on GitHub, such as in a copy inside a company. All is
checked in the same way. Below that address `/latest` leads to an address that ends in `/tag/v0.2.1`, and the files are in
`/download/v0.2.1/`. It has to be https, except on this computer (`http://127.0.0.1`).

## For who makes a release

Swarm knows that it is a release, and which, only from its build. The program says it with `swarm version`, and an update
refuses one that says anything else than `swarm 0.2.1 (release)`:

    go build -trimpath -ldflags "-X swarm/internal/dev.release=0.2.1" -o swarm ./cmd/swarm

A test that goes through the first start of a release sets `SWARM_NOT_COUNTED=1`, or it is [counted](../README.md#what-swarm-counts). To see what is sent, a build can have another address with
`-X swarm/internal/dev.onboarded=http://127.0.0.1:PORT/api/onboarded`. `go run ./bench/app counted` does that, with the switch on and off, and starts only a Swarm that was built with the address of a stand-in.

The archive has `swarm` and `swarm-app` at its top. The app has to be a new build too, or only Swarm is replaced.
`LICENSE` and `LICENSES.txt` in it take the place of those beside the programs, if there are some.

`go run ./bench/app update` goes through all of it with releases that lie on this computer, also with one that does not start,
and with a file whose old version is gone from the disk. What the person has before, and has to have afterwards, is in `bench/kit/lived.go`, for any test.
After each update a thread from before is opened at the left, read and written in.
The code is `internal/dev/release.go`.
