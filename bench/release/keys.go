package main

import (
	"os"
	"strings"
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

// hidden is a text without the keys, whoever wrote them there.
func hidden(text string) string {
	for _, key := range given {
		text = strings.ReplaceAll(text, key, "[the key]")
	}
	return text
}
