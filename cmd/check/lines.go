package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"swarm/internal/keys"
)

// lines says whether the new lines can be published. It looks at every new commit, because all
// of them are pushed, also what a later one removes. It never shows a value.
func (c *check) lines(ctx context.Context) (bool, error) {
	commits, merges := []string{c.commit}, "first-parent"
	if up, err := git(ctx, c.repo, "rev-parse", "--verify", "--quiet", "@{upstream}^{commit}"); err == nil {
		list, err := git(ctx, c.repo, "rev-list", "--reverse", up+".."+c.commit)
		if err != nil {
			return false, err
		}
		// What a merge brings in is in commits of its own. Only what it changes itself is new.
		commits, merges = strings.Fields(list), "combined"
		say("new lines: those of the commits that the upstream does not have, %d", len(commits))
	} else {
		say("new lines: those of this commit, because this folder has no upstream")
	}
	var bad []string
	for _, id := range commits {
		look := func(text, place string, line int) {
			found, _ := keys.Unpublishable(text)
			for _, what := range found {
				bad = append(bad, fmt.Sprintf("%s in %s, line %d, in commit %.12s", what, place, line, id))
			}
		}
		message, err := git(ctx, c.repo, "log", "-1", "--no-show-signature", "--format=%B", id)
		if err != nil {
			return false, err
		}
		for i, l := range strings.Split(message, "\n") {
			look(l, "the message", i+1)
		}
		diff, err := git(ctx, c.repo, "-c", "core.quotePath=false", "diff-tree", "-r", "--root", "--no-commit-id", "--patch", "--unified=0", "--text", "--find-renames",
			"--diff-merges="+merges, "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", id)
		if err != nil {
			return false, err
		}
		added(diff, look)
	}
	const most = 20
	for _, b := range bad[:min(most, len(bad))] {
		c.wrong("%s", b)
	}
	if len(bad) > most {
		c.wrong("and %d more like these", len(bad)-most)
	}
	if len(bad) > 0 {
		c.wrong("nothing was built because of that. Every new commit is published, so it does not help to remove a value in a later one: change the commit that adds it")
	}
	return len(bad) == 0, nil
}

// added goes through the lines that a diff of Git adds. In that of a merge every line has a
// sign for each parent, and is new if no parent has it.
func added(diff string, look func(text, place string, line int)) {
	file, parents, at := "", 0, 0 // no parents: not yet at the lines of the file
	for l := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "diff "):
			parents = 0
		case strings.HasPrefix(l, "@@"):
			parents = len(l) - len(strings.TrimLeft(l, "@")) - 1
			_, to, _ := strings.Cut(l, " +")
			at, _ = strconv.Atoi(to[:max(0, strings.IndexAny(to, ", "))])
		case parents == 0:
			if name, ok := strings.CutPrefix(l, "+++ "); ok {
				_, file = keys.Unpublishable(strings.TrimPrefix(strings.TrimRight(name, "\t"), "b/"))
			}
		case len(l) < parents || l[0] == '\\' || strings.Contains(l[:parents], "-"):
		default:
			if l[:parents] == strings.Repeat("+", parents) {
				look(l[parents:], file, at)
			}
			at++
		}
	}
}
