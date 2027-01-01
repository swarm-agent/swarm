package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/bench/kit"
	"swarm/wire"
)

// paper plays Anthropic for PDFs. It refuses one that begins with BAD, and one with ODD without a word about why.
type paper struct {
	mu   sync.Mutex
	last string   // the newest request
	got  []string // the PDFs in it, as text
}

func (p *paper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var in struct {
		Messages []struct{ Content json.RawMessage }
	}
	if r.URL.Path != "/v1/messages" || json.Unmarshal(b, &in) != nil || len(in.Messages) == 0 {
		w.WriteHeader(404)
		return
	}
	var got []string
	for _, m := range in.Messages {
		var blocks []struct {
			Type   string
			Source struct{ Data string }
		}
		json.Unmarshal(m.Content, &blocks)
		for _, k := range blocks {
			if k.Type == "document" {
				got = append(got, k.Source.Data)
			}
		}
	}
	p.mu.Lock()
	p.last, p.got = string(b), got
	p.mu.Unlock()
	for _, g := range got {
		b, _ := base64.StdEncoding.DecodeString(g)
		why := map[bool]string{true: "messages.0.content.1.pdf.source.base64.data: The PDF specified was not valid."}[bytes.HasPrefix(b, []byte("%PDF-1.4 BAD"))]
		if bytes.HasPrefix(b, []byte("%PDF-1.4 ODD")) {
			why = "made up"
		}
		if why != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":%q}}`, why)
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	out := &stream{w: w}
	out.event("message_start", object{"message": object{"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-haiku-5-5", "content": []any{},
		"usage": object{"input_tokens": 1000, "output_tokens": 1}}})
	out.text("read")
	out.end("end_turn")
}

// pdfs shows that a PDF reaches Claude Code's model through all of Swarm as it was, that never more goes than Claude Code passes on,
// and that a refused one does not end the conversation.
func pdfs(real string) {
	p := &paper{}
	home := kit.Must(os.MkdirTemp("", "swarm-claudecode"))
	defer os.RemoveAll(home)
	defer inFront(real, home, p).Close()
	_, clean := kit.Build()
	defer clean()
	s := &kit.Swarm{Dir: kit.Must(os.MkdirTemp("", "swarm-bench")), Env: []string{"HOME=" + home, "PATH=" + home + ":" + os.Getenv("PATH")}}
	s.Start()
	defer func() {
		s.End(syscall.SIGTERM)
		if out, err := exec.Command(kit.Bin, "check", "--dir", s.Dir).CombinedOutput(); err != nil {
			say(false, "pdfs", "swarm check: %s", out)
		}
		os.RemoveAll(s.Dir)
	}()
	id := kit.Must(s.C.Create(bg, wire.NewSession{Title: "PDFs", Model: "claude/haiku"})).ID
	put := func(name string, b []byte) wire.NewFile {
		path := filepath.Join(home, name)
		kit.Must(0, os.WriteFile(path, b, 0o600))
		return wire.NewFile{Path: path}
	}
	says := func(files ...wire.NewFile) (string, []string) {
		kit.Must(s.C.Tell(bg, id, wire.NewMessage{Text: "look", Files: files}))
		for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
			if now := kit.Must(s.C.Session(bg, id)); now.Status != wire.Running || time.Now().After(end) {
				if now.Status != wire.Idle || now.Error != "" {
					say(false, "pdfs", "it ended as %s: %s", now.Status, now.Error)
				}
				break
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.last, p.got
	}
	data := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

	first := kit.PDF(1, 2, 3000)
	_, got := says(put("first.pdf", first))
	say(len(got) == 1 && got[0] == data(first), "pdfs", "one arrives as it was")
	kit.Must(0, os.Remove(filepath.Join(home, "first.pdf")))
	time.Sleep(time.Second) // Claude Code writes its copy a moment later
	s.End(syscall.SIGKILL)
	s.Start()
	_, got = says()
	say(len(got) == 1 && got[0] == data(first), "pdfs", "after a kill and without its file too")

	good, most := true, 0
	last := ""
	for n := range 5 {
		b := kit.PDF(uint64(10+n), 1, 5_000_000)
		last, got = says(put(fmt.Sprintf("large %d.pdf", n), b))
		size := 0
		for _, g := range got {
			size += len(g)
		}
		most = max(most, size)
		good = good && len(got) > 0 && got[len(got)-1] == data(b) && !strings.Contains(last, "media removed")
	}
	say(good, "pdfs", "of 25 MB the newest is always there and Claude Code drops nothing: at most %.1f MB as text", float64(most)/1e6)
	say(strings.Contains(last, "It has left the conversation") && strings.Contains(last, filepath.Join(home, "large 0.pdf")), "pdfs", "of one that left the model has the path")

	// Claude Code sees by itself that Anthropic calls one broken, and could take out another one. With other words it only fails.
	for _, word := range []string{"BAD", "ODD"} {
		instead := fmt.Sprintf(`the PDF \"%s.pdf\" is not here, because the service did not take it with this model`, word)
		n := len(got)
		last, got = says(put(word+".pdf", append([]byte("%PDF-1.4 "+word), kit.PDF(30, 1, 100)...)))
		say(len(got) == n && strings.Contains(last, instead), "pdfs", "%s: a refused one leaves, %d others stay, and the conversation goes on", word, n)
		last, got = says()
		say(len(got) == n && strings.Contains(last, instead), "pdfs", "%s: also in the next turn", word)
	}
}
