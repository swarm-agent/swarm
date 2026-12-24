//go:build !linux

package computer

func ticks() (busy, all uint64, ok bool) { return }
func memory() (all, used int64, ok bool) { return }
