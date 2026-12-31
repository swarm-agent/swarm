package main

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
)

const width, height = 1180, 800 // the size that the app opens with
const screenWidth, screenHeight = 1440, 960

// person sits at a screen that nobody sees, with a home folder, a Swarm and an app of
// their own.
type person struct {
	*run
	C      *client.Client
	home   string
	swarm  string // the folder of Swarm
	env    []string
	screen string // the number of its X server
	app    *exec.Cmd
	words  chan int      // so many words the microphone hears next
	more   chan int      // and so many after a breath, if they are there before the words
	sounds chan []byte   // or this, as it is
	late   atomic.Int64  // how much later than the air the app has it
	off    atomic.Bool   // the microphone does not run: nothing of now comes out of it later
	noise  atomic.Int32  // how loud it is where the person is, besides what they say
	echo   atomic.Int32  // how much of the loudspeaker it hears too, in hundredths
	human  atomic.Bool   // the words sound like a voice, and not only like a tone
	spoke  atomic.Int64  // when the last word was over
	played *played       // what the loudspeaker said
	ended  chan struct{} // closed when the app has ended
	appEnd error
	alone  bool     // no other window is there
	step   string   // the one that goes on
	before *picture // the screen when the step began
	thread string   // the last one that was begun
	shop   *standin.Server
	good   string // the key that it takes
	all    string // a folder for pictures of every step, if they are wanted
	view   image.Rectangle
	paste  image.Point // where the settings had the button for the key of the service
}

func (p *person) path(name ...string) string {
	return filepath.Join(append([]string{p.dir}, name...)...)
}

// sit makes the home and the screen. Nothing of the person who runs this benchmark is in
// the environment: no login, no keys, no desktop.
func (r *run) sit() *person {
	p := &person{run: r, view: window, home: r.dir + "/home", swarm: r.dir + "/swarm"}
	p.C = client.New(p.swarm)
	for _, d := range []string{"home", "swarm", "bin", "tmp", "runtime"} {
		Must(0, os.Mkdir(p.path(d), 0o700))
	}
	// A copy, so an app that is built meanwhile neither changes this run nor is offered in it.
	Must(0, os.WriteFile(p.path("bin", "swarm-app"), Must(os.ReadFile(cmp.Or(os.Getenv(Window), "app/target/release/swarm-app"))), 0o700))
	// The app starts Swarm by itself, as always, but gets one that also has the script.
	// The services that take a key are played on this computer, so no real one is asked.
	p.good = "made-up-" + strings.ToLower(rand.Text())
	p.shop = standin.Start(map[string]string{service: p.good, voice: p.good})
	with := `--script-model --stand-in "` + p.shop.URL + `"`
	if r.seller != nil {
		with = r.seller.begins(p.shop)
	} else if r.eleven != nil {
		with = r.eleven.begins(p.shop)
	}
	program(p.path("bin", "swarm"), `[ "$1" = daemon ] && exec "`+Bin+`" "$@" `+with+`
exec "`+Bin+`" "$@"`)
	// Swarm finds this Claude Code before any other. It is signed out, and notes who asks. With a
	// list of models it is signed in, says that list, and notes what else it is asked.
	program(p.path("bin", "claude"), `if [ -f "`+p.path("claude-list")+`" ]; then
	[ "$*" = "auth status" ] && echo '{"loggedIn": true}' && exit
	read -r hello && cat "`+p.path("claude-list")+`" && exec cat >> "`+p.path("claude")+`"
fi
echo "$*" >> "`+p.path("claude")+`"
[ "$*" = "auth status" ] && echo '{"loggedIn": false}'
exit 1`)
	// The browser: it only notes which page it is to open.
	program(p.path("bin", "xdg-open"), `echo "$1" >> "`+p.path("opened")+`"`)

	for _, k := range []string{"USER", "LOGNAME", "LANG", "LC_ALL", "TZ"} {
		if v, ok := os.LookupEnv(k); ok {
			p.env = append(p.env, k+"="+v)
		}
	}
	p.env = append(p.env, fmt.Sprint("SWARM_APP_FORGOTTEN=", forgotten), "SWARM_APP_SAYS_KEY=1", mark+"="+p.dir, "PATH="+p.path("bin")+":"+os.Getenv("PATH"), "HOME="+p.home, "TMPDIR="+p.path("tmp"),
		"XDG_RUNTIME_DIR="+p.path("runtime"), "DBUS_SESSION_BUS_ADDRESS=disabled:", "SWARM_NOT_COUNTED=1", "SWARM_BIN="+p.path("bin", "swarm"), "VK_ICD_FILENAMES="+Must(vulkan()))

	// Xvfb says which number it found free, so many can run at once.
	from, to, err := os.Pipe()
	Must(0, err)
	screen := p.command("Xvfb", "-displayfd", "3", "-screen", "0", fmt.Sprintf("%dx%dx24", screenWidth, screenHeight), "-nolisten", "tcp", "-nocursor")
	screen.ExtraFiles = []*os.File{to}
	Must(0, p.start(screen, "screen.log"))
	to.Close()
	from.SetReadDeadline(time.Now().Add(30 * time.Second))
	number, err := bufio.NewReader(from).ReadString('\n')
	if from.Close(); err != nil {
		Must(0, fmt.Errorf("Xvfb did not start: %w\n%s", err, p.log("screen.log")))
	}
	p.screen = strings.TrimSpace(number)
	p.env = append(p.env, "DISPLAY=:"+p.screen)

	p.late.Store(int64(micLate))
	p.sound()

	Must(0, os.WriteFile(p.path("i3"), []byte(`# i3 config file (v4)
font pango:monospace 8
default_border none
default_floating_border none
focus_follows_mouse no
for_window [class="^swarm$"] floating enable, resize set 1180 800, move position 0 0
ipc-socket `+p.path("i3.sock")+`
bindsym Mod1+F4 kill
`), 0o600))
	windows := p.command("i3", "-c", p.path("i3"))
	Must(0, p.start(windows, "i3.log"))
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if p.command("i3-msg", "-s", p.path("i3.sock"), "-t", "get_version").Run() == nil { // it has begun to look after windows
			return p
		} else if time.Now().After(end) {
			Must(0, fmt.Errorf("i3 did not start: %s", p.log("i3.log")))
		}
	}
}

// vulkan is the file of Mesa's driver that draws without a graphics card.
func vulkan() (string, error) {
	if f := os.Getenv("VK_ICD_FILENAMES"); f != "" {
		return f, nil
	}
	list, _ := filepath.Glob("/usr/share/vulkan/icd.d/lvp_icd*.json")
	if len(list) == 0 {
		return "", errors.New("Mesa's software Vulkan driver is not here: no lvp_icd in /usr/share/vulkan/icd.d")
	}
	return list[0], nil
}

func program(file, text string) {
	Must(0, os.WriteFile(file, []byte("#!/bin/sh\n"+text+"\n"), 0o700))
}

func (p *person) command(name string, args ...string) *exec.Cmd {
	if name == "swarm-app" || name == "swarm" { // those built now, not what the computer has
		name = p.path("bin", name)
	}
	c := exec.CommandContext(bg, name, args...)
	c.Env, c.Dir = p.env, p.home
	return c
}

func (p *person) start(c *exec.Cmd, log string) error {
	f, err := os.Create(p.path(log))
	if err != nil {
		return err
	}
	defer f.Close()
	c.Stdout, c.Stderr = f, f
	return c.Start()
}

func (p *person) log(name string) string {
	b, _ := os.ReadFile(p.path(name))
	return strings.TrimSpace(string(b))
}

func (p *person) open() {
	p.app = p.command("swarm-app", "--dir", p.swarm, "--home", p.home)
	need(0, p.start(p.app, "app.log"))
	app, ended := p.app, make(chan struct{})
	p.ended = ended
	go func() { p.appEnd = app.Wait(); close(ended) }()
}

// xdo moves the mouse and presses keys, like hands do.
func (p *person) xdo(args ...string) {
	if out, err := p.command("xdotool", args...).CombinedOutput(); err != nil {
		fail("xdotool %s: %v %s", strings.Join(args, " "), err, out)
	}
}

func (p *person) key(k string) { p.xdo("key", k) }

// click leaves the mouse at the top, where nothing lights up under it.
func (p *person) click(at image.Point) {
	p.xdo("mousemove", fmt.Sprint(at.X), fmt.Sprint(at.Y), "sleep", "0.05", "click", "1", "sleep", "0.05", "mousemove", fmt.Sprint(min(width, p.view.Dx())/2), "2")
}

// pull holds the button down on the way, and then leaves the mouse at the top too.
func (p *person) pull(from, to image.Point) {
	half := from.Add(to).Div(2)
	p.xdo("mousemove", fmt.Sprint(from.X), fmt.Sprint(from.Y), "sleep", "0.05", "mousedown", "1", "sleep", "0.05",
		"mousemove", fmt.Sprint(half.X), fmt.Sprint(half.Y), "sleep", "0.05", "mousemove", fmt.Sprint(to.X), fmt.Sprint(to.Y), "sleep", "0.05",
		"mouseup", "1", "sleep", "0.05", "mousemove", fmt.Sprint(width/2), "2")
}

// resize pulls the window to a different size without moving the panels or their edges.
func (p *person) resize(w, h int) {
	p.arrange(fmt.Sprintf("floating enable, resize set %d %d, move position 0 0", w, h), w, h)
}

// tile makes the window as high as the screen and as wide as this. A window that floats is never
// less wide than the app asks for, but one in a tile can be.
func (p *person) tile(w int) {
	p.arrange(fmt.Sprintf("gaps right current set %d, floating disable", screenWidth-w), w, screenHeight)
}

func (p *person) arrange(command string, w, h int) {
	if out, err := p.command("i3-msg", "-s", p.path("i3.sock"), command).CombinedOutput(); err != nil {
		fail("resize: %v %s", err, out)
	}
	p.view = image.Rect(0, 0, w, h)
	p.until("the window was not resized", func() bool {
		out, err := p.command("xdotool", "getactivewindow", "getwindowgeometry", "--shell").Output()
		return err == nil && strings.Contains(string(out), fmt.Sprintf("WIDTH=%d\nHEIGHT=%d\n", w, h))
	})
	if theme := p.looks().Theme; theme != "" && theme != "graphite" { // the box has another color
		time.Sleep(time.Second)
		p.still()
		return
	}
	// The window has its new size before the app has drawn in it: then nothing moves, and all is old.
	p.until("the box to write in is not where it belongs in the new size", p.boxInSight)
	p.still()
}

// boxInSight says whether the box to write in is where it belongs, down to its lower edge, in the usual theme.
func (p *person) boxInSight() bool {
	s, bar := p.look(), p.composer()
	x, y := bar.Max.X-5, bar.Max.Y-4
	return s.at(x, y-46) == card && s.at(x+8, y-46) != card && s.at(bar.Min.X+4, y-46) == card && s.at(bar.Min.X-4, y-46) != card &&
		s.at(bar.Min.X+100, y) == card && s.at(bar.Min.X+100, y+8) != card
}

func (p *person) write(text string) { p.xdo("type", "--delay", "8", text) }

// writeSecret is write for what must be in no list of processes and in no error.
func (p *person) writeSecret(text string) {
	c := p.command("xdotool", "type", "--delay", "8", "--file", "-")
	c.Stdin = strings.NewReader(text)
	if err := c.Run(); err != nil {
		fail("xdotool could not type a secret: %v", err)
	}
}

// stopped ends a step that went wrong, and says why.
type stopped string

func fail(f string, a ...any) {
	if cut.Load() {
		select {} // the process is about to end
	}
	panic(stopped(fmt.Sprintf(f, a...)))
}

// need is Must for what the app or Swarm has to answer: the step fails, not the benchmark.
func need[T any](v T, err error) T {
	if err != nil {
		fail("%v", err)
	}
	return v
}

// patience is long, so that a busy computer is no fault. Nobody waits longer than it takes.
const patience = 20 * time.Second

// until waits for something to become true.
func (p *person) until(what string, is func() bool) { p.untilFor(patience, what, is) }

func (p *person) untilFor(most time.Duration, what string, is func() bool) {
	for end := time.Now().Add(most); !is(); time.Sleep(30 * time.Millisecond) {
		select {
		case <-p.ended:
			fail("the app ended by itself (%v): %s", p.appEnd, last(p.log("app.log")))
		default:
		}
		if time.Now().After(end) {
			fail("%s, not even after %v", what, most)
		}
	}
}

func last(log string) string {
	lines := strings.Split(log, "\n")
	return strings.Join(lines[max(0, len(lines)-3):], " | ")
}

func (p *person) look() *picture { return need(read(p.screen)) }

// daemon is the Swarm that the app started; 0 if there is none.
func (p *person) daemon() int {
	for _, x := range marked(p.dir) {
		if strings.HasPrefix(x.name, Bin+" daemon ") {
			return x.pid
		}
	}
	return 0
}
