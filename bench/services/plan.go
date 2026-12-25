package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/wire"
)

const plan = "chatgpt" // the service with a sign-in in place of a key

var person = Person{Name: "ada", Lasts: 3600}

// visit does what the browser does on the page, and gives the answer for Swarm.
func (w *world) visit() string {
	in := Must(w.C.SignIn(bg, plan, 45678))
	h := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res := Must(h.Get(in.Link))
	res.Body.Close()
	path, ok := strings.CutPrefix(res.Header.Get("Location"), "http://127.0.0.1:45678")
	if !ok || !strings.HasPrefix(res.Header.Get("Location"), in.Back) {
		Wrong("the sign-in ended with %d and did not lead back", res.StatusCode)
	}
	return path
}

// signIn is a whole one, as that person.
func (w *world) signIn(p Person) (wire.Provider, error) {
	w.at.Account.Be(p)
	return w.C.SignedIn(bg, plan, w.visit())
}

// signins is what a person does with a ChatGPT plan, and how it can end.
func signins() {
	fmt.Println("plan: sign in, renew, not allowed, used up, sign out")
	w := begin(false)
	defer w.end()
	look := func(when string, ready, connected bool, problem string) wire.Provider {
		p := Must(w.C.Providers(bg))[plan]
		if p.Ready != ready || p.Connected != connected || p.Connect != wire.Page || !strings.Contains(p.Problem, problem) || ready != (p.Fix == nil) || ready != (p.Use != nil && p.Use.Text != "" && p.Use.Link != "") || connected != (p.Account != "") {
			Wrong("%s: ready %v, connected %v as %q, %q, fix %+v", when, p.Ready, p.Connected, p.Account, p.Problem, p.Fix)
		}
		return p
	}
	start := func(t Turn) string {
		s := Must(w.C.Create(bg, wire.NewSession{Title: "plan", Model: plan + "/" + services[plan]}))
		Must(w.C.Send(bg, s.ID, "", Plan(t)))
		return s.ID
	}
	ends := func(when string, t Turn, status, why string) wire.Session {
		s, _ := w.ended(start(t))
		how := string(s.Status)
		if s.Rests > 0 {
			how = "rests"
			Must(w.C.Stop(bg, s.ID))
		}
		if how != status || !strings.Contains(s.Error, why) {
			Wrong("%s: an agent ended as %s with %q", when, how, s.Error)
		}
		return s
	}
	good := Turn{Text: "Good."}
	last := func() url.Values { a := w.at.Account.Saw().Asked; return a[len(a)-1] }
	no := func(what string, err error, why string) {
		if err == nil || !strings.Contains(err.Error(), why) {
			Wrong("%s: %v", what, err)
		}
	}

	look("before", false, false, "not signed in")
	_, err := w.signIn(Person{Name: "ada", Declines: true})
	no("a sign-in that was declined", err, "did not allow")
	look("after a no", false, false, "not signed in")

	// Signed in does not mean that the plan may be used.
	if _, err := w.signIn(Person{Name: "ada", Lasts: 3600, NoPlan: true}); err != nil {
		Wrong("a sign-in without the plan: %v", err)
	}
	if p := look("without the plan", false, true, "may not use"); p.Fix == nil || p.Fix.Do != wire.Page {
		Wrong("nothing to allow it with: %+v", p.Fix)
	}
	ends("without the plan", good, "failed", "may not use")
	if _, err := w.signIn(person); err != nil {
		Wrong("a sign-in: %v", err)
	}
	if q := last(); q.Get("client_id") != w.at.Account.Saw().Clients[0] || q.Get("prompt") != "consent" || q.Get("login_hint") != "ada@example.com" {
		Wrong("the second sign-in did not ask again for the same client: %v", q)
	}
	p := look("signed in", true, true, "")
	var models []string
	for _, m := range p.Models {
		models = append(models, strings.TrimPrefix(m.ID, plan+"/"))
	}
	if !slices.Equal(models, PlanModels[:3]) {
		Wrong("the models are %v", models)
	}
	for _, name := range []string{plan, plan + "-account", plan + "-host"} {
		if f := Must(os.Stat(filepath.Join(w.Dir, "keys", name))); f.Mode().Perm() != 0o600 {
			Wrong("others can read %s", name)
		}
	}

	// Answers that are not good change nothing.
	answer := w.visit()
	_, err = w.C.SignedIn(bg, plan, strings.Replace(answer, "state=", "state=x", 1))
	no("a wrong state", err, "no answer to the last")
	if _, err = w.C.SignedIn(bg, plan, answer); err != nil {
		Wrong("the right answer after a wrong one: %v", err)
	}
	_, err = w.C.SignedIn(bg, plan, answer)
	no("an answer for the second time", err, "no answer to the last")
	_, err = w.signIn(Person{Name: "ada", Lasts: 3600, Forged: true})
	no("a forged identity", err, "who signed in")
	if last().Get("prompt") != "" {
		Wrong("a usual sign-in asks for everything again")
	}
	look("after bad answers", true, true, "")
	ends("after bad answers", good, "idle", "")

	// Tokens that run out are renewed, also by many agents at once and after a restart.
	Must(w.signIn(Person{Name: "ada", Lasts: 2}))
	before := w.at.Account.Saw().Renewed
	Each(6, func(int) { ends("while tokens run out", good, "idle", "") })
	w.at.Account.Be(person)
	time.Sleep(2 * time.Second)
	w.End(syscall.SIGKILL)
	w.Start()
	ends("after a restart", good, "idle", "")
	if n := w.at.Account.Saw().Renewed; n == before {
		Wrong("no token was renewed")
	}
	before = w.at.Account.Saw().Renewed
	w.at.Account.Forget(false)
	Each(6, func(int) { ends("with a token that is refused", good, "idle", "") })
	if n := w.at.Account.Saw().Renewed - before; n != 1 {
		Wrong("many agents renewed one token %d times", n)
	}
	Must(w.signIn(Person{Name: "ada", Lasts: 60, Down: false}))
	w.at.Account.Be(Person{Name: "ada", Down: true})
	ends("while nothing can be renewed", good, "idle", "") // the old one is still good

	Must(w.signIn(person))
	ends("a used-up plan", Turn{Fault: Limit}, "rests", "settings/usage")
	ends("a plan that is used up in an answer", Turn{Text: "A whole sentence.", Fault: LateLimit}, "rests", "settings/usage")
	look("with a used-up plan", true, true, "")
	ends("an account that is not eligible", Turn{Fault: Unpaid}, "failed", "does not allow")
	if p := look("an account that is not eligible", false, true, "does not allow"); p.Fix == nil || p.Fix.Do != "" || p.Fix.Link == "" {
		Wrong("signing in again does not help here: %+v", p.Fix)
	}

	// The person disconnects Swarm in ChatGPT, and signs in again.
	w.at.Account.Forget(true)
	ends("disconnected", good, "failed", "has ended")
	look("disconnected", false, false, "not signed in")
	Must(w.signIn(person))
	look("signed in again", true, true, "")
	if n := len(w.at.Account.Saw().Clients); n != 1 {
		Wrong("one account has %d clients", n)
	}
	thought := start(Turn{Think: Think(0), Text: "Good."})
	w.ended(thought)
	_, err = w.signIn(Person{Name: "bob", Lasts: 3600})
	no("another account", err, "another ChatGPT account")
	if p := look("after another account", true, true, ""); p.Account != "ada@example.com" {
		Wrong("the account changed to %q", p.Account)
	}
	if p, err := w.signIn(Person{Name: "bob", Lasts: 3600}); err != nil || p.Account != "bob@example.com" || len(w.at.Account.Saw().Clients) != 2 {
		Wrong("changing the account: %q, %v", p.Account, err)
	}
	Must(w.C.Send(bg, thought, "", Plan(good))) // the thinking of the account before cannot be read now
	if s, m := w.ended(thought); s.Status != wire.Idle || m.Text != "Good." {
		Wrong("a conversation from the account before ended as %s with %q", s.Status, s.Error)
	}

	gone := func(name string) bool {
		_, err := os.Stat(filepath.Join(w.Dir, "keys", name))
		return errors.Is(err, os.ErrNotExist)
	}
	if _, err := w.C.SignOut(bg, plan); err != nil || w.at.Account.Saw().Revoked != 1 || !gone(plan) || gone(plan+"-account") {
		Wrong("signing out: %v", err)
	}
	look("signed out", false, false, "not signed in")
	Must(w.signIn(Person{Name: "bob", Lasts: 3600}))
	w.at.Account.Be(Person{Down: true})
	_, err = w.C.SignOut(bg, plan)
	no("signing out while ChatGPT is down", err, "did not confirm")
	if look("signed out alone", false, false, ""); !gone(plan) {
		Wrong("the tokens are still there")
	}
	if saw := w.at.Account.Saw(); len(saw.Clients) != 2 || len(saw.Hosts) != 1 {
		Wrong("this computer had %d IDs, and two accounts %d clients", len(saw.Hosts), len(saw.Clients))
	}
	if _, err := w.C.SignOut(bg, plan); err != nil || !gone(plan+"-account") || gone(plan+"-host") {
		Wrong("forgetting the account: %v", err)
	}
}
