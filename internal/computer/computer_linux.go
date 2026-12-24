package computer

import (
	"os"
	"strconv"
	"strings"
)

// ticks is how long all processors worked, and how long they were there.
func ticks() (busy, all uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 9 || f[0] != "cpu" {
		return
	}
	// The two numbers after the eighth are already in the first two.
	for i, s := range f[1:9] {
		n, _ := strconv.ParseUint(s, 10, 64)
		all += n
		if i != 3 && i != 4 { // idle, and waiting for the disk
			busy += n
		}
	}
	return busy, all, true
}

// memory is all of it and what programs hold, in bytes. What Linux only keeps to be
// faster counts as free.
func memory() (all, used int64, ok bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	at := map[string]int64{}
	for l := range strings.Lines(string(b)) {
		k, v, _ := strings.Cut(l, ":")
		if f := strings.Fields(v); len(f) > 0 {
			at[k], _ = strconv.ParseInt(f[0], 10, 64)
		}
	}
	all, free := at["MemTotal"]*1024, at["MemAvailable"]*1024
	return all, all - free, all > 0 && free > 0
}
