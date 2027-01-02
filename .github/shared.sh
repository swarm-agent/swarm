# What release-test.sh and release.sh both need: GitHub, the sign-in to Google, and what a result of Google means.
# Nothing that Google says is ever shown. Everything here is public, so only numbers, SHA-256 and words of our own are.
set -euo pipefail
shopt -s inherit_errexit
export GIT_TERMINAL_PROMPT=0

# The number of the project at Google. setup.sh there prints it at its end, in the address of the sign-in.
google_number=1090903677420
# The number of the app that makes the version tag. setup.sh prints it when it stores the key of the app.
publisher_app=6505172

project=swarm-release-20261230
door=projects/$google_number/locations/global/workloadIdentityPools/release-github/providers/swarm
store=$project-tested
page=https://github.com/swarm-agent/swarm
repo=https://api.github.com/repos/swarm-agent/swarm
archive=swarm-linux-x86_64.tar.gz
# Names can change, these numbers cannot: the repository, the account swarm-agent that owns it, and our app swarm-local-ai[bot].
repository=1262903051 owner=216872391 app=285462562

# The tests that a release needs, in this order. The same list is at Google, and another one there counts as failed.
tests="no keys and nothing private in the files
the app works
somebody new gets a change made with a real Google model
somebody new gets a change made with a real OpenAI model
somebody new gets a change made with a real OpenRouter model
somebody new gets a change made with a real Fireworks model
somebody new signs in to a STAND-IN for ChatGPT, not the real one, and gets a change made
somebody new signs in to a STAND-IN for Claude Code, not the real one, and gets a change made
the real ElevenLabs is connected, speaks and hears
install.sh installs it on a fresh Ubuntu 24.04
an update from the release before keeps everything
after a newer one that does not start it comes back
install.sh refuses broken downloads
an update refuses broken downloads
removing leaves the person's data"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

out() { printf '%s<<end-of-this-output\n%s\nend-of-this-output\n' "$1" "$2" >>"${GITHUB_OUTPUT:-/dev/null}"; }

stop() {
	local why
	why=$(tr '\r\n' '  ' <<<"$*")
	out why "$why"
	echo "::error::$why" >&2
	exit 1
}

# api METHOD ADDRESS [what curl sends] prints GitHub's answer. 4: there is no such thing. 1: any other refusal. The token goes through a pipe, because everybody can see arguments.
api() {
	local method=$1 address=$2 answer code
	shift 2
	answer=$(curl -q -sS -w '\n%{http_code}' --connect-timeout 30 --max-time 600 -X "$method" "$address" \
		-H @<(echo "Authorization: Bearer $GH_TOKEN") -H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28" "$@") || {
		echo "GitHub did not answer: $method ${address#"$repo"}" >&2
		return 1
	}
	code=${answer##*$'\n'}
	answer=${answer%$'\n'*}
	[[ $code == 2?? ]] || {
		echo "GitHub did not do this: $method ${address#"$repo"}: $code $(jq -r '.message | strings | gsub("[\r\n]+|::"; " ")' <<<"$answer" 2>/dev/null || true)" >&2
		[ "$code" != 404 ] || return 4
		return 1
	}
	echo "$answer"
}

# pages prints a whole list, also if a stranger made it long.
pages() {
	local n some all='[]'
	for ((n = 1; n <= 50; n++)); do
		some=$(api GET "$1?per_page=100&page=$n") || return 1
		all=$(jq -s add <<<"$all$some") || return 1
		[ "$(jq length <<<"$some")" = 100 ] || { echo "$all" && return; }
	done
	return 1
}

# at prints the commit of a branch or tag on GitHub, such as refs/heads/main, or nothing.
at() {
	local found
	found=$(git ls-remote "$page" "$1") || stop "GitHub does not say where $1 is."
	awk -v ref="$1" '$2 == ref { print $1 }' <<<"$found" # git also finds a branch like x/refs/heads/main
}

# sign_in puts Google's token for this workflow into $google. It is good for an hour at most.
# 1: no answer. 2: Google refused, because this is not one of the two workflows or not begun by whom it expects.
sign_in() {
	local proof code
	[[ $google_number =~ ^[0-9]+$ ]] || stop "The number of the project at Google is not in .github/shared.sh yet."
	proof=$(curl -q -fsS --retry 3 --max-time 60 -H @<(echo "Authorization: Bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}") \
		"${ACTIONS_ID_TOKEN_REQUEST_URL:-}&audience=https://iam.googleapis.com/$door" 2>/dev/null | jq -er .value 2>/dev/null) || return 1
	code=$(jq -R --arg door "//iam.googleapis.com/$door" '{audience: $door, grantType: "urn:ietf:params:oauth:grant-type:token-exchange",
		requestedTokenType: "urn:ietf:params:oauth:token-type:access_token", scope: "https://www.googleapis.com/auth/cloud-platform",
		subjectTokenType: "urn:ietf:params:oauth:token-type:jwt", subjectToken: .}' <<<"$proof" |
		curl -q -sS -o "$work/token" -w '%{http_code}' --retry 3 --connect-timeout 30 --max-time 60 -H "Content-Type: application/json" --data-binary @- https://sts.googleapis.com/v1/token 2>/dev/null) || return 1
	case $code in 400 | 401 | 403) return 2 ;; esac
	google=$(jq -er .access_token "$work/token" 2>/dev/null) || return 1
	rm "$work/token"
}

# ask prints what Google answers, for this script only, and keeps quiet about why it did not.
ask() { curl -q -fsS --connect-timeout 30 --max-time 60 "$@" 2>/dev/null; }

# stored NAME FILE gets something from the store of results. 1: it is not there. 2: nobody knows.
stored() {
	local code
	code=$(curl -q -sS --connect-timeout 30 --max-time 900 -o "$2" -w '%{http_code}' -H @<(echo "Authorization: Bearer $google") \
		"https://storage.googleapis.com/storage/v1/b/$store/o/${1//\//%2F}?alt=media" 2>/dev/null) || return 2
	case $code in 200) ;; 404) return 1 ;; *) return 2 ;; esac
}

# judge FILE COMMIT VERSION reads a result. It fails if the result is not exactly as agreed. Else $passed is yes or
# nothing, $sum and $bytes are those of the tested archive, and $text says it all in our own words.
judge() {
	local reason n
	jq -es --arg commit "$2" --arg version "$3" --arg archive "$archive" --arg tests "$tests" '
		def whole($most): type == "number" and . == floor and . >= 0 and . <= $most;
		def model: test(" with a real [A-Za-z]+ model$");
		length == 1 and (.[0] |
			.format == 1 and .commit == $commit and .version == $version and (.result | IN("passed", "failed"))
			and (.seconds | whole(100000)) and (.starts | whole(2)) and (.new_tests | . == null or whole(1000))
			and [.tests[].name] == ($tests | split("\n"))
			and all(.tests[]; (.result | IN("passed", "failed", "not-run")) and (.slips == null or ((.name | model) and (.slips | whole(100)))))
			and (.archive | . == null or (.name == $archive and (.bytes | whole(1000000000))
				and (.sha256 | type == "string" and length == 64 and test("^[0-9a-f]{64}$"))))
			and if .result == "passed"
				then .reason == null and .archive != null and .starts >= 1 and .new_tests != null
					and all(.tests[]; .result == "passed" and ((.name | model | not) or (.slips != null and .slips <= 1)))
				else .reason | type == "string" end)' "$1" >/dev/null 2>&1 || return 1
	passed=
	[ "$(jq -r .result "$1")" != passed ] || passed=yes
	sum=$(jq -r '.archive.sha256 // empty' "$1")
	bytes=$(jq -r '.archive.bytes // empty' "$1")
	reason=$(jq -r '.reason // empty' "$1")
	text="Swarm $3 passed every test at Google."
	[ -n "$passed" ] || case $reason in
	build) text="Swarm $3 could not be built, or the machine for it could not be made ready." ;;
	tests) text="Swarm $3 did not pass: a test failed or was not run." ;;
	other-tests) text="Swarm $3 did not pass: one of the known tests is missing or has another name." ;;
	slips) text="Swarm $3 did not pass: a test with a real model did not say how often the model was wrong, or said more than once." ;;
	key) text="Swarm $3 did not pass: something that has to stay private was in what the tests left. It was not published. The owner has to replace the keys." ;;
	lost) text="Swarm $3 did not pass: Google lost the machine." ;;
	time) text="Swarm $3 did not pass: the time was over." ;;
	no-machine) text="Swarm $3 did not pass: Google lost the machine, and had no room for another one." ;;
	quota | rights | shared-settings | machine-error) text="Swarm $3 did not pass: Google lost the machine, and its project did not allow another one. The owner has to look at the setup there." ;;
	machine-left) text="Swarm $3 did not pass: it is not sure that a machine was deleted. Google does that at its time limit." ;;
	store) text="Swarm $3 did not pass: the tested files could not be stored." ;;
	broke-off) text="Swarm $3 did not pass: the run broke off." ;;
	*) text="Swarm $3 did not pass, for a reason that this workflow does not know." ;;
	esac
	n=$(jq .seconds "$1")
	text+="

Commit: \`$2\`
"
	[ -z "$sum" ] || text+="SHA-256 of \`$archive\`: \`$sum\`
"
	text+="Time: $((n / 60)) minutes
"
	[ "$(jq .starts "$1")" != 2 ] || text+="Google lost a machine, so it began once more.
"
	text+="
| Test | Result |
| --- | --- |
$(jq -r '.tests[] | "| \(.name) | \(if .result == "not-run" then "not run" else .result end)\(if (.slips // 0) > 0 then ", wrong answers of the model: \(.slips)" else "" end) |"' "$1")"
	n=$(jq '.new_tests // 0' "$1")
	[ "$n" = 0 ] || text+="

New tests that are not in this list and passed: $n"
}
