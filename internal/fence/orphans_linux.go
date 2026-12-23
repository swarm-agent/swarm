package fence

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"time"
)

// mark is in the command line of everything that runs behind this fence.
func (f *Fence) mark() []string { return []string{"--setenv", "SWARM_FENCE", f.dir} }

// endOrphans ends what a killed Swarm left behind. Linux ends it all in nearly
// every case; what was just starting can stay, and would work on a copy together
// with this Swarm. Only one Swarm uses the folder, so nothing here is in use.
func (f *Fence) endOrphans() error {
	mark := append([]byte("\x00SWARM_FENCE\x00"+f.dir), 0)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		left := 0
		list, err := os.ReadDir("/proc")
		if err != nil {
			return err
		}
		for _, e := range list {
			pid, err := strconv.Atoi(e.Name())
			if err != nil {
				continue
			}
			p, err := os.FindProcess(pid) // holds on to this very process
			if err != nil {
				continue
			}
			line, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
			if err == nil && bytes.HasPrefix(line, []byte("bwrap\x00")) && bytes.Contains(line, mark) {
				p.Kill()
				left++
			}
			p.Release()
		}
		if left == 0 {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("%d programs of the last Swarm do not end", left)
		}
	}
}
