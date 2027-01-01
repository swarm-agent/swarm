package deliver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"swarm/internal/core"
	"swarm/internal/keys"
	"swarm/internal/repo"
	"swarm/internal/run"
	"swarm/wire"
)

// The quick part of a check looks for what no later commit can repair, such as a key in a new line: all commits
// are pushed, also those below the newest. So it runs on each commit alone, and before work goes in. The files
// around it are never those of the commit that it judges, so work cannot change the rule for itself.

const (
	quickTime = 30 * time.Second // for one commit, or the folder. Work that wants to go in waits for it
	quickAll  = 5 * time.Minute  // for all commits that are in the branch already
	restTime  = 10 * time.Minute // without asking one that is too slow
	mostLate  = 2                // times in a row. After that it is left out for a while
	mostWhy   = 1500
)

// Answer is what the quick part says about a commit. If both are empty, it is fine.
type Answer struct {
	No     string // why it must not be in the branch
	Unsure string // why there is no answer. That holds up nobody: the whole check decides
	Late   bool   // it is that it took too long
}

// Quick runs the quick part on each of the commits. files is the commit whose files are around it, and place a
// folder that nobody else uses now.
func Quick(ctx context.Context, f *run.Runner, place string, r repo.Repo, set wire.DeliverySetting, files string, commits []string) map[string]Answer {
	all := map[string]Answer{}
	defer repo.Delete(place)
	dir, tmp, says := filepath.Join(place, filepath.Base(r.Root)), filepath.Join(place, "tmp"), filepath.Join(place, "refused")
	if dir == tmp || dir == says {
		dir += "-copy"
	}
	err := repo.Delete(place)
	if err == nil {
		err = os.MkdirAll(tmp, 0o700)
	}
	if err == nil {
		limited, cancel := context.WithTimeout(ctx, quickTime)
		err = r.Place(limited, f, dir, set.From, files, repo.Remote{Address: set.Remote, Branch: set.Branch}, "")
		cancel()
	}
	late := 0
	for i, c := range commits {
		if late == mostLate {
			all[c] = all[commits[i-1]]
			continue
		}
		if err != nil {
			all[c] = Answer{Unsure: "the folder for it could not be made"}
			continue
		}
		all[c] = quick(ctx, f, set.Quick, dir, tmp, says, c)
		if late++; !all[c].Late {
			late = 0
		}
	}
	return all
}

// quick says no only if the command itself wrote why. A code cannot say it: go run, make and npm have the same one
// for a rule that is not there or does not build. What it prints is never shown, as that could be what it found.
func quick(ctx context.Context, f *run.Runner, command, dir, tmp, says, commit string) Answer {
	if err := os.RemoveAll(says); err != nil {
		return Answer{Unsure: "the folder for it could not be used"}
	}
	ctx, cancel := context.WithTimeoutCause(ctx, quickTime, errLate)
	defer cancel()
	var out end
	code, err := f.Run(ctx, run.Job{Args: run.Shell(command), Dir: dir, Heavy: true, Out: &out,
		Env: []string{"TMPDIR=" + tmp, "SWARM_COMMIT=" + commit, "SWARM_REFUSED=" + says}})
	switch {
	case errors.Is(err, errLate):
		return Answer{Unsure: fmt.Sprintf("it took more than %d seconds", int(quickTime.Seconds())), Late: true}
	case err != nil:
		return Answer{Unsure: "it could not be run to its end"}
	case code == run.Killed || code == 128+15:
		return Answer{Unsure: "it was killed from outside"}
	case code == 126 || code == 127:
		return Answer{Unsure: fmt.Sprintf("its command, or something it needs, is not there or cannot be run (code %d)", code)}
	}
	if no := refusal(says); no != "" {
		return Answer{No: no}
	}
	if code != 0 {
		return Answer{Unsure: fmt.Sprintf("it ended with code %d and wrote nothing into $SWARM_REFUSED", code)}
	}
	return Answer{}
}

// refusal reads why, without any key, name or address in it.
func refusal(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	s := strings.TrimSpace(colors.ReplaceAllString(strings.ToValidUTF8(string(b), ""), ""))
	if _, s = keys.Unpublishable(s); len(s) > mostWhy {
		s = strings.ToValidUTF8(s[:mostWhy], "") + " …"
	}
	return s
}

// quick asks about commits that are in the branch, or would be, with the files of the newest one.
func (j *job) quick(ctx context.Context, commits []string) (map[string]Answer, error) {
	limited, cancel := context.WithTimeout(ctx, quickAll)
	defer cancel()
	all := Quick(limited, j.runner, filepath.Join(j.dir, "quick-"+j.p.Project), j.repo, j.p.DeliverySetting, j.tip, commits)
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return all, nil
}

// stays says whether the branch has a new commit that no later one can repair. Then nothing begins: only the person
// can decide what becomes of the history of the branch. It is said once, also when newer commits come. With again it
// also asks about commits that had an answer, as the whole check was not good.
func (j *job) stays(ctx context.Context, again bool) (bool, error) {
	if j.p.Quick == "" {
		return false, nil
	}
	var known []string // and still there
	for _, c := range j.p.Stays {
		if j.repo.Has(ctx, c) && j.repo.Holds(ctx, j.tip, c) && (j.there == "" || !j.repo.Holds(ctx, j.there, c)) {
			known = append(known, c)
		}
	}
	looked := j.p.Looked
	if again {
		looked = ""
	}
	list, err := j.repo.Unpushed(ctx, j.there, looked, j.tip)
	if err != nil {
		return false, err
	}
	for _, c := range known {
		if !slices.Contains(list, c) {
			list = append(list, c)
		}
	}
	var said map[string]Answer
	if len(list) > 0 {
		if said, err = j.quick(ctx, list); err != nil {
			return false, err
		}
	}
	var no, open []string // open: it was refused before, and there is no answer now
	unsure := ""
	for _, c := range list {
		switch a := said[c]; {
		case a.No != "":
			no = append(no, c)
		case a.Unsure != "":
			unsure = a.Unsure
			if slices.Contains(known, c) {
				open = append(open, c)
			}
		}
	}
	if unsure != "" {
		if err := j.core.Unsure(ctx, j.p, unsure); err != nil {
			return false, err
		}
	}
	if len(no) == 0 && !(again && len(open) > 0) {
		if j.p.Looked == j.tip && slices.Equal(j.p.Stays, open) {
			return false, nil
		}
		return false, j.note(ctx, nil, func(p *core.Delivery) { p.Looked, p.Stays = j.tip, open })
	}
	var news *core.News
	if len(known) == 0 {
		if news, err = j.sayStays(ctx, no, said); err != nil {
			return false, err
		}
	}
	all := append(no, open...)
	why := cmp.Or(oneLine(said[all[0]].No), "the quick part of the check said no to it")
	if n := len(all) - 1; n > 0 {
		why += fmt.Sprintf(", and %s like it", plural(n, "more commit"))
	}
	return true, j.note(ctx, news, func(p *core.Delivery) {
		p.State, p.Commit, p.Said = wire.DeliverStuck, all[0], ""
		p.Why = fmt.Sprintf("%s. No later commit can repair that. Nothing is pushed until the history of %s is rewritten without it, which only you decide", why, p.From)
		p.Looked, p.Stays, p.Settled, p.Good = j.tip, all, j.tip, ""
		p.Search, p.Undo = nil, nil
		p.Tries, p.Tried, p.Again = 0, "", 0
	})
}

// Slow remembers a quick part that takes too long, so that not each work waits for it. One such answer can come from a
// busy computer. The zero one is ready.
type Slow struct {
	n    int
	till time.Time
	last Answer
}

// Skip gives the last answer while nobody should ask again.
func (s Slow) Skip() (Answer, bool) { return s.last, time.Now().Before(s.till) }

// Heard is called with each answer.
func (s *Slow) Heard(a Answer) {
	if s.last = a; !a.Late {
		s.n = 0
	} else if s.n++; s.n >= mostLate {
		s.till = time.Now().Add(restTime)
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", "; ")), " ")
}
