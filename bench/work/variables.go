package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	. "swarm/bench/kit"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// variables checks which variables of an environment can be set, and which its commands get.
func variables() {
	fmt.Println("variables: those that an environment can set, and those of an earlier one")
	w := newWorld(1, 1, 100)
	defer w.end()
	Must(0, w.C.Set(bg, "tasks", map[string]string{"model": "script/calls=1&tokens=3&rate=1000"}))
	p := Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{w.repo}}))
	usual := map[string]string{"GOFLAGS": "-trimpath '-ldflags=-s -w' -tags=a,b", "CARGO_PROFILE_DEV_DEBUG": "0", "NODE_ENV": "test", "ENV": "test", "NODE_OPTIONS": "--max-old-space-size=4096",
		"LD_LIBRARY_PATH": "/usr/local/cuda/lib64:/opt/x/lib", "CC": "ccache clang-17", "CFLAGS": "-O2 -I/opt/x/include -Wall", "CGO_LDFLAGS": "-L/opt/x/lib -lx -Wl,-rpath,/opt/x/lib", "MAKEFLAGS": "-j8", "LDFLAGS": "-X main.version=1.2",
		"RUSTFLAGS": "-C target-cpu=native -Clink-arg=-fuse-ld=lld -D warnings", "RUSTC_WRAPPER": "sccache", "PYTHONPATH": "src", "PYTEST_ADDOPTS": "-q -p no:cacheprovider --tb=short", "GOWORK": "off", "CARGO_TARGET_DIR": "target/agent",
		"BROWSER": "none", "NPM_CONFIG_REGISTRY": "http://localhost:4873", "LD_SDK_KEY": "none", "PORT": "3000", "COLOR": "a b'c"}
	e := Must(w.C.CreateEnvironment(bg, wire.Environment{Name: "usual", Projects: []string{p.ID}, Variables: usual}))
	for _, kv := range []string{"CDPATH=x", "cdpath=x", "BASH_ENV=x", "SHELLOPTS=xtrace", "PS4=x", "IFS=x", "LD_AUDIT=x", "MAKEFILES=x", "MAKE_COMMAND=x", "GNUPGHOME=x", "RIPGREP_CONFIG_PATH=x", "XDG_CONFIG_HOME=x", "GIT_DIR=x", "npm_config_script_shell=x", "YARN_YARN__PATH=x",
		"CARGO_TARGET_X86_64_UNKNOWN_LINUX_GNU_RUNNER=x", "GOFLAGS=-trimpath -toolexec=x", "GOFLAGS=--o=x", "GOFLAGS=-tags=a\v-o=x", "GOFLAGS=-tags=a\u00a0-o=x", "GOFLAGS='-toolexec=x y'", "GOFLAGS=\"-o=x\"", "GOFLAGS=-ldflags=-extld=x", "LD_LIBRARY_PATH=lib", "LD_LIBRARY_PATH=/usr/lib:", "LD_LIBRARY_PATH=/usr/../tmp",
		"CC=./cc", "CFLAGS=-O2 -fplugin=x", "RUSTC_WRAPPER=./x", "RUSTFLAGS=-Clinker=./x", "NODE_OPTIONS=--no-warnings -r ./x", "NODE_OPTIONS=\"--require\" x", "PYTEST_ADDOPTS=-p x", "MAKEFLAGS=-j8 --eval=x", "CARGO_TARGET_DIR=../x", "ENV=./x"} {
		k, v, _ := strings.Cut(kv, "=")
		if _, err := w.C.UpdateEnvironment(bg, e.ID, wire.EnvironmentChange{SetVariables: map[string]string{k: v}}); err == nil || !strings.Contains(err.Error(), k) || !strings.Contains(err.Error(), "cannot be set") {
			Wrong("%s was set: %v", kv, err)
		}
	}
	if _, err := w.C.CreateEnvironment(bg, wire.Environment{Name: "other", Variables: map[string]string{"MAKEFILES": "x"}}); err == nil {
		Wrong("a new environment has MAKEFILES")
	}

	// run gives what the commands of a task find of these variables.
	run := func() string {
		s := Must(w.C.StartTask(bg, wire.NewTask{Project: p.ID, Environment: e.ID, Title: "look", Brief: script.Calls(bash("echo; env"))}))
		_, a := w.done(s.ID, 0)
		if len(a) != 1 {
			Wrong("%d answers", len(a))
			return ""
		}
		return a[0].Text
	}
	has := func(when, out string) {
		for k, v := range usual {
			if !slices.Contains(strings.Split(out, "\n"), k+"="+v) {
				Wrong("%s, commands do not get %s: %.300s", when, k, out)
			}
		}
	}
	has("in an ordinary environment", run())

	// An earlier version had saved others.
	w.End(syscall.SIGTERM)
	db := Must(sql.Open("sqlite3", "file:"+filepath.Join(w.Dir, "swarm.db")))
	Must(db.Exec(`update cards set data=json_set(data,'$.variables.CDPATH','/tmp','$.variables.GOTOOLDIR','x') where id=?`, e.ID))
	Must(0, db.Close())
	w.Start()
	out := run()
	has("in an earlier environment", out)
	if strings.Contains(out, "\nCDPATH=") || strings.Contains(out, "\nGOTOOLDIR=") {
		Wrong("commands get what cannot be set: %.300s", out)
	}
	chat := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Asks", Model: "script/calls=1&tokens=3&rate=1000"})).ID
	_, a := w.do(chat, use("read_environment", in{"environment": "usual"}))
	says("the environment says which", a[0], false, "...CDPATH cannot be set\n- GOTOOLDIR cannot be set")
	about := "still there"
	if e = Must(w.C.UpdateEnvironment(bg, e.ID, wire.EnvironmentChange{About: &about})); len(e.Variables) != len(usual)+2 {
		Wrong("after another change the environment has %v", e.Variables)
	}
	if e = Must(w.C.UpdateEnvironment(bg, e.ID, wire.EnvironmentChange{RemoveVariables: []string{"CDPATH", "GOTOOLDIR"}})); len(e.Variables) != len(usual) {
		Wrong("after they were removed the environment has %v", e.Variables)
	}
}
