package deliver

import (
	"fmt"
	"strings"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/wire"
)

const mostListed = 10

// sayBad is about a commit that was not good, for the chat whose work went in last.
func (j *job) sayBad(a answer, stops bool, list []repo.Arrival, arrived map[string]wire.Session) *core.News {
	n := &core.News{Task: newest(list, arrived), Title: "Work of " + j.name + " is not good", Both: stops}
	n.Short = fmt.Sprintf("Commit %.9s was not pushed: %s.", j.tip, a.why)
	if a.kind == late {
		n.Title, n.Both = "Work of "+j.name+" is not delivered", true
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Commit %.12s of %s was not pushed to %s of the remote: %s.\n\n", j.tip, j.name, j.p.Branch, a.why)
	if a.kind == late {
		if !j.beside {
			b.WriteString("No other command of Swarm ran beside it. ")
		}
		b.WriteString("That does not say that the commit is bad: something in it can hang, or the check needs more time than the person gave it.\n\n")
	}
	if j.beside {
		b.WriteString("Commands of agents ran beside it all the time. If it failed only because something was late, the commit may be good, and the computer was busy.\n\n")
	}
	if j.p.Doubt != "" {
		fmt.Fprintf(&b, "Commit %.12s was not checked again after it failed, because newer work came. So look for the cause first in it and in what is below it.\n\n", j.p.Doubt)
	}
	if j.p.Failed > 0 {
		b.WriteString("The commit that was checked before it was not good either")
		if j.p.BadChat != "" {
			fmt.Fprintf(&b, ", and chat %s was told. Look with list_tasks whether somebody already fixes the same", j.p.BadChat)
		}
		b.WriteString(".\n\n")
	}
	b.WriteString("What it would have delivered, the newest first. The cause can be in any of it:\n")
	b.WriteString(works(list, arrived))
	fmt.Fprintf(&b, "\nThe check command, which runs in a fresh copy of the commit:\n%s\n", core.Quote(j.p.Check))
	if a.said != "" {
		fmt.Fprintf(&b, "\nThe end of its output:\n%s\n", core.Quote(a.said))
	}
	if stops {
		n.Title = "Swarm no longer delivers the work of " + j.name
		n.Short = fmt.Sprintf("%d commits in a row were not good. The last one is %.9s: %s. It goes on when you turn it on again.", j.p.Failed+1, j.tip, a.why)
		fmt.Fprintf(&b, "\nThis was number %d in a row, so Swarm has stopped delivering, and the person knows. Have it fixed. Then the person has to let it go on, in the settings or with \"swarm deliver on\": tell them when it is time.\n", j.p.Failed+1)
	} else {
		b.WriteString("\nHave it fixed by one task. When its work is in, Swarm checks again by itself.\n")
	}
	n.Text = b.String()
	return n
}

// sayBehind is about a remote that has something else.
func (j *job) sayBehind(there string, list []repo.Arrival, arrived map[string]wire.Session) *core.News {
	n := &core.News{Task: newest(list, arrived), Title: "The remote of " + j.name + " has something new"}
	n.Short = fmt.Sprintf("%s has commit %.9s, which is not in %s here. Nothing is pushed until somebody merges it.", j.p.Branch, there, j.p.From)
	n.Text = fmt.Sprintf(`The branch %s of the remote of %s has something that is not here: its newest commit is %.12s. Until that is in %s, Swarm pushes nothing.

Have it brought in by one task in this project. The commit is already in the repository, so the task needs no network and no key. Tell its agent to do exactly this in its copy, although agents do not merge otherwise:
%s
It settles what does not fit, keeps what both sides want, and tests the result. When its work is in, Swarm checks and delivers again by itself.
`, j.p.Branch, j.name, there, j.p.From, core.Quote("git merge "+there))
	return n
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
