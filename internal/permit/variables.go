package permit

import (
	"regexp"
	"slices"
	"strings"
)

// Variable says why an environment of a project cannot set a variable to a value, or nothing if it can.
func Variable(name, value string) (why string) {
	name = strings.TrimRight(many.ReplaceAllString(strings.ToUpper(name), "_"), "_") // some programs read all these spellings
	if unset.MatchString(name) {
		return "cannot be set"
	}
	for _, s := range some {
		if s.names.MatchString(name) && !s.fits(value) {
			return "cannot be set to this value"
		}
	}
	return ""
}

var many = regexp.MustCompile(`__+`)

// unset are the variables that no environment sets.
var unset = names(`
	PATH HOME USER LOGNAME SHELL TERM TMPDIR SWARM_BASE SWARM_COMMANDS?
	BASH_ENV BASH_XTRACEFD BASH_LOADABLES_PATH BASH_COMPAT BASHOPTS SHELLOPTS PS4 CDPATH GLOBIGNORE EXECIGNORE IFS POSIXLY_CORRECT
	LD_PRELOAD LD_AUDIT LD_DEBUG(?:_OUTPUT)? LD_PROFILE(?:_OUTPUT)? LD_ORIGIN_PATH LD_TRACE_LOADED_OBJECTS DYLD_.* GCONV_PATH LOCPATH NLSPATH MALLOC_TRACE
	GIT_.* XDG_CONFIG_HOME XDG_CONFIG_DIRS XDG_RUNTIME_DIR DBUS_SESSION_BUS_ADDRESS SYSTEMD_.*
	RIPGREP_CONFIG_PATH GREP_OPTIONS MAGIC SIMPLE_BACKUP_SUFFIX
	GNUPGHOME MAKE MAKE_COMMAND MAKEFILES GNUMAKEFLAGS MFLAGS CARGO_MAKEFLAGS
	GOTOOLDIR GOCACHEPROG GOPACKAGESDRIVER GOAUTH GCCGO GCCGOTOOLDIR
	GCC_EXEC_PREFIX COMPILER_PATH DEPENDENCIES_OUTPUT SUNPRO_DEPENDENCIES CCC_OVERRIDE_OPTIONS CCACHE_PREFIX(?:_CPP)? CCACHE_COMPILER CCACHE_CONFIGPATH
	(?:CARGO_BUILD_)?RUST(?:C|DOC) RUSTFMT CARGO_ALIAS_.* CARGO_TARGET_.*_RUNNER CARGO_REGISTR.*_CREDENTIAL_PROVIDERS?
	NODE_REDIRECT_WARNINGS NODE_REPL_EXTERNAL_MODULE OPENSSL_MODULES OPENSSL_ENGINES SSLKEYLOGFILE ESBUILD_BINARY_PATH
	P?NPM_CONFIG_(?:SCRIPT_SHELL|SHELL|NODE_OPTIONS|USERCONFIG|GLOBALCONFIG|GIT|NODE_GYP|DIR|LOCAL_PREFIX|(?:GLOBAL_)?PNPMFILE)
	YARN_(?:RC_FILENAME|YARN_?PATH|PLUGINS|INJECT_ENVIRONMENT_FILES|SCRIPT_SHELL|CWD) BUN_OPTIONS BUN_INSPECT_PRELOAD
	PYTHONHOME PYTHONSTARTUP PYTHONUSERBASE PYTHONPLATLIBDIR PYTEST_PLUGINS`)

const (
	bin    = `(?:/usr/(?:local/)?bin/)?`
	triple = `(?:_\w+_(?:UNKNOWN|APPLE|PC|LINUX)_\w+)?` // such as _x86_64_unknown_linux_gnu
	text   = `[\w./:=,+"'\\%^-]*`

	goLinker = `(?:\s|-s\b|-w\b|-X[\x20=][\w./-]+=[\w.:+-]*|-linkmode[\x20=](?:internal|external|auto)\b|-extldflags[\x20=]["']?-static\b["']?)*`
	goValue  = `(?:-ldflags=` + goLinker + `|-gcflags=(?:(?:all|\./\.\.\.)=)?(?:\s|-N\b|-l\b|-m\b)*)`

	linker = `-Wl(?:,(?:-rpath(?:-link)?|-z|-s|-S|-O\d|-E|-B(?:symbolic|static|dynamic)|-dead_strip|--(?:no-)?(?:as-needed|gc-sections|strip-all|export-dynamic|build-id|undefined|start-group|end-group|allow-multiple-definition|hash-style))(?:=[\w./:$-]*)?|,[\w./:$][\w./:$-]*)+
		-fuse-ld=(?:lld|mold|gold|bfd) -[lL]\x20?` + text + ` -s -static(?:-libgcc|-libstdc\+\+|-pie)? -pthread -no-pie -pie -rdynamic -nostartfiles -nostdlib -framework\x20\w+`
	compiler = `-(?:I|isystem|D|U)\x20?` + text + ` -[Og]\w* -std=[\w+:]+ -w -W -pipe -ansi -pedantic -shared -W[a-z][\w=+-]*
		-m(?:arch|tune|cpu|fpu|float-abi|abi|32|64|sse|ssse|avx|fma|bmi|popcnt|macosx-version-min|no-)[\w=.+-]*
		-f(?:no-)?(?:pic|pie|PIC|PIE|lto|sanitize|stack-protector|stack-clash-protection|cf-protection|omit-frame-pointer|common|exceptions|rtti|visibility|strict|data-sections|function-sections|unwind-tables|asynchronous-unwind-tables|permissive|signed-char|unsigned-char|fast-math|openmp|debug-prefix-map|file-prefix-map|macro-prefix-map|diagnostics-color)` + text
)

// some are the variables that an environment sets only to certain values.
var some = []struct {
	names *regexp.Regexp
	fits  func(value string) bool
}{
	{names(`LD_LIBRARY_PATH CARGO_HOME RUSTUP_HOME GOROOT COREPACK_HOME OPENSSL_CONF P?NPM_CONFIG_PREFIX`), installed},
	{names(`CARGO_(?:BUILD_)?TARGET_DIR CARGO_BUILD_BUILD_DIR GOWORK GOCOVERDIR NODE_V8_COVERAGE COVERAGE_FILE COVERAGE_RCFILE COVERAGE_PROCESS_START RUFF_OUTPUT_FILE`), local},
	{names(`ENV BROWSER RUSTUP_TOOLCHAIN CARGO_BUILD_TARGET`), whole(`[\w.-]*`).MatchString},
	{names(`GOENV`), whole(`(?:off)?`).MatchString},
	{names(`MAKEFLAGS`), flags(`-?[ks]*(?:j\x20?\d*)? --jobs(?:=\d+)? --silent --keep-going --no-print-directory --output-sync(?:=\w+)?`)},
	{names(`GOFLAGS`), flags(goValue + ` '` + goValue + `' "` + goValue + `"
		--?(?:v|x|n|a|p|race|msan|asan|cover|covermode|coverpkg|json|tags|mod|modcacherw|trimpath|buildvcs|buildmode|installsuffix|pgo|linkshared|run|skip|bench|benchmem|benchtime|count|cpu|parallel|short|shuffle|timeout|failfast|fullpath|fuzztime|vet)(?:=[!#-&(-~]*)?`)},
	{names(`(?:HOST_|TARGET_)?(?:CC|CXX|CPP|FC|AR|LD|RANLIB)` + triple + ` CARGO_TARGET_.*_LINKER`),
		whole(`(?:` + bin + `s?ccache )?` + bin + `(?:(?:[\w.]+-)*(?:gcc|g\+\+|cc|c\+\+|clang|clang\+\+|cpp|gfortran|flang|tcc|icx|icpx|ar|ranlib|ld|lld|ld\.\w+|mold)(?:-[\w.]+)?|zig (?:cc|c\+\+|ar))?(?: -m(?:32|64)| -std=[\w+]+| -pthread)*`).MatchString},
	{names(`PKG_CONFIG` + triple), whole(bin + `(?:[\w.]+-)*(?:pkg-config|pkgconf)|`).MatchString},
	{names(`(?:HOST_|TARGET_)?(?:C|CXX|CPP|LD)FLAGS` + triple + ` CGO_(?:C|CXX|CPP|F|LD)FLAGS`), flags(compiler + " " + linker + ` -X[\x20=][\w./-]+=[\w.:+-]*`)},
	{names(`(?:CARGO_BUILD_)?RUSTC_(?:WORKSPACE_)?WRAPPER`), whole(`(?:` + bin + `s?ccache)?`).MatchString},
	{names(`(?:CARGO_.*)?RUST(?:DOC)?FLAGS`), flags(`(?:-C\s?|--codegen[\s=])(?:(?:target-cpu|target-feature|opt-level|debuginfo|lto|codegen-units|panic|overflow-checks|debug-assertions|strip|prefer-dynamic|relocation-model|instrument-coverage|link-dead-code|force-frame-pointers|embed-bitcode|symbol-mangling-version|split-debuginfo|metadata|rpath)(?:=[\w.,+-]*)?|linker=` + bin + `(?:[\w.]+-)*(?:gcc|cc|clang|lld|mold)(?:-[\d.]+)?|link-arg=(?:` + strings.Join(strings.Fields(linker), "|") + `))
		--(?:check-)?cfg[\s=][\w="'(),-]+ --cap-lints[\s=]\w+ -[DWAF]\s?[\w:-]+ -[lL]\s?[\w./:=-]+ -Z\s?(?:threads|sanitizer|share-generics|macro-backtrace)(?:=[\w,-]*)?`)},
	{names(`NODE_OPTIONS`), flags(`--(?:max[-_]old[-_]space[-_]size|max[-_]semi[-_]space[-_]size|max-http-header-size|stack[-_]size|stack[-_]trace[-_]limit|unhandled-rejections|dns-result-order|conditions)(?:=|\s)[\w-]+
		--(?:no-)?(?:openssl-legacy-provider|enable-source-maps|preserve-symlinks(?:-main)?|warnings|deprecation|trace-(?:warnings|deprecation|uncaught)|throw-deprecation|pending-deprecation|expose[-_]gc|insecure-http-parser|network-family-autoselection|experimental-(?:vm-modules|fetch|strip-types|transform-types|global-webcrypto|global-customevent|require-module|detect-module|json-modules|wasm-modules|import-meta-resolve|sqlite|websocket|webstorage))
		--disable-warning=\w+`)},
	{names(`PYTEST_ADDOPTS`), flags(`-[qvxsl]+ -r\w+ -p\s?no:\w+ -[nkm]\s?\w+
		--(?:quiet|verbose|exitfirst|lf|last-failed|ff|failed-first|nf|sw|stepwise|no-header|no-summary|disable-warnings|strict-markers|strict-config|no-cov|showlocals)
		--(?:maxfail|tb|durations|color|timeout|cov|capture|import-mode|numprocesses|dist)[\s=][\w.-]+ --cov-report[\s=](?:term|term-missing|xml|html|json) --cov`)},
}

func names(list string) *regexp.Regexp { return whole(strings.Join(strings.Fields(list), "|")) }

// flags wants every option in a value to be one of these.
func flags(list string) func(string) bool {
	return regexp.MustCompile(`^\s*(?:(?:` + strings.Join(strings.Fields(list), "|") + `)(?:[\s\x1f]+|$))*$`).MatchString
}

// installed wants only folders of the computer.
func installed(value string) bool {
	return value == "" || value == "/dev/null" || !slices.ContainsFunc(strings.Split(strings.ReplaceAll(value, ";", ":"), ":"), func(p string) bool {
		first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
		return !strings.HasPrefix(p, "/") || !slices.Contains([]string{"usr", "opt", "lib", "lib64", "etc"}, first) || climbs(p)
	})
}

// local wants a place in the copy.
func local(value string) bool {
	return !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "~") && !climbs(value)
}

func climbs(p string) bool { return slices.Contains(strings.Split(p, "/"), "..") }
