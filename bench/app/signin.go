package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
)

// Somebody new who signs in, with ChatGPT or with Claude Code. No key can stand for a person, so both services are played on this
// computer, and nothing here says anything about the real ones. Only realClaude is about the real Claude Code, once a person has signed in.

// playsClaude is the word with which this program plays Claude Code: see standin.Claude.
const playsClaude = "plays-claude"

// onlyOwnClaude takes every Claude Code of this computer out of reach, not only out of the first place. The home folder is a
// new one anyway, so there is no login in it either. Only the test that is about the real one gets it: see realClaude.
func (p *person) onlyOwnClaude() {
	if p.seller.program != "" {
		p.realClaude()
	} else if p.seller.id == "claude" {
		program(p.path("bin", "claude"), `exec "`+Must(os.Executable())+`" `+playsClaude+` "$@"`)
	}
	at, dirs := 0, []string{p.path("bin")}
	for i, kv := range p.env {
		if strings.HasPrefix(kv, "PATH=") {
			at = i
		}
	}
	for i, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Lstat(filepath.Join(dir, "claude")); err == nil { // all else that is there stays
			from := Must(filepath.Abs(dir))
			dir = p.path(fmt.Sprint("path", i))
			Must(0, os.Mkdir(dir, 0o700))
			for _, f := range Must(os.ReadDir(from)) {
				if f.Name() != "claude" {
					Must(0, os.Symlink(filepath.Join(from, f.Name()), filepath.Join(dir, f.Name())))
				}
			}
		}
		dirs = append(dirs, dir)
	}
	p.env[at] = "PATH=" + strings.Join(dirs, string(filepath.ListSeparator))
}

// opened waits for the page with this number in the browser. It has to be one that this computer plays.
func (p *person) opened(n int) (page *url.URL) {
	p.until("no page was opened in the browser", func() bool {
		all := strings.Fields(p.log("opened"))
		if len(all) == n {
			page = need(url.Parse(all[n-1]))
		}
		return page != nil
	})
	if page.Hostname() != "127.0.0.1" {
		fail("the sign-in opens a page that is not of the stand-in: %s", page.Host)
	}
	return
}

func visit(page string) int {
	r := need(http.Get(page))
	r.Body.Close()
	return r.StatusCode
}

// visits signs in with ChatGPT on the page with this number, and goes back to the app.
func (p *person) visits(n int) {
	page := p.opened(n)
	back := need(url.Parse(page.Query().Get("redirect_uri")))
	if back.Hostname() != "127.0.0.1" {
		fail("the page does not lead back to this computer: %s", back.Host)
	}
	door := "http://" + back.Host
	if code := visit(door + "/favicon.ico"); code != http.StatusNotFound {
		fail("another path than that of the answer gave %d", code)
	}
	if code := visit(page.String()); code != http.StatusOK { // it leads back by itself
		fail("the browser came back and got %d", code)
	}
	p.until("the app still waits for the browser after it came back", func() bool {
		r, err := http.Get(door)
		if err == nil {
			r.Body.Close()
		}
		return err != nil
	})
}

// asksToSignIn clicks the button, and sees that nothing is connected before somebody was on the page.
func (p *person) asksToSignIn() {
	was := p.asksToConnect(p.seller.id)
	p.shows("that it waits for the browser", talk, was)
	p.opened(1)
	if now := need(p.C.Providers(bg))[p.seller.id]; now.Connected || now.Ready {
		fail("nobody has signed in yet, but it is %+v", now)
	}
	if p.all != "" {
		p.keep(p.all, "waits for the browser")
	}
}

func (p *person) signsInToChatGPT() {
	p.shop.Account.Be(standin.Person{Name: "ada", Lasts: 3600})
	p.asksToSignIn()
	p.visits(1)
	p.until("it does not say who is signed in", func() bool { return need(p.C.Providers(bg))["chatgpt"].Account == "ada@example.com" })
	p.press("after the first sign-in", image.Rect(width/2, 0, width, height-126)) // it says what the plan is used for
	p.isConnected(p.seller.id)
}

// realClaude has Swarm find the real Claude Code, with a sign-in that is there already. Its folder is named only to that program, so no
// agent and no command of the test hears of it. The program is not updated.
func (p *person) realClaude() {
	program(p.path("bin", "claude"), `CLAUDE_CONFIG_DIR="`+p.seller.folder+`" DISABLE_AUTOUPDATER=1 exec "`+p.seller.program+`" "$@"`)
	p.seller.asks = func() error {
		limit, stop := context.WithTimeout(bg, time.Minute)
		defer stop()
		c := exec.CommandContext(limit, p.path("bin", "claude"), "-p", "Say yes.", "--model="+p.seller.cheap, "--output-format=json", "--setting-sources=", "--tools=")
		c.Env, c.Dir = p.env, p.path("tmp")
		out, err := c.Output()
		var is struct {
			Error  *bool `json:"is_error"`
			Result string
		}
		if json.Unmarshal(out, &is) != nil || is.Error == nil {
			return fmt.Errorf("Claude Code gives no answer by itself either: %v", err)
		}
		if *is.Error {
			return fmt.Errorf("Claude Code gives no answer by itself either: %.300s", is.Result)
		}
		return nil
	}
}

// signsInToClaude has the app start "claude auth login", which waits for the browser by itself.
func (p *person) signsInToClaude() {
	if p.seller.program != "" { // a person did that before, and the first start goes on by itself
		p.isConnected(p.seller.id)
		return
	}
	p.asksToSignIn()
	if code := visit(p.opened(1).String()); code != http.StatusOK {
		fail("the page of the stand-in for Claude Code gave %d", code)
	}
	p.isConnected(p.seller.id)
}
