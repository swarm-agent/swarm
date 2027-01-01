package main

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	. "swarm/bench/kit"
)

// What Swarm counts, see README.md: that somebody got through the first start of a release. A server on this computer stands in for
// the site. The real address counts real people, so every Swarm here is built with that of the stand-in, and what goes to any
// other computer over https ends at the stand-in too.

// The line above the button of the page Safety, and the switch in it.
var (
	countLine = image.Rect(0, height-125, width, height-62)
	countMe   = image.Rect(888, height-98, 922, height-76)
)

// counter is the stand-in, with what came to it.
type counter struct {
	mu     sync.Mutex
	came   []string
	answer func(http.ResponseWriter, *http.Request)
	server *httptest.Server
	silent chan struct{} // closed when the one that never answers may end
}

// once is all that may come, with every header.
const once = `POST /api/onboarded, body "", headers [Connection: close Content-Length: 0 User-Agent: Swarm]`

func newCounter() *counter {
	c := &counter{silent: make(chan struct{})}
	c.server = httptest.NewServer(c)
	return c
}

func (c *counter) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	switch {
	case q.Method == http.MethodConnect && !strings.Contains(q.Host, "swarmagent"):
		http.Error(w, "nothing leaves this computer", http.StatusBadGateway)
		return
	case strings.HasPrefix(q.URL.Path, "/releases/"):
		http.NotFound(w, q)
		return
	}
	body, _ := io.ReadAll(q.Body)
	var heads []string
	for k, v := range q.Header {
		heads = append(heads, k+": "+strings.Join(v, ","))
	}
	slices.Sort(heads)
	c.mu.Lock()
	c.came = append(c.came, fmt.Sprintf("%s %s, body %q, headers %v", q.Method, q.URL.RequestURI(), body, heads))
	answer := c.answer
	c.mu.Unlock()
	answer(w, q)
}

func (c *counter) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.came)
}

func says(code int) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// builds makes a Swarm that counts at the stand-in: a release, or without a version one that somebody built.
func (c *counter) builds(dir, version string) string {
	to := filepath.Join(dir, "counts-"+version)
	flags := "-ldflags=-X swarm/internal/dev.release=" + version + " -X swarm/internal/dev.onboarded=" + c.server.URL + "/api/onboarded"
	if out, err := exec.Command("go", "build", "-trimpath", flags, "-o", to, "./cmd/swarm").CombinedOutput(); err != nil {
		Must(0, fmt.Errorf("build of a Swarm that counts here: %s", out))
	}
	// The linker says nothing if there is no such variable any more, and then leaves the address out.
	if !bytes.Contains(Must(os.ReadFile(to)), []byte(c.server.URL+"/api/onboarded")) {
		Must(0, fmt.Errorf("the Swarm that was built would count at the real address, so it is not started"))
	}
	return to
}

// counts goes through the first start once for each case, one after the other.
func (r *run) counts(pictures string) {
	defer r.end()
	c := newCounter()
	release, own := c.builds(r.dir, "0.2.0"), c.builds(r.dir, "")

	goes := func(name, bin string, script, off bool, answer func(http.ResponseWriter, *http.Request), steps ...doing) {
		c.mu.Lock()
		c.came, c.answer = nil, answer
		c.mu.Unlock()
		Bin = bin
		x := newRun(r.tmp)
		defer x.end()
		x.goesWith(name+": ", append(steps, doing{"close the window", (*person).shuts}), pictures, func(p *person) {
			if !off {
				p.env = slices.DeleteFunc(p.env, func(kv string) bool { return strings.HasPrefix(kv, "SWARM_NOT_COUNTED=") })
			}
			p.env = append(p.env, "HTTPS_PROXY="+c.server.URL, "https_proxy="+c.server.URL, "NO_PROXY=", "no_proxy=")
			p.runsAs(bin, script, c)
		})
	}
	begin := doing{"first start", (*person).firstStart}
	safety := doing{"to the last page", (*person).toSafety}
	offered := doing{"it is said, with a switch that is on", func(p *person) { p.switchIs(true) }}
	finish := doing{"finish", (*person).endsFirst}
	again := doing{"open it again", (*person).nextDay}
	one := doing{"one empty request", func(p *person) { p.counted(c, once) }}
	stillOne := doing{"still one", one.do}
	none := doing{"nothing is sent", func(p *person) { p.counted(c) }}
	stillNone := doing{"still nothing", none.do}

	goes("on", release, true, false, says(http.StatusNoContent), begin, safety, offered, finish, one, again, stillOne)
	goes("off", release, true, false, says(http.StatusNoContent), begin, safety, offered,
		doing{"turn it off", (*person).turnsOff}, doing{"close in the middle", (*person).comesBackToSafety},
		doing{"a narrow window", (*person).narrowly}, finish, none, again, stillNone)
	goes("skipped", release, false, false, says(http.StatusNoContent), doing{"skip without an AI", (*person).skips}, none, again, stillNone)
	goes("update", own, true, false, says(http.StatusNoContent), begin, safety, doing{"nothing is said", (*person).saysNothing}, finish,
		doing{"a release in its place", func(p *person) {
			p.ends()
			Bin = release
			p.runsAs(release, true, c)
			p.opensAgain()
			if need(p.C.Status(bg)).Release == nil {
				fail("the Swarm that runs now is no release")
			}
		}}, none, again, stillNone)
	goes("not counted", release, true, true, says(http.StatusNoContent), begin, safety, doing{"nothing is said", (*person).saysNothing}, finish, none, again, stillNone)
	goes("429", release, true, false, says(http.StatusTooManyRequests), begin, safety, finish, one, again, stillOne)
	goes("no answer", release, true, false, func(http.ResponseWriter, *http.Request) { <-c.silent }, begin, safety, finish, one, again, stillOne)
	close(c.silent)
	c.server.Close()
	tried := doing{"it was tried", func(p *person) {
		p.until("Swarm did not try", p.noted)
		p.counted(c)
	}}
	goes("dead address", release, true, false, says(http.StatusNoContent), begin, safety, finish, tried, again, doing{"nothing came", tried.do})
}

// runsAs has the app start this Swarm, which looks for releases at the stand-in.
func (p *person) runsAs(bin string, script bool, c *counter) {
	with := ` --stand-in "` + p.shop.URL + `" --releases "` + c.server.URL + `/releases"`
	if script {
		with += " --script-model"
	}
	program(p.path("bin", "swarm"), `[ "$1" = daemon ] && exec "`+bin+`" "$@"`+with+`
exec "`+bin+`" "$@"`)
}

// toSafety goes on with what is chosen on each page, up to the last one.
func (p *person) toSafety() {
	for _, page := range []string{"Companion", "Projects", "Safety"} {
		p.press("to go on", foot)
		p.until("the page "+page+" does not come", func() bool { return p.asksAbout() == page })
	}
	p.lastPage()
}

// lastPage waits until the last page is drawn, with all above its button.
func (p *person) lastPage() {
	p.until("the last page has no button", func() bool { _, there := p.look().button(foot); return there })
	time.Sleep(time.Second) // the companion on it moves, so the window never rests
}

func (p *person) switchIs(on bool) {
	p.until("what is counted is not said", func() bool { return p.look().ink(countLine) > least(countLine) })
	p.until(fmt.Sprint("the switch does not show that it is on: ", on), func() bool {
		s := p.look()
		return s.ink(countMe) > 40 && s.accents(countMe) > 150 == on
	})
}

func (p *person) saysNothing() {
	if n := p.look().ink(countLine); n > 0 {
		fail("something is said above the button, though nothing is counted: %d dots", n)
	}
}

func (p *person) turnsOff() {
	p.click(center(countMe))
	p.switchIs(false)
	p.click(center(countMe))
	p.switchIs(true)
	p.click(center(countMe))
	p.switchIs(false)
}

func (p *person) comesBackToSafety() {
	p.ends()
	p.open()
	p.drawn()
	p.until("the last page is not there again", func() bool { return p.asksAbout() == "Safety" })
	p.lastPage()
	p.switchIs(false)
}

// narrowly is for the pictures: the switch stands below the words there.
func (p *person) narrowly() {
	was := p.view
	sized := func(command string, view image.Rectangle) {
		if out, err := p.command("i3-msg", "-s", p.path("i3.sock"), command).CombinedOutput(); err != nil {
			fail("resize: %v %s", err, out)
		}
		p.view = view
		time.Sleep(2 * time.Second)
	}
	const narrow = 560
	sized(fmt.Sprintf("gaps right current set %d, floating disable", screenWidth-narrow), image.Rect(0, 0, narrow, screenHeight))
	at := p.look()
	if p.all != "" {
		p.keep(p.all, "narrow, off")
	}
	below, there := at.button(image.Rect(0, screenHeight-80, narrow, screenHeight))
	if !there {
		fail("a narrow window does not have the button")
	}
	knob := image.Pt(below.X+92, below.Y-45)
	p.click(knob)
	time.Sleep(time.Second)
	if p.all != "" {
		p.keep(p.all, "narrow, on")
	}
	if n := p.look().accents(image.Rect(0, knob.Y-10, narrow, knob.Y+10)); n < 150 {
		fail("a click in a narrow window did not turn it on: %d dots", n)
	}
	p.click(knob)
	sized(fmt.Sprintf("floating enable, resize set %d %d, move position 0 0", width, height), was)
	p.switchIs(false)
}

// endsFirst has a limit of its own: nobody waits for the address, which Swarm gives 10 seconds.
func (p *person) endsFirst() {
	p.press("to finish", foot)
	p.untilFor(5*time.Second, "the first start does not end at the companion", p.companionOpen)
	p.noError()
}

// skips has no AI at all, and leaves at the upper right.
func (p *person) skips() {
	p.open()
	p.until("the app started no Swarm", func() bool { _, err := p.C.Status(bg); return err == nil })
	for name, is := range need(p.C.Providers(bg)) {
		if is.Ready {
			fail("%s is ready, and nobody should be", name)
		}
	}
	p.drawn()
	p.until("the first page does not come", func() bool { return p.asksAbout() == "Start" })
	time.Sleep(time.Second)
	p.click(image.Pt(width-52, 26))
	p.until("Skip for now does not lead to the companion", p.companionOpen)
}

func (p *person) noError() {
	time.Sleep(time.Second)
	if n := p.look().reds(window); n > 0 {
		fail("the window shows an error: %d dots", n)
	}
}

// shuts closes the window, and Swarm goes on.
func (p *person) shuts() {
	p.key("alt+F4")
	select {
	case <-p.ended:
		p.ended = nil
	case <-time.After(patience):
		fail("the app did not end")
	}
	p.until("the window is still on the screen", func() bool { return p.look().ink(window) == 0 })
}

// ends is the computer that is turned off: neither the app nor Swarm runs.
func (p *person) ends() {
	p.shuts()
	need(0, syscall.Kill(p.daemon(), syscall.SIGTERM))
	p.until("Swarm did not end", func() bool { return p.daemon() == 0 })
}

func (p *person) opensAgain() {
	p.open()
	p.drawn()
	p.until("Swarm is not there again", func() bool { _, err := p.C.Status(bg); return err == nil })
	p.until("the app does not open on the companion", p.companionOpen)
	p.noError()
}

func (p *person) nextDay() {
	p.ends()
	p.opensAgain()
}

// noted says whether Swarm tried to count: it notes that before.
func (p *person) noted() bool {
	_, err := os.Stat(filepath.Join(p.swarm, "onboarded"))
	return err == nil
}

// counted sees that just this came to the stand-in, and gives more of it the time to come.
func (p *person) counted(c *counter, want ...string) {
	p.until("nothing came", func() bool { return len(c.seen()) >= len(want) })
	time.Sleep(2 * time.Second)
	if got := c.seen(); !slices.Equal(got, want) {
		fail("this came: %q, and not %q", got, want)
	}
}
