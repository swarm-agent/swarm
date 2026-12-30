package chrome

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	plugin "swarm/chrome"
)

// Chrome starts the helper once and keeps it for as long as it is open itself, so an update of Swarm replaces the program
// under a helper that runs. That one then goes over to the new program:
//
//  1. It tells the plugin that there is a newer one. The plugin wants it once no thread uses it and nothing waits for the
//     person, as only the plugin knows that.
//  2. The new program writes its files. That also shows that it starts. If it does not, all goes on as before.
//  3. The plugin loads itself anew. With that Chrome ends this helper, and starts the new one for the new plugin.

const (
	calm    = time.Second      // so long nothing may be on its way before the plugin loads itself anew
	starts  = 30 * time.Second // for the new program, on a computer with much to do
	another = 10 * time.Minute // until a program that did not work is tried again. One that is replaced is tried at once
)

// program is one that Chrome would start now.
type program struct {
	path string
	file fs.FileInfo
}

func (p *program) same(o *program) bool {
	return p != nil && o != nil && os.SameFile(p.file, o.file) && p.file.Size() == o.file.Size() && p.file.ModTime().Equal(o.file.ModTime())
}

// starting gives the program that the starter leads to, chosen as the starter does it, or nil if there is none.
func starting(dir string) *program {
	b, err := os.ReadFile(starter(dir))
	_, rest, _ := strings.Cut(string(b), "\np='")
	own, _, there := strings.Cut(rest, "'\n[ -x ")
	if err != nil || !there {
		return nil
	}
	for _, path := range []string{strings.ReplaceAll(own, `'\''`, "'"), filepath.Join(dir, "program")} {
		i, err := os.Stat(path)
		if err != nil || i.Mode()&0o111 == 0 {
			continue
		}
		// One beside its place is only tried by an update, and can be gone again: see internal/dev.
		if to, err := filepath.EvalSymlinks(path); err != nil || strings.HasSuffix(to, ".next") || !i.Mode().IsRegular() {
			return nil
		}
		return &program{path, i}
	}
	return nil
}

// over is how it is with the program of this helper. Only keep uses it.
type over struct {
	runs  *program // what was there when this one began
	seen  *program // another one, at the last look
	ready *program // the same, once it stayed as it is
	told  bool     // the plugin was, of that one
	after time.Time
	stale bool // the plugin was already older than this helper
}

// keep brings the plugin newer files, those of this program or of one that took its place.
func (h *helper) keep(ctx context.Context, o over) {
	if o.stale = !fresh(h.dir); o.stale {
		h.tell(map[string]any{"newer": true})
	}
	every := time.NewTicker(look)
	defer every.Stop()
	for {
		select {
		case <-every.C:
			h.look(&o)
		case <-h.free:
			h.refresh(ctx, &o)
		case <-ctx.Done():
			return
		}
	}
}

func (h *helper) look(o *over) {
	now := starting(h.dir)
	switch {
	case now == nil || now.same(o.runs):
		o.seen, o.ready = nil, nil
	case o.runs == nil: // the starter came later
		o.runs = now
	case !now.same(o.seen):
		o.seen, o.ready, o.told, o.after = now, nil, false, time.Time{}
	default:
		o.ready = now
		if !o.told && time.Now().After(o.after) {
			o.told = h.tell(map[string]any{"newer": true})
		}
	}
}

// refresh is for when the plugin says that nobody uses it.
func (h *helper) refresh(ctx context.Context, o *over) {
	next := o.ready != nil && time.Now().After(o.after)
	if !next && !o.stale {
		return
	}
	// The plugin can say so just before it sends the person's answer, and a request can be on its way to it.
	since := time.Now().Add(-calm)
	rest(ctx, calm, nil)
	if ctx.Err() != nil {
		return
	}
	if h.busy(since) {
		h.tell(map[string]any{"newer": true}) // it says so again, now or when it is free
		return
	}
	if next && !starting(h.dir).same(o.ready) {
		o.told = false
		next = false
	}
	if next {
		was := fresh(h.dir)
		err := brings(ctx, o.ready.path, h.dir)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			o.told, o.after = false, time.Now().Add(another)
			if was && !fresh(h.dir) { // it broke off in the middle
				renew(h.dir)
			}
			next = false
		}
	}
	if !next && (!o.stale || renew(h.dir) != nil) {
		return
	}
	if h.busy(since) {
		h.tell(map[string]any{"newer": true})
		return
	}
	h.tell(map[string]any{"fresh": true})
}

// busy says whether something went to or from the plugin since then, or is still on its way to a Swarm.
func (h *helper) busy(since time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.lines {
		if l.State == "up" && l.left.Load() > 0 {
			return true
		}
	}
	return h.moved.After(since)
}

// brings starts another program as the helper, and lets it write its files. It connects to nothing, as no plugin says hello.
func brings(ctx context.Context, program, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, starts)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "chrome-helper", "--dir", dir, "chrome-extension://"+plugin.ID+"/")
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	const please = `{"refresh":true}`
	_, err = in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(please))), please...))
	var m struct{ Fresh bool }
	for err == nil && !m.Fresh {
		var b []byte
		if b, err = hear(out); err == nil {
			err = json.Unmarshal(b, &m)
		}
	}
	if err != nil {
		cancel()
	}
	in.Close()
	return errors.Join(err, cmd.Wait())
}
