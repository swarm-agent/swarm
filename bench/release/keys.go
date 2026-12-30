package main

import (
	"os"
	"strings"
	"sync"
)

// given are the keys that this program was given, by the names of their variables. Each test gets only the one of its provider.
var given = map[string]string{}

// keyName is the variable with the key for a provider: see docs/releasing.md.
func keyName(provider string) string { return "SWARM_RELEASE_" + strings.ToUpper(provider) + "_KEY" }

// takeKeys takes them out of the environment, so nothing that is started here gets one with it.
func takeKeys() {
	for _, kv := range os.Environ() {
		if name, key, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "SWARM_RELEASE_") && strings.HasSuffix(name, "_KEY") {
			os.Unsetenv(name)
			if key = strings.TrimSpace(key); key != "" {
				given[name] = key
			}
		}
	}
}

// needsKey has bench/app read the key of the test's provider.
func (t *try) needsKey() error {
	name := keyName(t.provider)
	if t.in = given[name]; t.in == "" {
		return unknown("there is no key in %s", name)
	}
	return nil
}

var (
	namesMu sync.Mutex
	names   []string // whose the sign-in is: see claude.go
)

func hide(name string) {
	namesMu.Lock()
	defer namesMu.Unlock()
	if name != "" {
		names = append(names, name)
	}
}

// hidden is a text without the keys and names, whoever wrote them there.
func hidden(text string) string {
	for _, key := range given {
		text = strings.ReplaceAll(text, key, "[the key]")
	}
	namesMu.Lock()
	defer namesMu.Unlock()
	for _, name := range names {
		text = strings.ReplaceAll(text, name, "[the account]")
	}
	return text
}
