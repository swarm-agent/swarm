package permit

import (
	"regexp"
	"slices"
	"strings"
)

// What builds, tests and tidies a project takes many options, and some of them name a program,
// a module or a place in the middle of a word. So only the everyday ones are known here, each by
// its full name. Somebody else has to look at the others.

// within finds a full path, a home folder or a way up behind something else in a word.
var within = regexp.MustCompile(`[^\w./*?$)\]}-](/|~|\.\.(/|$))`)

// only wants every option to be one of these. They are patterns, with a space between two. With
// values, which go by the name without its dashes, an option can have only such a value.
func only(options string, values map[string]string) func([]string) bool {
	known := whole(strings.Join(strings.Fields(options), "|"))
	fits := map[string]*regexp.Regexp{}
	for name, v := range values {
		fits[name] = whole(v)
	}
	return func(args []string) bool {
		var next *regexp.Regexp // for the value of the option before
		for _, a := range args {
			if next != nil {
				if !next.MatchString(a) {
					return false
				}
				next = nil
				continue
			}
			if strings.HasPrefix(a, "-") {
				name, v, joined := strings.Cut(a, "=")
				if !known.MatchString(name) {
					return false
				}
				if next = fits[strings.TrimLeft(name, "-")]; next != nil && joined {
					if !next.MatchString(v) {
						return false
					}
					next = nil
				}
			}
			if strings.HasPrefix(a, "@") || within.MatchString(value(a)) { // the first is a file with more options
				return false
			}
		}
		return true
	}
}

func whole(pattern string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + pattern + `)$`) }

// command wants one of these words first, and looks at the rest.
func command(words string, rest func([]string) bool) func([]string) bool {
	return func(args []string) bool {
		return first(strings.Fields(words)...)(args) && rest(args[1:])
	}
}

// passed looks at what comes before and behind the first word that ends a program's own options.
func passed(args []string, end string, own, rest func([]string) bool) bool {
	i := slices.Index(args, end)
	if i < 0 {
		return own(args)
	}
	return own(args[:i]) && rest(args[i+1:])
}

var (
	goOptions = only(`--?(?:v|x|n|a|p|o|c|s|f|m|u|e|race|cover|coverprofile|covermode|coverpkg|json|tags|mod|modfile|trimpath|buildvcs|ldflags|gcflags|run|skip|bench|benchmem|benchtime|count|cpu|list|parallel|short|shuffle|timeout|failfast|fullpath|fuzz|fuzztime|vet|outputdir|update|cpuprofile|memprofile|blockprofile|mutexprofile|trace|fix|diff|deps|test|find|export|compiled|versions|all|src|cmd)`, map[string]string{
		"ldflags": `(?:\s|-s\b|-w\b|-X[ =][\w./-]+=[\w.:+-]*)*`,
		"gcflags": `(?:(?:all|\./\.\.\.)=)?(?:\s|-N\b|-l\b|-m\b|-S\b)*`,
	})
	cargoOptions = only(`--release -r --offline --locked --frozen --all-targets --all-features --no-default-features --features -F --workspace --all --lib --bin --bins
		--example --examples --test --tests --bench --benches --doc --package -p --exclude --message-format --verbose -v+ --quiet -q --color --no-run --no-fail-fast --keep-going
		--jobs -j\d* --profile --target --target-dir --manifest-path --check --fix --allow-dirty --allow-staged --no-deps --edges -e --invert -i --depth --duplicates -d --prefix
		--charset --timings`, map[string]string{"target": `[\w-]+`})
	rustTests  = only(`--nocapture --no-capture --show-output --exact --ignored --include-ignored --test-threads --skip --list --quiet -q --color`, nil)
	rustFormat = only(`--check -l -v -q --edition`, nil)
	lint       = whole(`-[DWAF]|(?:-[DWAF])?(?:clippy::)?[a-z][a-z_-]*|--no-deps`)

	// what a script gets is for a program that is not known
	scriptOptions = `--silent --if-present --watch --watchAll --run --ci --coverage --no-coverage --fix --check --write --noEmit --verbose --bail --runInBand --quiet --grep -t
		--testNamePattern --testPathPatterns? --passWithNoTests --updateSnapshot --maxWorkers --max-warnings -q -v+`
	toScript  = shellFree(only(scriptOptions, nil))
	npmItself = shellFree(only(scriptOptions+` -s --workspaces -ws --workspace -w --include-workspace-root`, map[string]string{"workspace": packages, "w": packages}))
)

const packages = `(?:@[\w.-]+/)?[\w./-]+`

// shellFree refuses what a shell would still take for more than text: scripts run in one of their own.
func shellFree(fits func([]string) bool) func([]string) bool {
	return func(args []string) bool {
		return !strings.ContainsAny(strings.Join(args, ""), "$`\\") && fits(args)
	}
}

func goes(args []string) bool {
	if i := slices.Index(args, "-args"); i > 0 && args[0] == "test" {
		// Behind an option it could be the value of that one, and then more options of go follow.
		if before := args[i-1]; strings.HasPrefix(before, "-") && before != "-v" && !strings.Contains(before, "=") {
			return false
		}
		if slices.ContainsFunc(args[i+1:], func(a string) bool { return within.MatchString(value(a)) }) {
			return false
		}
		args = args[:i]
	}
	return command("build test vet fmt list doc version", goOptions)(args)
}

func cargo(args []string) bool {
	return command("build test check clippy fmt tree", func(rest []string) bool {
		return passed(rest, "--", cargoOptions, func(behind []string) bool {
			switch args[0] {
			case "test":
				return rustTests(behind)
			case "fmt":
				return rustFormat(behind)
			case "clippy": // they go to the compiler
				return !slices.ContainsFunc(behind, func(a string) bool { return !lint.MatchString(a) })
			}
			return len(behind) == 0
		})
	})(args)
}

// ownScript wants a script that a project does with itself only.
func ownScript(own func([]string) bool) func([]string) bool {
	return func(args []string) bool {
		if len(args) > 0 && (args[0] == "run" || args[0] == "run-script") {
			args = args[1:]
		}
		return first(scripts...)(args) && passed(args[1:], "--", own, toScript)
	}
}

var (
	tsc = only(`--noEmit -p --project -b --build --pretty --watch -w --skipLibCheck --strict --incremental --listFiles --declaration -d --emitDeclarationOnly --outDir --target
		--module --jsx --esModuleInterop --version -v --force --verbose --diagnostics`, nil)
	eslint = only(`--fix --fix-dry-run --ext --quiet --max-warnings --cache --ignore-pattern --no-error-on-unmatched-pattern --color --no-color --no-inline-config
		--report-unused-disable-directives --version -v`, nil)
	prettier = only(`--write -w --check -c --list-different -l --ignore-unknown -u --log-level --no-error-on-unmatched-pattern --cache --version`, nil)
	pytest   = only(`-q+ -v+ -x -s -l -k -m -r[A-Za-z]+ -n --quiet --verbose --exitfirst --lf --last-failed --ff --failed-first --nf --sw --stepwise --maxfail --tb --durations --co
		--collect-only --no-header --no-summary --disable-warnings --strict-markers --color --timeout --junitxml --junit-xml --cov --cov-report --no-cov --version`,
		map[string]string{"cov-report": `term|term-missing|xml|html|json`, "tb": `\w+`, "n": `\d+|auto`})
	ruff = command("check format", only(`--fix --diff --check --select --ignore --extend-select --output-format --no-cache --quiet -q --verbose -v --statistics --show-files --exclude
		--line-length --target-version --unsafe-fixes --no-fix --preview --exit-zero`, nil))
	mypy = only(`--strict --ignore-missing-imports --show-error-codes --no-error-summary --pretty --no-incremental --follow-imports --python-version -p -m --package --module
		--exclude --explicit-package-bases --namespace-packages --check-untyped-defs --version`, nil)
	jest = only(`--ci --coverage --no-coverage --runInBand -i --watch --watchAll --testPathPatterns? --testNamePattern -t --silent --verbose --bail --passWithNoTests --maxWorkers -w
		--updateSnapshot -u --no-cache --findRelatedTests --onlyChanged -o --listTests --json --detectOpenHandles --forceExit --version`, nil)
	vitest = only(`--run --watch --coverage --reporter --testNamePattern -t --bail --silent --passWithNoTests --update -u --changed --project --typecheck --version`,
		map[string]string{"reporter": `default|verbose|dot|json|junit|tap|basic`})
)
