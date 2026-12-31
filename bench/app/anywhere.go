package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

// other opens a window of another program, which has the keyboard then. i3 puts it on the workspace that is in sight.
func (p *person) other() net.Conn {
	c, screen, err := connect(p.screen)
	need(0, err)
	order := binary.LittleEndian
	id := screen[24:28]
	ask := []byte{1, 0, 10, 0} // CreateWindow, 10 words long
	ask = append(ask, id...)
	ask = append(ask, screen[:4]...)
	for _, n := range []uint16{0, 0, 300, 200, 0, 1} { // its place, its size, no border, with input and output
		ask = order.AppendUint16(ask, n)
	}
	ask = order.AppendUint32(ask, 0)             // looks as the screen does
	ask = order.AppendUint32(ask, 1<<1|1<<11)    // it says its color and what it wants to hear
	ask = order.AppendUint32(ask, 0x406080)      //
	ask = order.AppendUint32(ask, 1)             // keys that are pressed
	ask = append(append(ask, 8, 0, 2, 0), id...) // MapWindow
	need(c.Write(ask))
	p.until("the other window did not get the keyboard", func() bool {
		out, err := p.command("xdotool", "getactivewindow").Output()
		return err == nil && strings.TrimSpace(string(out)) == fmt.Sprint(order.Uint32(id))
	})
	return c
}

// typed counts the keys that were pressed in the other window, without Ctrl, Shift, Alt and the locks: every window gets those.
func typed(c net.Conn) (n int) {
	c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	for b := make([]byte, 32); ; {
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		if b[0]&127 == 2 && !slices.Contains([]byte{37, 50, 64, 66, 77}, b[1]) {
			n++
		}
	}
}

func (p *person) i3(command string) {
	if out, err := p.command("i3-msg", "-s", p.path("i3.sock"), command).CombinedOutput(); err != nil {
		fail("i3-msg %s: %v %s", command, err, out)
	}
}

// inFront says whether the app has the keyboard and is where the person looks.
func (p *person) inFront() bool {
	out, err := p.command("xdotool", "getactivewindow", "getwindowpid").Output()
	return err == nil && strings.TrimSpace(string(out)) == fmt.Sprint(p.app.Process.Pid)
}

// woken is how often the thread that waits for the key had something to do.
func (p *person) woken() string {
	all, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/comm", p.app.Process.Pid))
	for _, f := range all {
		if b, _ := os.ReadFile(f); strings.TrimSpace(string(b)) == "hotkey" {
			for l := range strings.SplitSeq(string(need(os.ReadFile(filepath.Join(filepath.Dir(f), "status")))), "\n") {
				if n, ok := strings.CutPrefix(l, "voluntary_ctxt_switches:"); ok {
					return strings.TrimSpace(n)
				}
			}
		}
	}
	return ""
}

// fromAnywhere presses the key while another program has the keyboard, and writes: that has to arrive at the companion.
// Nobody hears or speaks here, so there is no voice mode.
func (p *person) fromAnywhere() {
	const usual = "ctrl+alt+space"
	var hear, speak wire.VoiceSetting
	p.setting(wire.Hear, &hear)
	p.setting(wire.Speak, &speak)
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice}) // it has no key
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice})
	time.Sleep(time.Second) // the app hears of the voices with the settings
	p.set("orchestrator", plays("Yes."))
	p.key("Escape")
	p.say("What does the key open?")
	chat := need(p.C.Companion(bg)).Session
	away := func() {}
	presses := 0
	press := func(what string, away func()) {
		p.opensNewest() // that thread, and not the companion
		c := p.other()
		defer c.Close()
		away()
		p.until("the app is still in front "+what, func() bool { return !p.inFront() })
		start := time.Now()
		p.key(usual)
		presses += 2
		p.until("the key did not bring the window to the front "+what, p.inFront)
		Number("the key "+what+", ms", float64(time.Since(start).Milliseconds()), 0)
		p.until("the window is not in sight "+what, func() bool { return p.look().ink(left) > least(left) })
		old := len(p.messages(chat.ID, "user"))
		p.write("from " + what)
		p.key("Return")
		p.until("what was written after the key did not arrive at the companion "+what, func() bool {
			got := p.messages(chat.ID, "user")
			return len(got) == old+1 && strings.EqualFold(got[old], "from "+what) && need(p.C.Status(bg)).Running == 0
		})
		if n := typed(c); n > 0 {
			fail("%d keys went to the other window %s", n, what)
		}
	}
	press("beside another window", away)
	press("on another workspace", func() { p.i3("workspace 2") })
	p.i3("move container to workspace 1, workspace 1")
	press("hidden", func() { p.i3(`[class="^swarm$"] move scratchpad`) })
	p.i3(`[class="^swarm$"] move position 0 0`)
	p.key("Caps_Lock")
	press("with Caps Lock", away)
	p.key("Num_Lock")
	press("with both locks", away)
	p.key("Caps_Lock")
	press("with Num Lock", away)
	p.key("Num_Lock")

	was := p.woken()
	time.Sleep(time.Second)
	if now := p.woken(); was == "" || now != was {
		fail("the thread that waits for the key woke up although nobody pressed it: %q and %q", was, now)
	}

	// Held down it repeats itself, and that is no second press.
	c := p.other()
	said := func() string {
		all := strings.Split(p.log("app.log"), "\n")
		return strings.Join(slices.DeleteFunc(all, func(l string) bool { return !strings.HasPrefix(l, "key ") })[presses:], ", ")
	}
	p.xdo("keydown", "ctrl", "keydown", "alt", "keydown", "space")
	time.Sleep(1200 * time.Millisecond)
	if got := said(); got != "key Down" {
		fail("the key is held down, and the app heard %q", got)
	}
	p.xdo("keyup", "space", "keyup", "alt", "keyup", "ctrl")
	p.until("the app did not hear that the key was let go", func() bool { return said() == "key Down, key Up" })
	if n := typed(c); n > 0 || !p.inFront() {
		fail("after the key was held down the app is not in front, or %d keys went to the other window", n)
	}
	c.Close()

	// i3 is another program that has the key when the app starts.
	conf := need(os.ReadFile(p.path("i3")))
	need(0, os.WriteFile(p.path("i3"), append(conf[:len(conf):len(conf)], "bindsym Ctrl+Mod1+space nop\n"...), 0o600))
	p.closes()
	p.i3("reload")
	p.open()
	p.drawn()
	p.until("the app is not in front after its start", p.inFront)
	p.still()
	p.until("the app goes on trying to get the key", func() bool {
		was := p.woken()
		time.Sleep(3500 * time.Millisecond) // longer than it waits between two tries
		return was != "" && p.woken() == was
	})
	c = p.other()
	p.key(usual)
	if typed(c); p.inFront() {
		fail("another program has the key, and the app came to the front")
	}
	need(0, os.WriteFile(p.path("i3"), conf, 0o600))
	p.i3("reload")
	c.Close() // who comes back to the app has it tried again
	p.until("the app is not in front again", p.inFront)
	press("after another program gave it back", away)
	p.still()
	p.set(wire.Hear, hear)
	p.set(wire.Speak, speak)
}
