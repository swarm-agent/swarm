# Files of agents and chats

Each Swarm has one folder for files that are to last beyond a task or a chat, such as a report, a plan or a page for the person: `files`
inside its own folder, so usually `~/.swarm/files`. They are ordinary files of any kind, in folders if somebody likes that. Swarm keeps earlier versions by
itself, whoever changed the file and however. `internal/files` has what is done on the disk, and `internal/core/files.go` the versions.

## Who writes there

- **Agents** use `read`, `write`, `edit`, `search` and `bash`, with the full path or `$SWARM_FILES`. With Auto the folder counts like the agent's own copy: what the
  [rules](agents.md#commands) understand runs at once, and the model that looks at everything else is told that this folder is free to use. No command waits only because it changes something there.
- **Threads and the companion** have `write` and `edit` for this folder alone, and reach it with `read` and `search`. They have no tool that deletes a file.
- **All of them** have `save_file` for [a file from an MCP server](#a-file-from-an-mcp-server).
- **You** use any program. Swarm needs no word of it. What you paste into a chat, or send to one on another computer, Swarm saves in `sent/`: see [Files in messages](api.md#files-in-messages).

There is no tool that builds something. All of them are told in a few lines that the folder exists and how to tag.

**Links lead nowhere.** A link in the folder is not listed, gets no versions, and cannot be written through. The tools read through one only if it stays inside the folder.
If `files` itself is a link, Swarm does not use it and says so in `wrong`. A command of an agent can follow any link, as it can everywhere.

**In a turn that news from another computer began** the companion can neither read nor write here: see [companion.md](companion.md#news). It never reaches the files of
another computer, but it can [show them to you](companion.md#files-of-a-server). What it wrote here in a turn that you began stays, like [its own words](companion.md#what-is-left-open) in a goal or a note.

## A file from an MCP server

If a tool of a connected [MCP server](api.md#mcp-servers) answers with a download link, `save_file` `{server, link, path}` has Swarm fetch it and save it here, under a name that
the agent, thread or companion chooses. It can be any kind of file. `internal/mcp/save.go` has this.

- **Only from the server's own site**: the same scheme, host and port as its address. Swarm sends the sign-in or the headers that it has for the server. No model, log, event or answer of the API has them.
- **If the link leads elsewhere**, Swarm goes there without any of these headers, and sends none any more after that. The other address needs `https://` and must not lead into your own network, unless the server
  is there itself. If it has the key of the server in it, Swarm does not go there.
- **A name that exists** gets the next version, with `by`, as with `write`. The rules for [one turn](#one-turn-is-one-version) and for tags are the same.
- **If something goes wrong**, such as an expired link, an ended sign-in, a full disk or a broken connection, the answer says so in plain words. Nothing has changed then, and no half file stays; if Swarm is killed, the next start deletes it.
  Swarm gives up when nothing comes for two minutes. It does not go on in the middle. If a server does not say how large a file is, one that ends too early cannot always be noticed.
- **A web page** in place of a file is refused unless the name ends with `.html`: mostly it is a page to sign in on.
- **A server that is a program** has no site, so there is nothing to fetch. An agent can put a file that the program wrote here with `bash`.
- **Who may** is as with [the tools of the server](agents.md#tools-of-mcp-servers): with Auto each use is judged first, and the companion can do it only [in a turn that you began](companion.md#tools-of-mcp-servers).

## Tags

The tags of `plan.md` are the words in the file `plan.md.tags` beside it, with spaces, commas or lines between them:

    echo "shop report" > plan.md.tags

- Capital letters and a `#` in front do not count. A file has at most 20 tags with 40 letters each; what is more is left out.
- A file with such a name and at most 2,000 bytes is not listed by itself. A larger one is an ordinary file.
- It has versions like any file, but the API does not list them.
- Whoever moves a file moves its tags too: `mv plan.md plan.md.tags old/`. Those of a deleted file stay with it until somebody deletes that file as well.

## Versions

A version comes up when a program has finished to write a file, puts another one in its place, or deletes it. What is written again without a
change is none. What [one agent does in one turn](#one-turn-is-one-version) is one version. Each has a number, when Swarm saw it, when the file says that it was changed, its size, and who made it:

- `by` is there if Swarm wrote the file itself, for the `write`, `edit` or `save_file` of an agent, a thread or the companion. That is certain.
- `maybe` names the agents that had a command running which names the folder. It can also have been you or somebody else at that moment.
- Neither means that Swarm does not know. It never says that it was you.

**No version is removed by itself.** A deleted file keeps all its versions, and goes on with the next number if it comes back. A file that is moved or renamed begins
anew under its new name, and its versions so far stay under the old one. To get a version back, load it and write it into the folder.

### One turn is one version

What one agent, thread or companion does to a file in one turn is one version: its last state, however often it changed the file, with `write`, `edit` or commands.
While it is still at work, the version so far is there, and the next change replaces it under the same number. That goes on after Swarm was killed or restarted in between.

- **A turn** begins when a session starts to work, and ends when it has answered or is stopped. A message that it reads while it works belongs to the same turn.
- **What was there before the turn** stays a version of its own. So does a change by anybody else in between, and what the agent does after that is a new version.
- **Commands** count if only this one session had a command running that names the folder. With several, nobody knows whose change it was, so each change is a version.
- **The last state counts**, also if the file is then as it was before the turn, or is deleted. A file that was made and deleted in one turn has only the deletion.
- **States in between are not kept** if Swarm wrote them itself. One that is only `maybe` by that agent can have been yours. Swarm keeps those beside the version, not in the list: `aside` says how many
  there are, the app names them, and `GET /v1/files/{id}/versions/{n}?aside=1` gets the first.
- **Versions from before Swarm did this** stay as they are.

**While Swarm was off** it sees nothing. When it starts it compares, and what is different is one new version, or one deletion, however often it changed.
Then `at` is the start of Swarm, and only `modified` says when the file changed.

## What can be missed

- **Quick changes.** If a file changes again before Swarm has read it, only the later content is kept. On a server with SSD, changes 10 ms apart were all kept, of those 5 ms apart
  about two thirds, and at 1 ms only a few. While much else changes at once it takes longer: 3,000 new files took about 3 seconds. The last content is always kept, and what a tool writes is never missed.
- **A command that runs while Swarm is killed.** What it wrote and Swarm had not seen yet is a version of nobody known, and what the agent does after that is a new one.
- **A program that keeps a file open**, such as for a log, makes a version when it closes it. Before, one comes up only when it has written nothing for two seconds, and Swarm looks for that every 30 seconds.
- **A file that is deleted and there again** within a second is not noted as deleted.
- **Hidden files**, and all in hidden folders, such as `.git`, are left out: names that begin with a dot, and those that end with `~`. Editors put their drafts there. So are pipes, links and empty folders.
- **Rights** of a file, such as that it can be run, are not kept.
- **On a Mac** the system is not asked, and Swarm looks every 5 seconds. That was never tried.
- If the disk has less than 2 GB free, no version is kept, and `write` and `edit` refuse. The API says it in `wrong`. As soon as there is room, the files get a version as they are then.

## Space

The contents are in the folder `versions` beside `files`, each once under its SHA-256, also if several files or versions have it. They are whole and not compressed: each change of a
file with 10 MB takes 10 MB more, and one that is not changed any more takes its size twice, once here and once in `files`. A program that adds a line to a large file again and again
and closes it each time fills the disk quickly. There is no limit but the 2 GB. A file [from an MCP server](#a-file-from-an-mcp-server)
or of `write` needs twice its size free beside those 2 GB before it begins, also as a new version: a video of 1 GB takes 2 GB, and each further version 1 GB more once it is there. On a disk that can share the space of copies, such as with Btrfs, it can be less. That goes for the states
of commands too, which are kept beside a version. Swarm deletes only what `write`, `edit` and `save_file` replaced in the same turn, if no version has it.

Do not change or delete anything in `versions`. With Auto, the model that looks at commands is told to have one that wants to wait for your OK. That is a judgement and no wall, and with Bypass nobody looks. `swarm check` names what is missing.

How a client shows all of this: [api.md](api.md#files), and what one chat and its tasks made: [The files of a chat](api.md#the-files-of-a-chat).
That goes by `by` and `maybe` of all versions, so it has files from before too, as far as it is known who made them.
