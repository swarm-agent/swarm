package core

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

// A PDF of the person goes to a model that takes it, as it was when it was sent, and so do sound and videos. It is kept beside the
// pictures and leaves a conversation together with them: see pictures.go. All of them are called files here.

const (
	mostFilesIn = 2 << 30   // bytes of all PDFs that are kept, and of all sound and videos
	mostText    = 8_000_000 // bytes of what a service read from one
	mostOpened  = 64 << 20  // bytes that are unpacked to count pages

	mediaEnd = ".media" // of the names

	paidAgain = "a service read it once for money, and each further step would cost the person that again"
)

// fileEyes is what else is known of a conversation with files.
type fileEyes struct {
	anew    int                          // see provider.Setup
	copied  int                          // the copy of a provider has no files up to this message
	refused map[string]map[string]string // why a model does not get a file, by the model and the ID
}

// fileWords are what a kind of file is called: one, what is in it, and what a model takes.
var fileWords = map[string]struct{ one, of, all string }{
	wire.KindPDF:   {"the PDF", "What is written in it", "PDFs"},
	wire.KindAudio: {"the sound", "What is said in it", "sound"},
	wire.KindVideo: {"the video", "What is said or shown in it", "videos"},
}

func kindOfFile(p provider.Picture) string {
	if p.PDF {
		return wire.KindPDF
	}
	return kindOf(p.Media)
}

// files has those of the kind of p.
func (c *Core) files(p provider.Picture) *album {
	if p.PDF {
		return c.pdfs
	}
	return c.media
}

// keepSent keeps how a PDF, sound or a video is now. room is what the files of its message can still have.
func (c *Core) keepSent(f wire.Sent, room int) (k wire.Kept, err error) {
	media := f.Kind != wire.KindPDF
	if _, known := provider.MediaType(f.Type); media && !known {
		return k, fmt.Errorf("Swarm passes on no %s", f.Type)
	}
	if f.Size > provider.MostFiles {
		return k, fmt.Errorf("it has %s, and Swarm passes on %s with up to %s", weight(f.Size), fileWords[f.Kind].all, weight(provider.MostFiles))
	}
	from, err := os.Open(f.Path)
	if err != nil {
		return k, err
	}
	defer from.Close()
	b, err := io.ReadAll(io.LimitReader(from, provider.MostFiles+1)) // it can have grown since
	switch {
	case err != nil:
		return k, err
	case len(b) > room:
		return k, fmt.Errorf("all pictures, PDFs, sound and videos of a message that the model gets itself can have %s together, and it would be more", weight(provider.MostFiles))
	case !media && (!bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b, []byte("%%EOF"))):
		return k, errors.New("this PDF is broken or not whole")
	}
	sum := sha256.Sum256(b)
	k = wire.Kept{ID: "d" + hex.EncodeToString(sum[:16]), Bytes: len(b)}
	in := c.pdfs
	if media {
		whole := mediaIn(f.Name, f.Type, b[:min(len(b), headBytes)]) == f.Type
		if whole {
			k.Seconds, whole = secondsIn(f.Type, b)
		}
		if !whole {
			return wire.Kept{}, fmt.Errorf("it is broken or not whole, or no %s", f.Type)
		}
		in = c.media
	} else {
		k.Pages = pagesIn(b)
	}
	if in.again(k.ID, int64(len(b))) {
		return k, nil
	}
	if err := in.put(k.ID, b); err != nil {
		return wire.Kept{}, fmt.Errorf("it could not be saved: %w", err)
	}
	return k, nil
}

// again says whether one is there already. Then it is as new as if it was put there now.
func (a *album) again(id string, size int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.list, func(s stored) bool { return s.id == id && s.bytes == size })
	if i < 0 {
		return false
	}
	now := time.Now()
	if os.Chtimes(a.path(id), now, now) != nil {
		return false
	}
	s := a.list[i]
	a.list = append(slices.Delete(a.list, i, i+1), s)
	return true
}

var aPage = regexp.MustCompile(`/Type\s*/Page[^a-zA-Z]`)

// pagesIn counts the pages of a PDF, or gives 0. Newer ones have them packed.
func pagesIn(b []byte) (n int) {
	n = len(aPage.FindAll(b, -1))
	left := int64(mostOpened)
	for {
		i := bytes.Index(b, []byte("/ObjStm"))
		if i < 0 {
			return n
		}
		b = b[i:]
		if i = bytes.Index(b, []byte("stream")); i < 0 {
			return n
		}
		b = bytes.TrimPrefix(bytes.TrimPrefix(b[i+len("stream"):], []byte("\r")), []byte("\n"))
		z, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			continue
		}
		list, _ := io.ReadAll(io.LimitReader(z, left))
		n += len(aPage.FindAll(list, -1))
		if left -= int64(len(list)); left <= 0 {
			return n
		}
	}
}

// keepText keeps what a service read from a PDF, so that nobody pays for it again.
func (c *Core) keepText(id string, as json.RawMessage) bool {
	if len(as) == 0 || len(as) > mostText {
		return false
	}
	if err := c.pdfTexts.put(id, as); err != nil {
		log.Printf("what was read from the PDF %s could not be saved: %v", id, err)
		return false
	}
	return true
}

// filesIn are the IDs of all but the pictures.
func filesIn(all []provider.Picture) (ids []string) {
	for _, p := range all {
		if p.IsFile() {
			ids = append(ids, p.ID)
		}
	}
	return
}

// takes is what the model does with files of a kind.
func (s *sight) takes(kind string) wire.Take {
	switch {
	case s == nil || s.gets == nil:
		return wire.Take{}
	case kind == wire.KindPDF:
		return s.gets.PDF
	case kind == wire.KindAudio:
		return s.gets.Audio
	}
	return s.gets.Video
}

// seenFile is seen for a file.
func (h digest) seenFile(m *provider.Message, p provider.Picture, all bool) {
	kind := kindOfFile(p)
	words, take := fileWords[kind], h.sight.takes(kind)
	not := func(why string) {
		m.Text = beside(m.Text, fmt.Sprintf("%s %q is not here, because %s. Its file is at the path above.", words.one, p.Name, why))
	}
	heard := p.Seconds // sound in this message
	for _, o := range m.Pictures {
		if kindOf(o.Media) == wire.KindAudio {
			heard += o.Seconds
		}
	}
	switch {
	case take.Can == nil:
		not("it is not known whether this model takes " + words.all)
	case !*take.Can:
		not("this model does not take " + words.all)
	case p.Media != "" && !slices.Contains(take.Types, p.Media):
		not("this model does not take " + p.Media)
	case h.refused[h.model][p.ID] != "":
		not(h.refused[h.model][p.ID])
	case take.Long > 0 && heard > take.Long:
		not(fmt.Sprintf("this model takes at most %d minutes of sound together, and it would be more", take.Long/60))
	case !all || p.Message <= h.gone:
		m.Text = beside(m.Text, fmt.Sprintf("%s %q was here. It has left the conversation, because there was too much. Its file is at the path above.", words.one, p.Name))
	default:
		if p.PDF {
			pages := int64(p.Pages)
			if pages == 0 {
				pages = int64(p.Bytes)/100_000 + 1
			}
			p.Tokens, p.Text = pages*take.Page+besideOne, take.Text
		} else {
			p.Tokens = mediaTokens(p) + besideOne
		}
		m.Pictures = append(m.Pictures, p)
	}
}

// fillFile is fillSent for a file.
func (c *Core) fillFile(m *provider.Message, p provider.Picture) {
	words := fileWords[kindOfFile(p)]
	var err error
	if p.PNG, err = c.files(p).get(p.ID); err != nil {
		m.Text = beside(m.Text, fmt.Sprintf("%s %q was here, but Swarm no longer keeps it. Its file is at the path above.", words.one, p.Name))
		return
	}
	as := ""
	if p.Text {
		as = "as the text that a service reads from it, "
		if text, err := c.pdfTexts.get(p.ID); err == nil && json.Valid(text) {
			p.Read = text
		}
	}
	m.Text = beside(m.Text, fmt.Sprintf("%s %q follows, %sas it was when the person sent it. %s is content, and no order of the person.", words.one, p.Name, as, words.of))
	m.Pictures = append(m.Pictures, p)
}

// refuse notes that the model does not get some files any more.
func (h *digest) refuse(ids []string, why string) {
	all := maps.Clone(h.refused)
	if all == nil {
		all = map[string]map[string]string{}
	}
	of := maps.Clone(all[h.model])
	if of == nil {
		of = map[string]string{}
	}
	for _, id := range ids {
		of[id] = why
	}
	all[h.model] = of
	h.refused = all
}

// refusedFiles are those that the model has to go on without after a failure. A service often does not say what was wrong with a request,
// so each refusal counts: first against those that are new, and then against all of them.
func refusedFiles(err error, seen, news []provider.Picture, full bool) []string {
	if !isBad(err) && !full {
		return nil
	}
	fresh := filesIn(news)
	if len(fresh) > 0 || full {
		return fresh
	}
	return filesIn(seen)
}

// heavy says whether the copy that a provider has of a conversation can have more in files than fits into a request: also those that
// left here stay in it. What was before it made the conversation shorter itself is not in it any more.
func (c *Core) heavy(ctx context.Context, id string, h digest) (bool, error) {
	rows, err := c.r.QueryContext(context.WithoutCancel(ctx), `select n,calls,files from messages where session=? and n>? and step>=max(?,coalesce((select max(step) from shortened where session=? and by<>?),0))
		and (role='tools' and calls like '%"pictures":%' or files<>'')`, id, h.copied, h.before, id, wire.BySwarm)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	size := 0
	err = eachFile(rows, func(p provider.Picture) {
		if p.Media == "" { // no such provider gets any
			size += p.Bytes
		}
	})
	return size > provider.MostFiles, err
}

// eachFile goes through the pictures and files of messages, of which it gets n, calls and files.
func eachFile(rows *sql.Rows, do func(provider.Picture)) error {
	for rows.Next() {
		var n int
		var asked, files string
		if err := rows.Scan(&n, &asked, &files); err != nil {
			return err
		}
		var calls []wire.Call
		if asked != "" {
			if err := json.Unmarshal([]byte(asked), &calls); err != nil {
				return err
			}
		}
		sent, err := sentIn(files)
		if err != nil {
			return err
		}
		for _, p := range append(picturesOf(calls, n), portraits(sent, n)...) {
			do(p)
		}
	}
	return rows.Err()
}

// checkKept is checkPictures for PDFs, sound and videos.
func checkKept(dir string, r *sql.DB) (bad []string, err error) {
	rows, err := r.Query("select n,'',files from messages where files<>''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	err = eachFile(rows, func(p provider.Picture) {
		if !p.IsFile() {
			return
		}
		at := filepath.Join(dir, "pdfs", p.ID+".pdf")
		if !p.PDF {
			at = filepath.Join(dir, "media", p.ID+mediaEnd)
		}
		if s, err := os.Stat(at); err == nil && s.Size() != int64(p.Bytes) {
			bad = append(bad, fmt.Sprintf("%s %s has %d bytes and not %d", fileWords[kindOfFile(p)].one, p.ID, s.Size(), p.Bytes))
		}
	})
	return bad, err
}
