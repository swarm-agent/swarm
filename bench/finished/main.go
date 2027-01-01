// Command finished checks what the app has to know when somebody pauses: whether the person has finished,
// and whether a sound is a voice. app/examples/finished.rs asks the module of the app, app/src/finished.
//
//	go run ./bench/finished [turns|voice|time]
//
// The speech is made and not real: see clips.tsv. The noises are real: see noises/README.md. It works offline.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	. "swarm/bench/kit"
)

type line struct {
	Set, File, Kind, Lang, Words, Noise string
	Finished, First                     bool
	Pause, Sound, Alone, Both, MS       float64

	Softer, Missed, Wrong float64
	LoudMissed            float64 `json:"loud missed"`
	LoudWrong             float64 `json:"loud wrong"`
	Took                  float64 `json:"ms for a second"`
}

func main() {
	Main("finished", Part{Name: "turns", Run: turns}, Part{Name: "voice", Run: voice}, Part{Name: "time", Run: times})
}

func run(what string) (list []line) {
	build := exec.Command("cargo", "build", "--release", "--quiet", "--locked", "--example", "finished")
	build.Dir = "app"
	if out, err := build.CombinedOutput(); err != nil {
		Must(0, fmt.Errorf("build of the example: %w\n%s", err, out))
	}
	if what == "time" {
		defer Quiet()()
	}
	cmd := exec.Command(filepath.Join("app", "target", "release", "examples", "finished"), "bench/finished", what)
	cmd.Stderr = os.Stderr
	out := Must(cmd.Output())
	for s := bufio.NewScanner(bytes.NewReader(out)); s.Scan(); {
		var l line
		Must(0, json.Unmarshal(s.Bytes(), &l))
		list = append(list, l)
	}
	return list
}

// turns counts both errors: cut off is somebody who was not finished and was taken for it, waits is
// somebody who was finished and was not.
func turns() {
	list := slices.DeleteFunc(run("turns"), func(l line) bool { return l.Set == "" })
	ways := []struct {
		name string
		sure func(line) float64
	}{{"sound", func(l line) float64 { return l.Sound }}, {"words", func(l line) float64 { return l.Alone }}, {"both", func(l line) float64 { return l.Both }}}
	for _, g := range []struct{ name, set, noise string }{{"seen", "t", ""}, {"kept", "k", ""}, {"kept, a fan", "k", "fan-1"}, {"kept, typing", "k", "keyboard-3"}} {
		for _, w := range ways {
			var open, done, cut, waits float64
			for _, l := range list {
				if l.Set != g.set || l.Noise != g.noise {
					continue
				}
				sure := w.sure(l) >= 0.5
				if l.Finished {
					done++
				} else {
					open++
				}
				if sure == l.Finished {
					continue
				}
				if sure {
					cut++
				} else {
					waits++
				}
				if g.name == "kept" && w.name == "both" {
					fmt.Printf("  wrong: %s, sound %.2f, both %.2f, finished %v (%s, %s): %s\n", l.File, l.Sound, l.Both, l.Finished, l.Kind, l.Lang, l.Words)
				}
			}
			if open < 20 || done < 20 {
				Wrong("%s has only %g clips that are open and %g that are finished", g.name, open, done)
			}
			fmt.Printf("  %-14s %-6s %2g of %2g cut off, %2g of %2g wait\n", g.name, w.name, cut, open, waits, done)
			Number(g.name+", "+w.name+": cut off, %", 100*cut/open, 0)
			Number(g.name+", "+w.name+": waits, %", 100*waits/done, 0)
			if m, ok := most[g.name]; ok && w.name == "both" && (cut > m[0] || waits > m[1]) {
				Wrong("%s: %g cut off and %g wait, and it was at most %g and %g", g.name, cut, waits, m[0], m[1])
			}
		}
	}
}

// voice compares the model with the rule of loudness that voice mode had first.
func voice() {
	fmt.Println("  Somebody speaks with a noise, then there is only the noise. In %: voice taken for none, and noise for a voice")
	sum := map[string]*[5]float64{}
	for _, l := range slices.DeleteFunc(run("voice"), func(l line) bool { return l.Set != "" }) {
		fmt.Printf("  %-11s %2g dB softer    model %5.1f %5.1f    loudness %5.1f %5.1f\n", l.Noise, l.Softer, 100*l.Missed, 100*l.Wrong, 100*l.LoudMissed, 100*l.LoudWrong)
		kind, _, _ := strings.Cut(l.Noise, "-")
		name := fmt.Sprintf("%s %g dB softer", kind, l.Softer)
		if sum[name] == nil {
			sum[name] = &[5]float64{}
		}
		for i, v := range []float64{l.Missed, l.Wrong, l.LoudMissed, l.LoudWrong, 0.01} {
			sum[name][i] += v
		}
		if l.Missed > 0.08 {
			Wrong("with %s, %g dB softer, %.0f %% of the voice is missed", l.Noise, l.Softer, 100*l.Missed)
		}
	}
	for _, kind := range []string{"breath", "keyboard", "fan", "cough"} {
		for _, softer := range []string{"20", "10"} {
			s := sum[kind+" "+softer+" dB softer"]
			if s == nil {
				Wrong("%s at %s dB was not tried", kind, softer)
				continue
			}
			Number(kind+" "+softer+" dB softer is a voice, %", s[1]/s[4], 0)
			Number(kind+" "+softer+" dB softer, by loudness, %", s[3]/s[4], 0)
			if s[1] >= s[3] && kind != "cough" {
				Wrong("%s %s dB softer: loudness is as good as the model", kind, softer)
			}
		}
	}
}

func times() {
	var all []float64
	for _, l := range run("time") {
		if l.First {
			Number("load and first answer, ms", l.MS, 0)
		} else {
			all = append(all, l.MS)
		}
	}
	slices.Sort(all)
	Number("an answer, median ms", all[len(all)/2], 0)
	Number("an answer, slowest ms", all[len(all)-1], 100)
}

// most is what was wrong with both together when this was made, and 2 more because processors round in their
// own ways. More than that is a step back. It is no aim: these numbers should become smaller.
var most = map[string][2]float64{"kept": {8, 7}, "kept, a fan": {10, 6}, "kept, typing": {11, 5}}
