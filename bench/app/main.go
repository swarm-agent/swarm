// Command app checks the whole app. It starts the real one, built from the code as it is, on
// a screen that nobody sees, with a Swarm, a home folder and a repository of its own, and
// does with mouse and keyboard what a person does:
//
//	go run ./bench/app [works|pictures|far|voice|over|first|itself|key|request|late|companion|chats|designs|asks|files|sounds|made|update|counted|newcomer|elevenlabs]
//
// Without a word it does all of that in eight windows at once, and ends after 5 minutes at the latest: see both.
// After each step it asks Swarm whether the right thing happened, and looks at the screen.
// With "pictures" it keeps one of every step, and says where. With "far" it only talks with a Swarm on another
// computer, with "voice" it does only voice mode, with pictures, and with "over" somebody talks
// over Swarm, which takes 12 minutes, with "first" only over the first answer, with "itself" Swarm hears its own voice, with "key" it only presses the key that works from any program, with "request" it only says requests to the companion from another program, with "late" only lets go of that key right after the last word while the microphone is late,
// with "companion" it does only what has to do with the companion, with pictures, with "chats" only that it stays one chat and chats that are long, with "asks" only that questions are asked aloud in voice mode, with "files" only the page with files, with pictures, with "sounds" only that sounds are heard in the conversation, also in voice mode, with pictures, with "made" only that the companion makes a new voice, which then speaks, also after a restart, with pictures: see made.go, with "update" only that a ready-built Swarm goes over to a newer release, and back from one that does not start, with pictures, with "counted" only what is sent at the end of the first start, to a stand-in, with pictures: see counted.go, with "newcomer" somebody new goes through the first start with each provider, or only with the one whose name comes behind it, gets a small change, and sends a picture and a PDF, with pictures: see newcomer.go, with "elevenlabs" ElevenLabs is connected, speaks, and hears what it spoke, with pictures: see elevenlabs.go, and with "designs" the person chooses what the companion looks like, and it gets bad designs. A script plays the model, and
// a Claude Code that is signed out stands before the real one, so no plan is used.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == keeps {
		keep(os.Args[2])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == playsClaude {
		standin.Claude(os.Args[2:], newcomersModel)
		return
	}
	pictures := len(os.Args) == 2 && os.Args[1] == "pictures"
	onlyFar := len(os.Args) == 2 && os.Args[1] == "far"
	onlyVoice := len(os.Args) == 2 && os.Args[1] == "voice"
	onlyOver := len(os.Args) == 2 && os.Args[1] == "over"
	onlyItself := len(os.Args) == 2 && os.Args[1] == "itself"
	onlyFirst := len(os.Args) == 2 && os.Args[1] == "first"
	onlyKey := len(os.Args) == 2 && os.Args[1] == "key"
	onlyRequest := len(os.Args) == 2 && os.Args[1] == "request"
	onlyLate := len(os.Args) == 2 && os.Args[1] == "late"
	onlyCompanion := len(os.Args) == 2 && os.Args[1] == "companion"
	onlyWorks := len(os.Args) == 2 && os.Args[1] == "works"
	onlyChats := len(os.Args) == 2 && os.Args[1] == "chats"
	onlyDesigns := len(os.Args) == 2 && os.Args[1] == "designs"
	onlyAsks := len(os.Args) == 2 && os.Args[1] == "asks"
	onlyUpdate := len(os.Args) == 2 && os.Args[1] == "update"
	onlyCounted := len(os.Args) == 2 && os.Args[1] == "counted"
	onlyFiles := len(os.Args) == 2 && os.Args[1] == "files"
	onlySounds := len(os.Args) == 2 && os.Args[1] == "sounds"
	onlyMade := len(os.Args) == 2 && os.Args[1] == "made"
	onlyNewcomer := len(os.Args) > 1 && os.Args[1] == "newcomer" && (len(os.Args) == 2 ||
		(len(os.Args) == 3 || len(os.Args) == 4 && os.Args[3] == "real") && slices.ContainsFunc(sellers, func(s seller) bool { return s.id == os.Args[2] && (s.signIn == nil || len(os.Args) == 3) }) ||
		len(os.Args) == 6 && os.Args[2] == "claude" && os.Args[3] == "real") // and then the program and the folder with the sign-in
	onlyEleven := len(os.Args) > 1 && os.Args[1] == voice && (len(os.Args) == 2 || len(os.Args) == 3 && os.Args[2] == "real")
	onlyPacked := len(os.Args) > 3 && os.Args[1] == "packed" // for bench/release: over|back|broken, and folders that release.sh made
	if len(os.Args) > 1 && !onlyPacked && !onlyNewcomer && !onlyEleven && !onlyWorks && !onlyUpdate && !onlyCounted && !onlyFiles && !onlySounds && !onlyMade && !onlyAsks && !onlyDesigns && !onlyChats && !onlyCompanion && !onlyFirst && !onlyKey && !onlyRequest && !onlyLate && !pictures && !onlyFar && !onlyVoice && !onlyOver && !onlyItself {
		fmt.Fprintln(os.Stderr, "usage: go run ./bench/app [works|pictures|far|voice|over|first|itself|key|request|late|companion|chats|designs|asks|files|sounds|made|update|counted|newcomer|elevenlabs]")
		os.Exit(2)
	}
	args := os.Args
	os.Args = os.Args[:1]
	r := begin()
	build := exec.Command("cargo", "build", "--release", "--quiet", "--bins")
	if !onlyWorks && !onlyCounted && !onlyNewcomer && !onlyEleven {
		build.Args = append(build.Args, "--example", "designs")
	}
	build.Dir = "app"
	if os.Getenv(Window) == "" { // else it is there already, as in a release
		if out, err := build.CombinedOutput(); err != nil {
			Must(0, fmt.Errorf("build of the app: %w\n%s", err, out))
		}
	}
	Main("app", Part{Name: "app", Run: func() {
		if onlyWorks {
			r.itWorks()
			return
		}
		if onlyNewcomer {
			switch len(args) {
			case 2:
				newcomersOf(r.tmp, "")
			case 3:
				newcomersOf(r.tmp, args[2])
			default: // with "real" behind the name, for bench/release
				newcomerFor(r.tmp, args[2], args[4:]...)
			}
			return
		}
		if onlyEleven {
			newRun(r.tmp).speaksAndHears(len(args) == 3)
			return
		}
		if onlyFar {
			newRun(r.tmp).distant("times", (*person).farTimes, true, "")
			newRun(r.tmp).distant("waits", (*person).farWaits, true, "")
			return
		}
		if onlyDesigns {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).all("character: ", withCharacter, all)
			newRun(r.tmp).designs("")
			return
		}
		if onlyChats {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).oneChat(all)
			return
		}
		if onlyUpdate {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).updates(all)
			return
		}
		if onlyCounted {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).counts(all)
			return
		}
		if onlyPacked {
			newRun(r.tmp).packed(args[2], args[3:])
			return
		}
		if onlyFiles {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).keepsFiles(all)
			return
		}
		if onlySounds {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).hearsFiles(all)
			return
		}
		if onlyMade {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).makesVoice(all)
			return
		}
		if onlyAsks {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).asksInVoice(all)
			return
		}
		if onlyItself {
			newRun(r.tmp).all("itself: ", echoes, "")
			return
		}
		if onlyFirst {
			newRun(r.tmp).all("over: ", over, "")
			return
		}
		if onlyKey {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).all("key: ", anywhere, all)
			return
		}
		if onlyRequest {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).all("request: ", requesting, all)
			return
		}
		if onlyLate {
			r.allLate()
			return
		}
		if onlyCompanion {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).all("companion: ", withCompanion, all)
			return
		}
		if onlyOver {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			alone = 5 * time.Minute
			newRun(r.tmp).all("over: ", over, all)
			return
		}
		if onlyVoice {
			all := Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
			fmt.Println("  pictures are in", all)
			newRun(r.tmp).all("words: ", looking, all)
			newRun(r.tmp).all("voice: ", talking, all)
			newRun(r.tmp).all("silence: ", forgets, all)
			newRun(r.tmp).all("over: ", over, all)
			newRun(r.tmp).all("itself: ", echoes, all)
			return
		}
		r.both(pictures)
	}})
	r.end()
}

// bg ends after far more time than a run takes, so that nothing waits for ever for a Swarm or a
// screen that hangs.
var bg = context.Background()

// both goes through the steps in many windows at the same time, each with a Swarm, a home and a screen of its own, so
// that the longest takes about 210 seconds: the app without voice mode and the companion, the companion, voice mode, what
// that looks like, somebody who talks over Swarm, Swarm that hears itself, chats that are long and stay one, and answers from far away that take long. Four
// short ones come where another one has ended.
// Most of them wait for somebody to speak for most of their time. A new step belongs where there is room: each window says how long it took.
func (r *run) both(pictures bool) {
	limit, cancel := context.WithTimeout(bg, 5*time.Minute)
	defer cancel()
	bg = limit
	all := ""
	if pictures {
		all = Must(os.MkdirTemp(r.tmp, "swarm-app-pictures"))
		fmt.Println("  pictures are in", all)
	}
	began := time.Now()
	var beside sync.WaitGroup
	beside.Go(func() {
		newRun(r.tmp).all("voice: ", talking, all)
		newRun(r.tmp).designs(all) // not sooner: compiling them takes much, and the voices are timed
	})
	beside.Go(func() { newRun(r.tmp).all("companion: ", accompanied, all) })
	beside.Go(func() {
		newRun(r.tmp).all("words: ", looking, all)
		newRun(r.tmp).all("character: ", withCharacter, all)
	})
	beside.Go(func() { newRun(r.tmp).all("over: ", over, all) })
	beside.Go(func() {
		newRun(r.tmp).all("itself: ", echoes, all)
		newRun(r.tmp).distant("times", (*person).farTimes, false, all)
	})
	beside.Go(func() { newRun(r.tmp).oneChat(all) })
	beside.Go(func() { newRun(r.tmp).distant("waits", (*person).farWaits, false, all) })
	r.goes("", steps, all) // its folder has the Swarm that the others use too, so it ends last
	newRun(r.tmp).all("silence: ", forgets, all)
	beside.Wait()
	Number("all windows, s", time.Since(began).Seconds(), 0)
}

// all goes through some steps in one window. name tells them from those of the other one.
func (r *run) all(name string, steps []doing, pictures string) {
	defer r.end()
	r.goes(name, steps, pictures)
}

func (r *run) goes(name string, steps []doing, pictures string) {
	r.goesWith(name, steps, pictures, func(*person) {})
}

// goesWith does something before the first step, such as starting another Swarm than the app would.
func (r *run) goesWith(name string, steps []doing, pictures string, first func(*person)) {
	p := r.sit()
	first(p)
	p.all = pictures
	good, began := true, time.Now()
	for i, s := range steps {
		start := time.Now()
		p.step = name + s.name
		good = p.try(func() { s.do(p) })
		if p.all != "" {
			p.keep(p.all, fmt.Sprintf("%s%d %s", name, i+1, s.name))
		}
		if !good {
			p.keepFailed()
			for _, s := range steps[i+1:] {
				fmt.Printf("  not tried: %s%s\n", name, s.name)
			}
			break
		}
		Number(fmt.Sprintf("%s%d %s, s", name, i+1, s.name), time.Since(start).Seconds(), 0)
	}
	Number(name+"all steps, s", time.Since(began).Seconds(), 0)
	p.step = name + "afterwards"
	p.models()
	if good && !p.try(p.leave) {
		p.keepFailed()
	}
}

// try does one step and says whether it went well.
func (p *person) try(do func()) (good bool) {
	defer func() {
		if e := recover(); e != nil {
			why, ok := e.(stopped)
			if !ok {
				panic(e)
			}
			Wrong("%s: %s", p.step, why)
			good = false
		}
	}()
	p.before = p.look()
	do()
	return true
}

func (p *person) keep(dir, name string) {
	if s, err := read(p.screen); err == nil {
		s.save(filepath.Join(dir, name+".png"), p.view)
	}
}

// keepFailed keeps what helps to see what went wrong.
func (p *person) keepFailed() {
	dir := Must(os.MkdirTemp(p.tmp, "swarm-app-failed"))
	if p.before != nil {
		p.before.save(filepath.Join(dir, "before.png"), window)
	}
	p.keep(dir, "failed")
	for from, to := range map[string]string{"app.log": "app.log", "swarm/app-start.log": "swarm.log"} {
		os.WriteFile(filepath.Join(dir, to), []byte(p.log(from)+"\n"), 0o600)
	}
	fmt.Printf("  the screen before %q and when it failed, and the logs, are in %s\n", p.step, dir)
}

// models looks whether anything tried to use a real model.
func (p *person) models() {
	for l := range strings.SplitSeq(p.log("claude"), "\n") {
		if l != "" && l != "auth status" {
			Wrong("Claude Code was asked for more than whether it is signed in: claude %.200s", l)
		}
	}
	if p.seller != nil {
		return // what it used is looked at there
	}
	list, _ := p.C.Usage(bg, "provider") // without an answer there is nothing to see
	for _, u := range list {
		if u.Group["provider"] != "script" && u.Group["provider"] != voice { // that one is played too
			Wrong("another model than the script was used: %+v", u)
		}
	}
}

// leave ends Swarm after all steps went well, and looks at what is left behind.
func (p *person) leave() {
	if log := p.log("app.log"); strings.Contains(log, "panicked") {
		Wrong("the app's log has a panic: %s", last(log))
	}
	if log := p.log("swarm/app-start.log"); strings.Contains(log, "constraint") || strings.Contains(log, "panic") {
		Wrong("Swarm's log has errors: %s", last(log))
	}
	pid := p.daemon()
	if pid == 0 {
		fail("the Swarm that the app started is not there any more")
	}
	need(0, syscall.Kill(pid, syscall.SIGTERM))
	p.until("Swarm did not end", func() bool { return p.daemon() == 0 })
	if out, err := exec.Command(Bin, "check", "--dir", p.swarm).CombinedOutput(); err != nil {
		Wrong("swarm check: %s", strings.TrimSpace(string(out)))
	}
	p.until("the app or Swarm left programs running", func() bool {
		return !slices.ContainsFunc(marked(p.dir), func(x process) bool { return !strings.HasPrefix(x.name, "Xvfb ") && !strings.HasPrefix(x.name, "i3 ") })
	})
}
