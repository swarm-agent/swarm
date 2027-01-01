package deliver

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/wire"
)

const (
	mostCheck   = 2000
	mostMinutes = 24 * 60
)

// Get gives the delivering of a project, also if it was never set up.
func (d *Deliverer) Get(ctx context.Context, ref string) (wire.Delivery, error) {
	list, err := d.core.Projects(ctx)
	if err != nil {
		return wire.Delivery{}, err
	}
	p, err := core.FindProject(list, ref)
	if err != nil {
		return wire.Delivery{}, err
	}
	now, err := d.core.Delivery(ctx, p.ID)
	return now.Delivery, err
}

// Change is for the person only. The folder and the branch here are fixed when it is turned on,
// so that no later change of the project's card changes what is delivered.
func (d *Deliverer) Change(ctx context.Context, ref string, in wire.DeliveryChange) (wire.Delivery, error) {
	list, err := d.core.Projects(ctx)
	if err != nil {
		return wire.Delivery{}, err
	}
	p, err := core.FindProject(list, ref)
	if err != nil {
		return wire.Delivery{}, err
	}
	now, err := d.core.Delivery(ctx, p.ID)
	if err != nil {
		return wire.Delivery{}, err
	}
	was := now.DeliverySetting
	set, err := changed(ctx, p, was, in)
	if err != nil {
		return wire.Delivery{}, err
	}
	now, err = d.core.SetDelivery(ctx, p.ID, func(at *core.Delivery) error {
		if at.DeliverySetting != was {
			return core.Refuse("somebody else changed this just now: look at it again")
		}
		at.DeliverySetting = set
		return nil
	})
	return now.Delivery, err
}

func changed(ctx context.Context, p wire.Project, set wire.DeliverySetting, in wire.DeliveryChange) (wire.DeliverySetting, error) {
	put := func(to *string, from *string) {
		if from != nil {
			*to = strings.TrimSpace(*from)
		}
	}
	put(&set.Check, in.Check)
	put(&set.Quick, in.Quick)
	put(&set.Remote, in.Remote)
	put(&set.Branch, in.Branch)
	put(&set.Key, in.Key)
	put(&set.Folder, in.Folder)
	put(&set.From, in.From)
	if in.Minutes != nil {
		set.Minutes = *in.Minutes
	}
	if in.On != nil {
		set.On = *in.On
	}
	if !set.On && in == (wire.DeliveryChange{On: in.On}) { // it always can be turned off, whatever is wrong
		return set, nil
	}
	if set.Minutes < 0 || set.Minutes > mostMinutes {
		return set, core.Refuse("a check can take from 1 to %d minutes", mostMinutes)
	}
	if len(set.Check) > mostCheck || strings.ContainsRune(set.Check, 0) {
		return set, core.Refuse("the check command is too long: %d characters are the most. Put it into a script of the project", mostCheck)
	}
	if len(set.Quick) > mostCheck || strings.ContainsRune(set.Quick, 0) {
		return set, core.Refuse("the quick part is too long: %d characters are the most. Put it into a script of the project", mostCheck)
	}
	if set.Remote != "" {
		remote, err := address(set.Remote)
		if err != nil {
			return set, err
		}
		set.Remote = remote
	}
	if set.Key != "" {
		if set.Key = atHome(set.Key); !filepath.IsAbs(set.Key) || strings.ContainsFunc(set.Key, unicode.IsControl) {
			return set, core.Refuse("the key has to be the full path of a file")
		}
		if strings.HasSuffix(set.Key, ".pub") {
			return set, core.Refuse("%s is the public half of a key. Give the path of the other one: Swarm never reads it", set.Key)
		}
		if f, err := os.Stat(set.Key); err != nil || f.IsDir() {
			return set, core.Refuse("there is no key in %s. Give the path of the file, not the key", set.Key)
		}
	}
	if !set.On {
		return set, nil
	}
	for _, need := range []struct{ value, what string }{{set.Check, "the check command"}, {set.Remote, "the address of the remote"}, {set.Branch, "the branch of the remote"}} {
		if need.value == "" {
			return set, core.Refuse("%s is missing", need.what)
		}
	}
	switch {
	case set.Folder != "":
		set.Folder = atHome(set.Folder)
	case len(p.Folders) == 1:
		set.Folder = p.Folders[0]
	default:
		return set, core.Refuse("%s has %d folders: say which one is delivered", p.Name, len(p.Folders))
	}
	r, err := repo.Find(ctx, set.Folder)
	if err != nil {
		return set, core.Refuse("%v", err)
	}
	if set.Folder = r.Root; !holds(p.Folders, r.Root) {
		return set, core.Refuse("%s is no folder of %s", r.Root, p.Name)
	}
	if set.From == "" {
		if set.From = p.Into; set.From == "" {
			set.From = set.Branch
		}
	}
	if !r.Names(ctx, set.Branch, set.From) {
		return set, core.Refuse("%q and %q have to be names of branches, such as main", set.Branch, set.From)
	}
	if _, err := r.Tip(ctx, set.From); err != nil {
		return set, core.Refuse("%v: say with \"from\" which branch here is delivered", err)
	}
	return set, nil
}

func holds(folders []string, root string) bool {
	for _, f := range folders {
		if real, err := filepath.EvalSymlinks(f); f == root || err == nil && real == root {
			return true
		}
	}
	return false
}

func atHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

var (
	// bare is an address of a well known server without the user, who is git for all of them.
	bare = regexp.MustCompile(`^(github\.com|gitlab\.com|codeberg\.org|bitbucket\.org):[^/]`)
	host = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?[A-Za-z0-9.-]+:[^:]`) // as ssh and scp write it
)

// address checks where to push to. A name such as origin does not count: whoever changes the
// settings of the repository could lead it elsewhere. A login in it is a secret, which has no
// place here, and some kinds of addresses are commands for Git.
func address(s string) (string, error) {
	s = atHome(s)
	kind, rest, whole := strings.Cut(s, "://")
	switch {
	case strings.HasPrefix(s, "-") || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) || strings.Contains(s, "::"):
		return "", core.Refuse("%q is no address of a repository", s)
	case whole:
		server, _, _ := strings.Cut(rest, "/")
		login, _, has := strings.Cut(server, "@")
		if has && (kind != "ssh" || strings.Contains(login, ":")) {
			return "", core.Refuse("this address holds a login. Swarm keeps none: use an address for SSH with a key, or let Git's own credential helper know it")
		}
		if kind != "ssh" && kind != "https" && kind != "http" && kind != "file" {
			return "", core.Refuse("Swarm pushes to addresses with ssh, https or file, not with %s", kind)
		}
		return s, nil
	case filepath.IsAbs(s):
		return s, nil
	case bare.MatchString(s):
		return "git@" + s, nil
	case host.MatchString(s):
		return s, nil
	}
	return "", core.Refuse("%q is no full address. Give one such as git@github.com:me/shop.git, not the name of a remote in the repository", s)
}
