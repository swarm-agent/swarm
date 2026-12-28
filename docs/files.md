# Files of agents and chats

Each Swarm has one folder for files that are to last beyond a task or a chat, such as a report, a plan or a page for the person: `files`
inside its own folder, so usually `~/.swarm/files`. They are ordinary files of any kind, in folders if somebody likes that. Swarm keeps every version by
itself, whoever changed the file and however. `internal/files` has what is done on the disk, and `internal/core/files.go` the versions.

## Who writes there

- **Agents** use `read`, `write`, `edit`, `search` and `bash`, with the full path or `$SWARM_FILES`. With Auto the folder counts like the agent's own copy: what the
  [rules](agents.md#commands) understand runs at once, and the model that looks at everything else is told that this folder is free to use. No command waits only because it changes something there.
- **Threads and the companion** have `write` and `edit` for this folder alone, and reach it with `read` and `search`. They have no tool that deletes a file.
- **You** use any program. Swarm needs no word of it.

There is no tool that builds something. All of them are told in a few lines that the folder exists and how to tag.

**Links lead nowhere.** A link in the folder is not listed, gets no versions, and cannot be written through. The tools read through one only if it stays inside the folder.
If `files` itself is a link, Swarm does not use it and says so in `wrong`. A command of an agent can follow any link, as it can everywhere.

**In a turn that news from another computer began** the companion can neither read nor write here: see [companion.md](companion.md#news). It never reaches the files of
another computer. What it wrote here in a turn that you began stays, like [its own words](companion.md#what-is-left-open) in a goal or a note.

## Tags

The tags of `plan.md` are the words in the file `plan.md.tags` beside it, with spaces, commas or lines between them:

    echo "shop report" > plan.md.tags

- Capital letters and a `#` in front do not count. A file has at most 20 tags with 40 letters each; what is more is left out.
- A file with such a name and at most 2,000 bytes is not listed by itself. A larger one is an ordinary file.
- It has versions like any file, but the API does not list them.
- Whoever moves a file moves its tags too: `mv plan.md plan.md.tags old/`. Those of a deleted file stay with it until somebody deletes that file as well.

## Versions

A version comes up when a program has finished to write a file, puts another one in its place, or deletes it. What is written again without a
change is none. Each has a number, when Swarm saw it, when the file says that it was changed, its size, and who made it:

- `by` is there if Swarm wrote the file itself, for the `write` or `edit` of an agent, a thread or the companion. That is certain.
- `maybe` names the agents that had a command running which names the folder. It can also have been you or somebody else at that moment.
- Neither means that Swarm does not know. It never says that it was you.

**Nothing is removed by itself.** A deleted file keeps all its versions, and goes on with the next number if it comes back. A file that is moved or renamed begins
anew under its new name, and its versions so far stay under the old one. To get a version back, load it and write it into the folder.

**While Swarm was off** it sees nothing. When it starts it compares, and what is different is one new version, or one deletion, however often it changed.
Then `at` is the start of Swarm, and only `modified` says when the file changed.

## What can be missed

- **Quick changes.** If a file changes again before Swarm has read it, only the later content is kept. On a server with SSD, changes 10 ms apart were all kept, of those 5 ms apart
  about two thirds, and at 1 ms only a few. While much else changes at once it takes longer: 3,000 new files took about 3 seconds. The last content is always kept, and what a tool writes is never missed.
- **A program that keeps a file open**, such as for a log, makes a version when it closes it. Before, one comes up only when it has written nothing for two seconds, and Swarm looks for that every 30 seconds.
- **A file that is deleted and there again** within a second is not noted as deleted.
- **Hidden files**, and all in hidden folders, such as `.git`, are left out: names that begin with a dot, and those that end with `~`. Editors put their drafts there. So are pipes, links and empty folders.
- **Rights** of a file, such as that it can be run, are not kept.
- **On a Mac** the system is not asked, and Swarm looks every 5 seconds. That was never tried.
- If the disk has less than 2 GB free, no version is kept, and `write` and `edit` refuse. The API says it in `wrong`. As soon as there is room, the files get a version as they are then.

## Space

The contents are in the folder `versions` beside `files`, each once under its SHA-256, also if several files or versions have it. They are whole and not compressed: each change of a
file with 10 MB takes 10 MB more, and one that is not changed any more takes its size twice, once here and once in `files`. A program that adds a line to a large file again and again
and closes it each time fills the disk quickly. There is no limit but the 2 GB, and Swarm deletes nothing.

Do not change or delete anything in `versions`. With Auto, the model that looks at commands is told to have one that wants to wait for your OK. That is a judgement and no wall, and with Bypass nobody looks. `swarm check` names what is missing.

How a client shows all of this: [api.md](api.md#files).
