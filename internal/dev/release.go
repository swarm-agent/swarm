package dev

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"swarm/internal/run"
	"swarm/wire"
)

// A Swarm that was installed ready-built looks for a newer release, loads it and tries it. It goes
// over to it like to a commit in dev mode, but only when the person says so. See docs/updates.md.

const (
	Releases   = "https://github.com/swarm-agent/swarm/releases"
	oldSwarm   = "0.1.59"         // the last release of the Swarm before this one, which shares nothing with it
	lookAgain  = 6 * time.Hour    // for a newer release
	askAgain   = 30 * time.Minute // when that did not work
	loadTime   = time.Hour
	mostLoaded = 1 << 30 // bytes of the archive, and of each program in it
)

// release is the version of a ready-built Swarm, such as 0.2.0. Only the build of a release puts it
// in, with -ldflags "-X swarm/internal/dev.release=0.2.0".
var release string

// Release is that version, or empty if this Swarm was not installed ready-built.
func Release() string { return release }

// loaded is a release that lies on the disk.
type loaded struct{ version, sum string }

func numbers(version string) (n [3]int, ok bool) {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || strconv.Itoa(v) != p || v < 0 {
			return n, false
		}
		n[i] = v
	}
	return n, true
}

// newer says whether a is a version that comes after b. What is not a version comes after none.
func newer(a, b string) bool {
	x, ok := numbers(a)
	y, too := numbers(b)
	if !ok || !too {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// isRelease tells the version of a release from a commit.
func isRelease(id string) bool { _, ok := numbers(id); return ok }

// called is what a version or a commit is called in a sentence.
func called(id string) string {
	if isRelease(id) {
		return "version " + id
	}
	return fmt.Sprintf("commit %.9s", id)
}

// CheckReleases says whether releases can be loaded from an address. On the way nobody may change
// them, so it is https, or this computer.
func CheckReleases(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	return safe(u)
}

func safe(u *url.URL) error {
	if u.Scheme == "https" && u.Host != "" || u.Scheme == "http" && u.Hostname() == "127.0.0.1" {
		return nil
	}
	return fmt.Errorf("releases are loaded only over https, and not from %s", u.Redacted())
}

func (u *Updater) get(ctx context.Context, address string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	c := http.Client{CheckRedirect: func(r *http.Request, before []*http.Request) error {
		if strings.Contains(r.URL.Path, "/tag/") { // it names the newest release, which is all that is asked
			return http.ErrUseLastResponse
		}
		if len(before) > 9 {
			return errors.New("it leads on and on")
		}
		return safe(r.URL)
	}}
	return c.Do(r)
}

// newest is the version of the release that is marked as the latest one. It is empty if there is none.
func (u *Updater) newest(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	a, err := u.get(ctx, u.releases+"/latest")
	if err != nil {
		return "", err
	}
	defer a.Body.Close()
	if a.StatusCode >= 400 {
		return "", errors.New(a.Status)
	}
	to, err := a.Location()
	if err != nil {
		return "", nil // it leads to no release
	}
	version, _ := strings.CutPrefix(path.Base(to.Path), "v")
	return version, nil
}

func (u *Updater) archive() string { return u.home.file("release", "swarm.tar.gz") }

// load brings a release onto the disk, if it arrives whole.
func (u *Updater) load(ctx context.Context, version string) (l loaded, err error) {
	ctx, cancel := context.WithTimeout(ctx, loadTime)
	defer cancel()
	from := fmt.Sprintf("%s/download/v%s/swarm-linux-x86_64.tar.gz", u.releases, version)
	fetch := func(address string, most int64, to io.Writer) error {
		a, err := u.get(ctx, address)
		if err != nil {
			return err
		}
		defer a.Body.Close()
		if a.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", address, a.Status)
		}
		n, err := io.Copy(to, io.LimitReader(a.Body, most+1))
		if err == nil && n > most {
			err = fmt.Errorf("%s is too large", address)
		}
		return err
	}
	var said strings.Builder
	if err := fetch(from+".sha256", 4096, &said); err != nil {
		return l, err
	}
	want, _, _ := strings.Cut(strings.TrimSpace(said.String()), " ")
	want = strings.ToLower(want)
	if b, err := hex.DecodeString(want); err != nil || len(b) != 32 {
		return l, fmt.Errorf("%s.sha256 has no checksum", from)
	}
	if err := os.MkdirAll(filepath.Dir(u.archive()), 0o700); err != nil {
		return l, err
	}
	l = loaded{version, want}
	if got, err := sum(u.archive()); err == nil && got == want {
		return l, nil // from before a restart
	}
	return l, whole(u.archive(), 0o600, func(f *os.File) error {
		h := sha256.New()
		if err := fetch(from, mostLoaded, io.MultiWriter(f, h)); err != nil {
			return err
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			return fmt.Errorf("%s did not arrive as it is there: its checksum is another one", from)
		}
		return nil
	})
}

// unpack takes the two programs and their licenses out of the archive, and nothing else that may be in it.
func (u *Updater) unpack(l loaded, to string) error {
	if got, err := sum(u.archive()); err != nil || got != l.sum {
		return errors.Join(err, errors.New("what was loaded is not on the disk any more as it was"))
	}
	if err := errors.Join(os.RemoveAll(to), os.MkdirAll(to, 0o700)); err != nil {
		return err
	}
	f, err := os.Open(u.archive())
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return blame{err}
	}
	missing := map[string]bool{"swarm": true, "swarm-app": true}
	take := map[string]os.FileMode{"swarm": 0o755, "swarm-app": 0o755, "LICENSE": 0o644, "LICENSES.txt": 0o644}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF && len(missing) == 0 {
			return nil
		}
		if err != nil {
			return blame{fmt.Errorf("the release does not have both programs, or is damaged: %w", err)}
		}
		name := path.Clean(h.Name)
		if take[name] == 0 || h.Typeflag != tar.TypeReg || h.Size > mostLoaded {
			continue
		}
		if err := whole(filepath.Join(to, name), take[name], func(f *os.File) error { _, err := io.Copy(f, t); return err }); err != nil {
			return err
		}
		delete(missing, name)
	}
}

// try looks whether a loaded release works here, without touching what runs. Its programs lie in
// the folder afterwards.
func (u *Updater) try(ctx context.Context, l loaded, at string) (b built, err error) {
	b.Commit = l.version
	if err := u.unpack(l, at); err != nil {
		return b, err
	}
	swarm := filepath.Join(at, "swarm")
	said, err := u.step(ctx, "the new Swarm does not start", at, nil, swarm, "version")
	if err != nil {
		return b, err
	}
	if want := Name(l.version, l.version); strings.TrimSpace(said) != want {
		return b, blame{fmt.Errorf("it should be %q, and calls itself %q", want, tail(said, 100))}
	}
	if exists(app(u.program)) {
		if _, err := u.step(ctx, "the new app does not start", at, nil, filepath.Join(at, "swarm-app"), "--version"); err != nil {
			return b, err
		}
	}
	b.From, b.To, err = u.tryDatabase(ctx, func(dir string) error {
		_, err := u.step(ctx, "the update of the database fails on a copy of it", at, nil, swarm, "check", "--dir", dir)
		return err
	})
	return b, err
}

// Name is how a Swarm calls itself, by which an update sees that it got the right one.
func Name(version, release string) string {
	if release != "" {
		return "swarm " + release + " (release)"
	}
	return "swarm " + version
}

// room says what is in the way of a newer release, before anything is loaded.
func (u *Updater) room() error {
	if _, err := restarts(); err != nil {
		return err
	}
	folder := filepath.Dir(u.program)
	f, err := os.CreateTemp(folder, ".swarm-update")
	if err != nil {
		return fmt.Errorf("Swarm cannot write to %s, where its programs are. Update it in the way it was installed", folder)
	}
	f.Close()
	os.Remove(f.Name())
	need := int64(1 << 30)
	if f, err := os.Stat(u.home.database()); err == nil {
		need += 3 * f.Size()
	}
	if free, err := run.Room(string(u.home)); err != nil || free < need {
		return errors.Join(err, fmt.Errorf("the disk has only %.1f GB free, and an update needs %.1f", float64(free)/(1<<30), float64(need)/(1<<30)))
	}
	return nil
}

// change tells everybody how it is.
func (u *Updater) change(f func(*wire.Release)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	f(&u.rel)
}

func (u *Updater) is(state, newer, why string) {
	u.change(func(r *wire.Release) { r.State, r.Newer, r.Why = state, newer, why })
}

// Update is for the person: to that version Swarm goes over now. Without one it only looks at once.
func (u *Updater) Update(version string) error {
	if release == "" {
		return errors.New("this Swarm was not installed ready-built, so releases are not for it: build it anew, or use \"swarm dev on\"")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.now.On {
		return errors.New("dev mode is on, and keeps this Swarm at the newest commit")
	}
	if version == "" {
		u.rel.State = wire.DevLooks
		u.Look()
		return nil
	}
	if u.rel.Newer != version || u.rel.State != wire.ReleaseReady && u.rel.State != wire.DevFailed {
		return fmt.Errorf("Swarm %s is not ready", version)
	}
	select {
	case u.wanted <- version:
		u.rel.State, u.rel.Why = wire.DevRestarts, ""
	default:
	}
	return nil
}

// keep looks for releases until the setting of dev mode may have changed. It says whether a newer
// Swarm is ready to take over, which only the person can want.
func (u *Updater) keep(ctx context.Context) (ready bool) {
	if release == "" {
		select {
		case <-u.nudge:
		case <-ctx.Done():
		}
		return false
	}
	select {
	case <-u.wanted: // from before
	default:
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-u.nudge:
			cancel()
		case <-ctx.Done():
		}
	}()
	u.change(func(r *wire.Release) { r.State, r.Failed = wire.DevLooks, u.failed(true) })
	var again time.Time // by the clock, which goes on while the computer sleeps
	for ctx.Err() == nil {
		if now := time.Now().Round(0); !now.Before(again) {
			again = now.Add(lookAgain)
			if err := u.seek(ctx); err != nil && ctx.Err() == nil {
				again = now.Add(askAgain)
				log.Printf("update: %v", err)
			}
		}
		select {
		case version := <-u.wanted:
			if u.take(ctx, version) {
				return true
			}
		case <-time.After(time.Minute):
		case <-ctx.Done():
		}
	}
	return false
}

// seek looks for a newer release, loads it and tries it. An error is one that may be gone the next time,
// such as no network: then all stays as it is.
func (u *Updater) seek(ctx context.Context) error {
	was := u.ready.version
	before := func(why string) {
		if was != "" {
			u.is(wire.ReleaseReady, was, "")
		} else {
			u.is(wire.DevNewest, "", why)
		}
	}
	version, err := u.newest(ctx)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		before("the releases could not be looked at: " + err.Error())
		return err
	}
	u.change(func(r *wire.Release) { r.Looked = time.Now().UnixMilli() })
	if !newer(version, release) || !newer(version, oldSwarm) {
		u.ready = loaded{}
		os.RemoveAll(u.home.file("release"))
		u.is(wire.DevNewest, "", "")
		return nil
	}
	if version == was {
		before("")
		return nil
	}
	if f, ok := u.home.state().Failed[version]; ok {
		u.is(wire.DevFailed, version, "")
		u.change(func(r *wire.Release) { r.Failed = &f })
		return nil
	}
	l, err := u.bring(ctx, version)
	if err == nil {
		at := u.home.file("release", "new")
		_, err = u.try(ctx, l, at)
		os.RemoveAll(at)
	}
	var its blame
	switch {
	case err == nil:
		u.ready = l
		u.is(wire.ReleaseReady, version, "")
		log.Printf("update: version %s is ready. Swarm goes over to it when you say so", version)
		return nil
	case ctx.Err() != nil:
	case errors.As(err, &its): // nobody asked for it yet, so nobody is told
		u.ready = loaded{}
		u.refuse(version, err, true)
	default:
		u.ready = loaded{}
		u.is(wire.DevStuck, version, err.Error())
		return err
	}
	return nil
}

func (u *Updater) bring(ctx context.Context, version string) (l loaded, err error) {
	u.is(wire.ReleaseLoads, version, "")
	if u.program, err = Program(); err != nil {
		return l, err
	}
	if err := os.MkdirAll(u.home.file("old"), 0o700); err != nil {
		return l, err
	}
	if err := u.room(); err != nil {
		return l, err
	}
	return u.load(ctx, version)
}

// refuse notes that a release does not work here, so it is not offered again by itself.
func (u *Updater) refuse(version string, why error, quiet bool) {
	log.Printf("update: version %s is not taken: %v", version, why)
	if err := u.home.fail(version, why.Error()); err != nil {
		log.Printf("update: %v", err)
	}
	if quiet {
		s := u.home.state()
		s.Told = true
		if err := u.home.write("state.json", s); err != nil {
			log.Printf("update: %v", err)
		}
	}
	f := u.failed(true)
	u.change(func(r *wire.Release) { r.State, r.Newer, r.Why, r.Failed = wire.DevFailed, version, "", f })
}

// take prepares everything for a release that the person wants, and says whether it can take over now.
func (u *Updater) take(ctx context.Context, version string) bool {
	l, err := u.ready, error(nil)
	if l.version != version { // it did not work before, and is to be tried again
		l, err = u.bring(ctx, version)
	}
	u.is(wire.DevRestarts, version, "")
	at := u.home.file("release", "new")
	defer os.RemoveAll(at)
	var b built
	if err == nil {
		b, err = u.try(ctx, l, at) // again: the database is another one than hours ago
	}
	if err == nil {
		b.Swarm, err = place(filepath.Join(at, "swarm"), next(u.program))
	}
	if err == nil && exists(app(u.program)) {
		b.App, err = u.placeApp(filepath.Join(at, "swarm-app"))
	}
	for _, path := range licenses(u.program) {
		// Only where the installer has put them: elsewhere nobody would know what they belong to.
		if from := filepath.Join(at, filepath.Base(path)); err == nil && exists(path) && exists(from) {
			if err = copyFile(from, next(path)); err == nil {
				err = os.Chmod(next(path), 0o644)
			}
		}
	}
	if err == nil && ctx.Err() == nil {
		if err = u.prepare(b); err == nil {
			u.core.Hold(endTime)
			return true
		}
	}
	os.Remove(next(u.program))
	os.Remove(next(app(u.program)))
	for _, path := range licenses(u.program) {
		os.Remove(next(path))
	}
	var its blame
	switch {
	case ctx.Err() != nil:
	case errors.As(err, &its):
		u.ready = loaded{}
		u.refuse(version, err, false)
	default:
		log.Printf("update: %v", err)
		if u.ready.version == version {
			u.is(wire.ReleaseReady, version, err.Error())
		} else {
			u.is(wire.DevFailed, version, err.Error())
		}
	}
	return false
}
