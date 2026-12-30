package repo

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"swarm/internal/run"
)

// Remote is a branch in a repository somewhere else, to which Swarm delivers. Nothing but
// this file talks to one.
type Remote struct {
	Address, Branch string
	Key             string // the path of an SSH key. Only ssh reads it
}

// What can be wrong with a remote.
var (
	ErrAway    = errors.New("the remote cannot be reached") // it can be there again later
	ErrDenied  = errors.New("the remote lets nobody in")    // until a person does something
	ErrRefused = errors.New("the push was refused")
)

const (
	askTime   = 2 * time.Minute
	fetchTime = 15 * time.Minute
	pushTime  = 30 * time.Minute
)

// brings is where the newest commit of a remote is, when it has something that is not here.
// An agent that brings it in needs no network and no key. Save and Land keep such a commit
// as what the work also stands on; from everything else that agents commit by themselves
// they take only the files.
const brings = "refs/swarm/remote/"

// brought names the commits of remotes that one commit stands on and another one does not.
func (r Repo) brought(ctx context.Context, all, than string) ([]string, error) {
	if !r.brings() {
		return nil, nil
	}
	out, err := git(ctx, r.Root, nil, "for-each-ref", "--format=%(objectname)", "--merged="+all, "--no-merged="+than, brings)
	list := strings.Fields(out)
	slices.Sort(list)
	return slices.Compact(list), err
}

// brings says whether there is any such commit. Mostly there is none, and every Save asks, so it
// looks where Git keeps them instead of starting it.
func (r Repo) brings() bool {
	if _, err := os.Stat(filepath.Join(r.common, brings)); err == nil {
		return true
	}
	packed, err := os.ReadFile(filepath.Join(r.common, "packed-refs"))
	return err == nil && bytes.Contains(packed, []byte(" "+brings))
}

// brought are those that the agent merged in its copy, also if it did not finish that with a commit.
func (c *Copy) brought(ctx context.Context) (list []string, err error) {
	if !c.Repo.brings() {
		return nil, nil
	}
	for _, name := range []string{"HEAD", "MERGE_HEAD"} {
		at, err := git(ctx, c.Dir, nil, "rev-parse", "--verify", "--quiet", name+"^{commit}")
		if err != nil {
			continue
		}
		some, err := c.Repo.brought(ctx, strings.TrimSpace(at), c.tip)
		if err != nil {
			return nil, err
		}
		list = append(list, some...)
	}
	slices.Sort(list)
	return slices.Compact(list), nil
}

// ask runs Git for a remote, without anybody who could answer a question.
func (r Repo) ask(ctx context.Context, f *run.Runner, to Remote, most time.Duration, job run.Job, args ...string) (out string, err error) {
	limit, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	ssh := "ssh -o BatchMode=yes -o ConnectTimeout=20 -o ServerAliveInterval=15"
	if to.Key != "" {
		ssh += " -o IdentitiesOnly=yes -i '" + strings.ReplaceAll(to.Key, "'", `'\''`) + "'"
	} else if own, err := git(ctx, r.Root, nil, "config", "--get", "core.sshCommand"); err == nil {
		ssh = strings.TrimSpace(own)
	}
	var wrote, said limited
	job.Args, job.Dir, job.Out, job.Err = append([]string{"git"}, args...), r.Root, &wrote, &said
	job.Env = append(job.Env, "GIT_SSH_COMMAND="+ssh, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "SSH_ASKPASS_REQUIRE=never", "LC_ALL=C")
	code, err := f.Run(limit, job)
	switch {
	case ctx.Err() != nil:
		return "", context.Cause(ctx)
	case limit.Err() != nil:
		return "", fmt.Errorf("%w: no answer in %s", ErrAway, most)
	case err != nil:
		return "", err
	case code == 0:
		return wrote.String(), nil
	case code == run.Killed:
		return "", fmt.Errorf("%w: the system ended Git, perhaps for its memory", ErrAway)
	}
	text := short(said.String())
	if code != 128 { // Git was there and the other side, or a hook, said no
		return wrote.String(), &exitError{code, text}
	}
	low := strings.ToLower(text)
	for _, s := range []string{"permission denied", "host key verification failed", "identity file", "not found", "does not exist", "does not appear to be a git repository",
		"authentication failed", "could not read username", "could not read password", "read only", "read-only", " denied to ", "error: 401", "error: 403", "no such file"} {
		if strings.Contains(low, s) {
			return "", fmt.Errorf("%w: %s", ErrDenied, text)
		}
	}
	return "", fmt.Errorf("%w: %s", ErrAway, text)
}

// short is what a program said, without what every failure of ssh and of a push says.
func short(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "remote:"))
		if l == "" || strings.HasPrefix(l, "Please make sure") || strings.HasPrefix(l, "and the repository exists") || strings.HasPrefix(l, "hint:") ||
			strings.HasPrefix(l, "To ") || strings.HasPrefix(l, "error: failed to push some refs") || l == "fatal: Could not read from remote repository." {
			continue
		}
		keep = append(keep, l)
	}
	if n := len(keep); n > 12 {
		keep = keep[n-12:]
	}
	text := strings.Join(keep, " ")
	return cmp.Or(text[max(0, len(text)-1000):], "Git did not say why")
}

// Newest is the commit on the branch of a remote, or empty if there is no such branch yet.
func (r Repo) Newest(ctx context.Context, f *run.Runner, to Remote) (string, error) {
	name := "refs/heads/" + to.Branch
	out, err := r.ask(ctx, f, to, askTime, run.Job{}, append(append([]string{}, safe...), "ls-remote", "--", to.Address, name)...)
	for _, l := range strings.Split(out, "\n") {
		if id, ref, _ := strings.Cut(l, "\t"); ref == name && err == nil {
			return id, nil
		}
	}
	return "", err
}

// Bring fetches the branch of a remote to where agents can merge it, and gives its commit.
func (r Repo) Bring(ctx context.Context, f *run.Runner, to Remote) (string, error) {
	ref := brings + to.Branch
	_, err := r.ask(ctx, f, to, fetchTime, run.Job{}, append(append([]string{}, safe...), "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--recurse-submodules=no",
		"--", to.Address, "+refs/heads/"+to.Branch+":"+ref)...)
	if err != nil {
		return "", err
	}
	return r.commit(ctx, ref)
}

// Brought ends that, once all of it is in the branch here.
func (r Repo) Brought(ctx context.Context, branch string) {
	if _, err := r.commit(ctx, brings+branch); err == nil {
		git(ctx, r.Root, nil, "update-ref", "-d", brings+branch)
	}
}

// Has says whether a commit is here at all.
func (r Repo) Has(ctx context.Context, commit string) bool {
	_, err := r.commit(ctx, commit)
	return err == nil
}

// Holds says whether a commit is the other one, or came after it.
func (r Repo) Holds(ctx context.Context, all, one string) bool { return r.holds(ctx, all, one) }

// Follows says whether a commit was made right on top of the other one.
func (r Repo) Follows(ctx context.Context, commit, before string) bool {
	at, err := r.commit(ctx, commit+"^")
	return err == nil && at == before
}

// Push puts exactly this commit on the branch of a remote, if that only goes forward. It is
// the only thing that Swarm does in a repository of the person with their hooks on.
func (r Repo) Push(ctx context.Context, f *run.Runner, to Remote, commit string) error {
	out, err := r.ask(ctx, f, to, pushTime, run.Job{Heavy: true}, "push", "--porcelain", "--no-force", "--no-follow-tags", "--recurse-submodules=no", "--no-signed",
		"--", to.Address, commit+":refs/heads/"+to.Branch)
	var x *exitError
	if !errors.As(err, &x) {
		return err
	}
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Split(l, "\t"); f[0] == "!" && len(f) == 3 {
			return fmt.Errorf("%w: %s %s", ErrRefused, f[2], x.said)
		}
	}
	return fmt.Errorf("%w: %s", ErrRefused, x.said)
}

// Arrival is a commit on a branch.
type Arrival struct{ Commit, Title string }

// Arrivals lists what is new on a branch up to a commit, the newest first and at most 200.
// Without a commit to count from it is only the last one.
func (r Repo) Arrivals(ctx context.Context, from, to string) (list []Arrival, err error) {
	args := []string{"log", "--first-parent", "--no-show-signature", "--format=%H %s", "-n"}
	if from == "" {
		args = append(args, "1", to)
	} else {
		args = append(args, "200", to, "^"+from)
	}
	out, err := git(ctx, r.Root, nil, append(args, "--")...)
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if id, title, _ := strings.Cut(l, " "); id != "" {
			list = append(list, Arrival{id, title})
		}
	}
	return list, err
}

// Unpushed lists the commits up to one that a remote does not have, the oldest first, also those that a merge brought.
// Those up to looked are left out, if that is given. Without a commit of the remote it is only the last one.
func (r Repo) Unpushed(ctx context.Context, there, looked, to string) ([]string, error) {
	args := []string{"rev-list", "--reverse", to}
	if there == "" {
		args = append(args, "-n", "1")
	} else {
		args = append(args, "^"+there)
	}
	if looked != "" && r.Has(ctx, looked) {
		args = append(args, "^"+looked)
	}
	out, err := git(ctx, r.Root, nil, append(args, "--")...)
	return strings.Fields(out), err
}

// Place puts a commit into a new folder for a check. It is a repository of its own, on the
// branch from, and knows the branch of the remote as its upstream: @{upstream}..HEAD is what
// is new. It has all that is here to read, and nothing done in it reaches the person's.
func (r Repo) Place(ctx context.Context, f *run.Runner, dir, from, commit string, to Remote, there string) error {
	form, err := git(ctx, r.Root, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	if _, err := git(ctx, filepath.Dir(dir), nil, "init", "--quiet", "--template=", "--object-format="+strings.TrimSpace(form), "--initial-branch="+from, "--", dir); err != nil {
		return err
	}
	own := filepath.Join(dir, ".git")
	if err := os.MkdirAll(filepath.Join(own, "objects", "info"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(own, "objects", "info", "alternates"), []byte(filepath.Join(r.common, "objects")+"\n"), 0o644); err != nil {
		return err
	}
	if b, err := os.ReadFile(filepath.Join(r.common, "shallow")); err == nil {
		if err := os.WriteFile(filepath.Join(own, "shallow"), b, 0o644); err != nil {
			return err
		}
	}
	tags, err := git(ctx, r.Root, nil, "for-each-ref", "--format=%(objectname) %(refname)", "refs/tags")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(own, "packed-refs"), []byte(tags), 0o644); err != nil {
		return err
	}
	refs := "create refs/heads/" + from + " " + commit + "\n"
	if there != "" {
		refs += "create refs/remotes/origin/" + to.Branch + " " + there + "\n"
	}
	if _, err := git(ctx, dir, []byte(refs), "update-ref", "--stdin"); err != nil {
		return err
	}
	for _, kv := range [][2]string{{"remote.origin.url", to.Address}, {"remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"},
		{"branch." + from + ".remote", "origin"}, {"branch." + from + ".merge", "refs/heads/" + to.Branch}} {
		if _, err := git(ctx, dir, nil, "config", kv[0], kv[1]); err != nil {
			return err
		}
	}
	var said limited
	code, err := f.Run(ctx, run.Job{Args: append(append([]string{"git"}, safe...), "reset", "--quiet", "--hard", commit), Dir: dir,
		Env: []string{"GIT_LFS_SKIP_SMUDGE=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}, Out: &said})
	if err == nil && code != 0 {
		err = &exitError{code, strings.TrimSpace(said.String())}
	}
	return err
}

// Names says whether these can be names of branches.
func (r Repo) Names(ctx context.Context, branches ...string) bool {
	for _, b := range branches {
		if _, err := git(ctx, r.Root, nil, "check-ref-format", "refs/heads/"+b); err != nil || strings.HasPrefix(b, "-") {
			return false
		}
	}
	return true
}
