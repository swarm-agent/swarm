package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// covers says which parts of the benchmarks look at what is in a folder. The longest start
// counts. A name is all of a benchmark, or one part of it. Those that take too long for a quick look
// are left to the whole check: see long.
var covers = map[string][]string{
	"app/":                          {"app"},
	"app/src/looks/":                {"app"}, // these four: a companion's character, its check and its drawing
	"app/src/design.rs":             {"app"},
	"app/src/avatar.rs":             {"app"},
	"app/patches/gpui-0.2.2/":       {"app"},
	"app/src/finished/":             {"finished", "app"},
	"app/examples/":                 {"finished"},
	"app/examples/avatar.rs":        {},
	"app/examples/designs.rs":       {"app"},
	"app/examples/echo.rs":          {}, // needs recorded speech, see app/README.md
	"app/examples/own.rs":           {},
	"internal/work/":                {"work"},
	"internal/run/":                 {"work"},
	"internal/tools/":               {"work", "services/pictures"},
	"internal/computer/":            {"work/waiting", "chat/tasks"},
	"internal/repo/":                {"work/files", "work/place", "work/torn", "work/odd", "merge"},
	"internal/permit/":              {"services", "permit", "work/auto"},
	"internal/orchestrator/":        {"chat", "merge/choices", "claudecode"},
	"internal/core/":                {"core/rules", "core/restarts", "core/stopping", "chat", "usage/cost", "merge/choices", "work/auto", "work/person", "services/long", "services/pictures", "services/moves", "services/names", "voice", "claudecode"},
	"internal/prices/":              {"usage", "voice/cost", "services/pictures"},
	"internal/keys/":                {"services", "voice/choice"},
	"internal/api/":                 {"services", "voice", "core/rules", "chat/cards", "chat/tasks", "chat/companion", "chat/attends", "chat/theirs", "chat/goals", "chat/designs", "chat/draws", "chat/names", "usage/cost", "work/auto", "work/person", "app"},
	"wire/":                         {"core/rules", "chat/cards", "chat/tasks", "chat/companion", "chat/attends", "chat/theirs", "chat/goals", "chat/designs", "chat/draws", "chat/names", "usage/cost", "work/auto", "work/person", "app"},
	"client/":                       {"core/rules", "chat/cards", "chat/companion", "chat/attends", "chat/theirs", "chat/goals", "chat/designs", "chat/draws", "chat/names", "voice/words"},
	"internal/provider/":            {"services", "voice", "core/rules", "claudecode", "usage/cost"},
	"internal/provider/claudecode/": {"claudecode", "services/names"},
	"internal/deliver/":             {"core/rules", "work/service", "work/beside", "work/again"},
	"internal/dev/":                 {"core/rules", "work/service"}, // no benchmark has more of these two
	"internal/desktop/":             {"core/rules", "work/service"},
	"cmd/swarm/":                    {"core/rules", "work/service", "work/person"},
	"cmd/check/":                    {},
	"docs/":                         {},
	"bench/results/":                {},
}

// long are the parts that a quick look at changes leaves out. By name they can be run too.
var long = []string{"work/many", "merge/many", "merge/crash", "core/crash", "core/speed", "core/fast", "core/full"}

const changed = "changed"

func (j job) short() string { return strings.TrimSuffix(j.name+"/"+j.part, "/") }

// choose leaves only the jobs that -part asks for.
func (c *check) choose(all []job) ([]job, error) {
	var want []string
	quick := c.part == changed
	if !quick {
		want = strings.FieldsFunc(c.part, func(r rune) bool { return r == ',' || r == ' ' })
	}
	for _, f := range c.files {
		if !quick || strings.HasSuffix(f, ".md") {
			continue
		}
		best, found := "", false
		for folder := range covers {
			if strings.HasPrefix(f, folder) && len(folder) >= len(best) {
				best, found = folder, true
			}
		}
		name, inside, _ := strings.Cut(strings.TrimPrefix(f, "bench/"), "/")
		switch {
		case found:
			want = append(want, covers[best]...)
		case strings.HasPrefix(f, "bench/") && inside != "" && slices.ContainsFunc(benches, func(b benchmark) bool { return b.name == name }):
			want = append(want, name)
		case strings.HasPrefix(f, "bench/") && name != "kit" && slices.Contains(others, name):
			c.note("%s uses the plan of the person, so it was only built", "bench/"+name)
		default:
			return nil, fmt.Errorf("%s can change everything, so only the whole check says something, or name the parts yourself", f)
		}
	}
	is := func(j job, w string) bool { return w == j.name || w == j.short() }
	var list []job
	var left []string
	for _, j := range all {
		if slices.ContainsFunc(want, func(w string) bool { return is(j, w) }) && !(quick && slices.Contains(long, j.short())) {
			list = append(list, j)
		} else {
			left = append(left, j.short())
		}
	}
	for _, w := range want {
		if !slices.ContainsFunc(all, func(j job) bool { return is(j, w) }) {
			return nil, fmt.Errorf("there is no part %q. There are: %s", w, strings.Join(left, ", "))
		}
	}
	c.note("%d of %d parts were run. NOT RUN: %s", len(list), len(all), strings.Join(left, ", "))
	return list, nil
}

// snapshot makes a commit of the folder as it is, in the check's own repository. Nothing in the
// folder or its repository changes.
func (c *check) snapshot(ctx context.Context) error {
	if os.Getenv("SWARM_NOT_CHECKED") != "" {
		return errors.New("-part checks only a part, which is not enough to deliver a commit")
	}
	base := os.Getenv("SWARM_BASE")
	if base == "" {
		base = "@{upstream}"
	}
	from, err := git(ctx, c.repo, "rev-parse", "--verify", "--quiet", "--end-of-options", base+"^{commit}")
	if err != nil {
		from = c.commit
	}
	own := []string{"--git-dir=" + c.src + "/.git", "--work-tree=" + c.repo}
	if _, err := git(ctx, c.repo, append(own, "add", "--all")...); err != nil {
		return err
	}
	if _, err := git(ctx, c.repo, append(own, "-c", "user.name=check", "-c", "user.email=check@localhost", "commit", "--quiet", "--allow-empty", "--no-verify", "-m", "the folder as it is")...); err != nil {
		return err
	}
	if c.commit, err = git(ctx, c.src, "rev-parse", "HEAD"); err != nil {
		return err
	}
	names, err := git(ctx, c.src, "-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", from, "HEAD")
	if err != nil {
		return err
	}
	c.files = strings.FieldsFunc(names, func(r rune) bool { return r == '\n' })
	return nil
}
