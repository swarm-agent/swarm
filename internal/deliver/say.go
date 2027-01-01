package deliver

import (
	"context"
	"fmt"
	"strings"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/wire"
)

const mostListed = 10

// sayRepair is the brief of a repair. before is what the one before it reported, if there was one.
func (j *job) sayRepair(list []repo.Arrival, arrived map[string]wire.Session, second bool, before string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The check of %s is not good, so nothing is pushed until it is. Repair it. Your copy starts from the newest %s, commit %.12s, which was checked: %s.\n\n", j.name, j.p.From, j.tip, j.p.Cause)
	b.WriteString("These commits are new since the last one that was good or pushed, the newest first. The cause can be in any of them:\n")
	b.WriteString(works(list, arrived))
	fmt.Fprintf(&b, "\nThe check command, which runs in a fresh copy of the commit:\n%s\n", core.Quote(j.p.Check))
	if j.p.Said != "" {
		fmt.Fprintf(&b, "\nThe end of its output:\n%s\n", core.Quote(j.p.Said))
	}
	if second {
		b.WriteString("\nAnother agent repaired this before you, and it is still not good.")
		if before != "" {
			fmt.Fprintf(&b, " Its report:\n%s", core.Quote(before))
		}
		b.WriteString("\n")
	}
	b.WriteString(`
Find the cause and fix that, with as little as it takes. Keep what the new work was made for: do not take it out. Never make the check or its tests easier. If what failed is one quick part, try that part once; do not run the whole check. If the fault is not in the project, change nothing and say what it is.
`)
	return b.String()
}

// sayBack is for the agent whose work was taken out.
func (j *job) sayBack() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Your work is not in %s any more. With its commit %.12s the check was not good, and two repairs did not help, so Swarm took it out again with commit %.12s.\n\n", j.p.From, j.p.Broke, j.p.Undo.Commit)
	fmt.Fprintf(&b, "The check command, which runs in a fresh copy of the commit:\n%s\n\nLast it was not good because %s.\n", core.Quote(j.p.Check), j.p.Cause)
	if j.p.Said != "" {
		fmt.Fprintf(&b, "The end of its output:\n%s\n", core.Quote(j.p.Said))
	}
	fmt.Fprintf(&b, "\nYour copy starts from the newest %s now, without your work. This puts it into your files again:\n%s\n", j.p.From, core.Quote("git cherry-pick --no-commit "+j.p.Broke))
	for _, r := range j.p.Repaired {
		fmt.Fprintf(&b, "A repair that did not help was taken out with it. Look at it with: git show %.12s\n", r)
	}
	b.WriteString("\nFind the cause and fix it, never by making the check or its tests easier. Then end with a short report: your work goes in again and is checked. If the fault is not in your work, change nothing and say what it is.\n")
	return b.String()
}

// sayBehind is about a remote that has something else.
func (j *job) sayBehind(there string, list []repo.Arrival, arrived map[string]wire.Session) *core.News {
	n := &core.News{Task: newest(list, arrived), Title: "The remote of " + j.name + " has something new"}
	n.Short = fmt.Sprintf("%s has commit %.9s, which is not in %s here. Nothing is pushed until somebody merges it.", j.p.Branch, there, j.p.From)
	n.Text = fmt.Sprintf(`The branch %s of the remote of %s has something that is not here: its newest commit is %.12s. Until that is in %s, Swarm pushes nothing.

Have it brought in by one task in this project. The commit is already in the repository, so the task needs no network and no key. Tell its agent to do exactly this in its copy, although agents do not merge otherwise:
%s
It settles what does not fit, keeps what both sides want, builds it, and tries it once if that is quick. When its work is in, Swarm checks and delivers again by itself.
`, j.p.Branch, j.name, there, j.p.From, core.Quote("git merge "+there))
	return n
}

// sayStays is about commits that no later one can repair. It never has their titles: what is wrong can be there.
func (j *job) sayStays(ctx context.Context, no []string, said map[string]Answer) (*core.News, error) {
	arrived, err := j.core.Arrived(ctx, no)
	if err != nil {
		return nil, err
	}
	n := &core.News{Title: "Work of " + j.name + " needs your decision"}
	var b strings.Builder
	for i := len(no) - 1; i >= 0; i-- { // the newest first
		if s, ok := arrived[no[i]]; ok && s.Chat != "" {
			n.Task = s.ID
			break
		}
	}
	for i, c := range no {
		if i == mostListed {
			fmt.Fprintf(&b, "- and %d more\n", len(no)-i)
			break
		}
		fmt.Fprintf(&b, "- %.12s: %s\n", c, oneLine(said[c].No))
	}
	n.Short = fmt.Sprintf("Commit %.9s cannot be pushed: %s. No later commit can repair that. Nothing is pushed until the history of %s is rewritten without it. Do you want that?", no[0], oneLine(said[no[0]].No), j.p.From)
	n.Text = fmt.Sprintf(`Nothing of %[1]s can be pushed until the person decides something. The quick part of the check says no to what is in %[2]s already, and not on the remote:
%[3]s
No later commit can repair that, also not one that takes the work out: every commit is pushed, with all that it adds. So Swarm begins no repair and takes nothing out. Start no task for it either.

What is needed: the history of %[2]s has to be rewritten from the first of these commits on, so that none has it any more. Only the person decides that. Ask them once whether they want it, and say which commit it is and what is wrong with it. Change nothing before they said yes. Swarm looks again by itself when %[2]s changes, and writes no more about this when newer commits come.
`, j.name, j.p.From, b.String())
	return n, nil
}

// newest names the task whose work went in last and belongs to a chat.
func newest(list []repo.Arrival, arrived map[string]wire.Session) string {
	for _, a := range list {
		if s, ok := arrived[a.Commit]; ok && s.Chat != "" {
			return s.ID
		}
	}
	return ""
}

func works(list []repo.Arrival, arrived map[string]wire.Session) string {
	var b strings.Builder
	for i, a := range list {
		if i == mostListed {
			fmt.Fprintf(&b, "- and %d more\n", len(list)-i)
			break
		}
		who := "no task of this Swarm"
		if s, ok := arrived[a.Commit]; ok {
			who = "task " + s.ID
		}
		fmt.Fprintf(&b, "- %.9s %s (%s)\n", a.Commit, a.Title, who)
	}
	return b.String()
}
