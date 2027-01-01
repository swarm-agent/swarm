package claudecode

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// optOuts turn off what Claude Code sends about itself. Any value but an empty one does, also 0 and false:
// https://code.claude.com/docs/en/env-vars
var optOuts = []string{"DISABLE_TELEMETRY", "DISABLE_ERROR_REPORTING", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"}

const mostSettings = 16 << 20 // bytes; a longer file is not read

// optedOut has those that the person set, in Swarm's environment or in their own settings of Claude Code.
// It does not read these settings itself, because of --setting-sources=.
func optedOut() (env []string) {
	theirs := settingsEnv()
	for _, k := range optOuts {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		} else if counts(theirs[k]) {
			env = append(env, k+"=1") // nothing of what the file says goes further
		}
	}
	return env
}

// settingsEnv is the part env of the person's own settings, or nothing if they cannot be read.
func settingsEnv() (env map[string]json.RawMessage) {
	home, _ := os.UserHomeDir()
	path := filepath.Join(cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude")), "settings.json")
	if about, err := os.Stat(path); err != nil || !about.Mode().IsRegular() || about.Size() > mostSettings { // a pipe would never end
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, mostSettings))
	var all map[string]json.RawMessage // not a struct: that would also take "ENV"
	if err != nil || json.Unmarshal(b, &all) != nil || json.Unmarshal(all["env"], &env) != nil {
		return nil
	}
	return env
}

// counts says whether a value of the settings turns something off. They should be strings, but a bare 1 or true is meant as one.
func counts(v json.RawMessage) bool {
	var is any
	json.Unmarshal(v, &is)
	switch is := is.(type) {
	case string:
		return is != ""
	case float64, bool:
		return true
	}
	return false
}
