#!/usr/bin/env bash
# Has Google test a release once. Only .github/workflows/release-test.yml calls it, when a pull request into main is opened:
#
#   look     stops unless our own app opened it in our own repository, and it is a release that can be published as it is, or
#            changes only .github. It reads the commits, and runs nothing of them
#   google   only for a release: takes the result of this commit if there is one. Else it starts the one job at Google,
#            which takes no input and finds the commit itself, and waits for what it says
#   tell     is the required check: fails unless all was right, and writes into the pull request of a release how it went
#
# "Re-run" does the same again. Google tests a commit only once, so that costs nothing once there is a result.
. "$(dirname "$0")/shared.sh"
job=swarm-release-auto
once="A commit is never tested twice. Close this and delete its branch. A repair is a new commit and a new pull request."
kept="This commit was not tested yet and keeps its try, so no new commit or pull request is needed. Each start counts for the limits of 3 a day and 10 in 30 days."

look() {
	local pull branch merged where=$work/swarm
	commit=$(jq -r .pull_request.head.sha "$GITHUB_EVENT_PATH")
	number=$(jq -r .pull_request.number "$GITHUB_EVENT_PATH")
	[[ $commit =~ ^[0-9a-f]{40}$ && $number =~ ^[0-9]+$ ]] || stop "GitHub did not say which pull request this is."
	pull=$(api GET "$repo/pulls/$number") || stop "The pull request cannot be read."
	jq -e --argjson repository $repository --argjson app $app '.base.repo.id == $repository and .head.repo.id == $repository and .user.id == $app and .user.type == "Bot"' <<<"$pull" >/dev/null ||
		stop "Only our own app brings something into main, from a branch of this repository. Nothing was tested."
	out ours yes
	jq -e --arg commit "$commit" '.state == "open" and .base.ref == "main" and .head.sha == $commit' <<<"$pull" >/dev/null ||
		stop "The pull request is closed, or is not at the commit any more that it was opened with. Only that one can be tested."
	branch=$(jq -r .head.ref <<<"$pull")

	git clone -q --filter=blob:none --no-checkout "$page" "$where" && git -C "$where" fetch -q origin "$commit" || stop "The commits cannot be read."
	merged=$(git -C "$where" merge-tree --write-tree origin/main "$commit" 2>/dev/null) || stop "It has a conflict with main. Merge main into dev first."
	if [[ ! $branch =~ ^release-([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
		git -C "$where" diff --quiet origin/main "$merged" -- . ':(exclude).github' ||
			stop "This is no branch like release-1.2.3, and it changes more than .github. Only a release brings that into main."
		out kind files
		echo "It changes only .github, so there is nothing to test."
		return
	fi
	version=${BASH_REMATCH[1]}
	git -C "$where" merge-base --is-ancestor "$commit" origin/dev || stop "Releases are made from dev, and this commit is not on it."
	[ "$(git -C "$where" show "$commit:internal/api/version.txt" 2>/dev/null)" = "$version" ] || stop "The commit has another version in internal/api/version.txt than its branch."
	[ -z "$(at "refs/tags/v$version")" ] || stop "There is a tag v$version already."
	[ "$(git -C "$where" rev-parse "$commit:.github")" = "$(git -C "$where" rev-parse origin/main:.github)" ] || stop ".github is not the same as on main, and a release may not change it. Merge main into dev first."
	[ "$merged" = "$(git -C "$where" rev-parse "$commit^{tree}")" ] || stop "After the merge main would have other files than this commit, which is what gets tested. Merge main into dev first."
	out version "$version"
	out commit "$commit"
	out kind release
	echo "It can be tested."
}

# enter signs in as the account that may start the job, because Google's jobs take no sign-in straight from GitHub.
enter() {
	sign_in || return $?
	google=$(ask -X POST --retry 3 -H @<(echo "Authorization: Bearer $google") -H "Content-Type: application/json" -d '{"scope": ["https://www.googleapis.com/auth/cloud-platform"]}' \
		"https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/release-start@$project.iam.gserviceaccount.com:generateAccessToken" | jq -er .accessToken 2>/dev/null) || return 1
	entered=$SECONDS
}

# result ends this if there is a result of the commit, and comes back if there is none.
result() {
	local code=0
	stored "results/$commit.json" "$work/result" || code=$?
	[ $code != 1 ] || return 0
	[ $code = 0 ] || stop "Google's store did not answer. \"Re-run\" looks again."
	judge "$work/result" "$commit" "$version" || stop "Google's result is not as agreed, so it does not count. $once"
	[ -n "$passed" ] || text+="

$once"
	out text "$text"
	echo "$text"
	[ -n "$passed" ] || exit 1
	out passed yes
	exit 0
}

refused() {
	case $1 in
	busy) stop "Another test is still going. Use \"Re-run\" 20 minutes after it ended." ;;
	day-limit) stop "There were 3 tests today, which is the limit. Use \"Re-run\" tomorrow (UTC)." ;;
	month-limit) stop "There were 10 tests in 30 days, which is the limit. Use \"Re-run\" once the first of them is 30 days old." ;;
	github) stop "GitHub did not answer Google. Use \"Re-run\"." ;;
	store) stop "Google's store did not answer. Use \"Re-run\"." ;;
	no-branch) stop "Google found no branch like release-1.2.3 without a tag. Close this, and start again with a new pull request." ;;
	not-on-dev) stop "Google found that the commit of the release is not on dev. Close this, and start again with a new pull request." ;;
	other-version) stop "Google found another version in the commit than in the name of its branch. Close this, and start again with a new pull request." ;;
	several-branches) stop "There is more than one branch like release-1.2.3 without a tag. Delete the old one, and then use \"Re-run\"." ;;
	no-machine) stop "Google had no room for a machine, also after 15 minutes of asking. $kept Use \"Re-run\" in an hour or so." ;;
	broke-off) stop "Google's job ended before the tests began. $kept Use \"Re-run\"." ;;
	quota) stop "The project at Google may not have so many processors. $kept The owner has to ask Google for more, and then use \"Re-run\"." ;;
	rights) stop "The job lacks a right at Google. $kept The owner has to run the setup there again, and then use \"Re-run\"." ;;
	shared-settings) stop "The project at Google has settings for all machines, which is not safe. $kept The owner has to take them away, and then use \"Re-run\"." ;;
	machine-error) stop "Google refused the machine for another reason. $kept The owner has to look into the private log there, and then use \"Re-run\"." ;;
	tried-before) stop "This commit had its test already, and there is no result of it. $once" ;;
	*) stop "Google's job did not start the test, for a reason that this workflow does not know." ;;
	esac
}

google() {
	local run end code=0 google entered
	commit=$COMMIT version=$VERSION
	[[ $commit =~ ^[0-9a-f]{40}$ && $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || stop "It is not known what to test."
	enter || code=$?
	case $code in
	0) ;;
	2)
		[ "${GITHUB_RUN_ATTEMPT:-1}" = 1 ] || stop "Google did not accept this \"Re-run\". Nothing was started, and nothing is broken. Google only accepts a test that our own app began, so another \"Re-run\" will not help. Instead, close this pull request, delete its branch, and let our app open a new one for a new commit of dev."
		stop "Google refused this workflow. Nothing was started. The owner has to look at the setup at Google before the next \"Re-run\"."
		;;
	*) stop "The sign-in at Google did not work just now. Nothing was started. Use \"Re-run\"." ;;
	esac
	result
	# Not tried twice: if only the answer was lost, the job runs, and another one would be for nothing.
	run=$(ask -X POST -H @<(echo "Authorization: Bearer $google") -H "Content-Type: application/json" -d '{}' \
		"https://run.googleapis.com/v2/projects/$project/locations/us-central1/jobs/$job:run" | jq -er '.metadata.name | split("/") | last' 2>/dev/null) ||
		stop "Google did not say that the test started. \"Re-run\" looks whether there is a result, and else starts it."
	[[ $run =~ ^$job-[a-z0-9]+$ ]] || stop "Google did not say which test it started. \"Re-run\" looks whether there is a result."
	echo "Google's job started. It usually takes 15 to 25 minutes, and up to 15 more if Google has no room at first."
	end=$((SECONDS + ${LONGEST:-10200}))
	while :; do
		sleep "${PAUSE:-20}"
		[ $((SECONDS - entered)) -lt "${RENEW:-1800}" ] || enter || true # if not now, then the next time
		code=0
		stored "answers/$run.json" "$work/answer" || code=$?
		[ $code != 0 ] || break
		[ $SECONDS -lt $end ] || { result && stop "Google's job did not answer in time. \"Re-run\" looks whether there is a result."; }
	done
	jq -es 'length == 1 and .[0].format == 1' "$work/answer" >/dev/null 2>&1 || stop "Google's answer is not as agreed, so it does not count."
	case $(jq -r .answer "$work/answer") in
	refused) refused "$(jq -r .reason "$work/answer")" ;;
	result) ;;
	*) stop "Google's answer is not as agreed, so it does not count." ;;
	esac
	[ "$(jq -r .commit "$work/answer")" = "$commit" ] || stop "Google tested another commit than the one of this pull request. That does not count."
	result
	stop "Google says that there is a result, but it is not there. \"Re-run\" looks again."
}

tell() {
	local good= number
	case "$LOOK $KIND $GOOGLE $PASSED" in
	"success release success yes") good=yes TEXT="$TEXT

Once the owner has approved it, GitHub merges it, and exactly these files are published." ;;
	"success files skipped ") good=yes TEXT="It changes only .github, so there is nothing to test." ;;
	*) TEXT=${TEXT:-${WHY:-The run ended without saying why. \"Re-run\" looks again.}} ;;
	esac
	echo "$TEXT"
	# Only our own app gets an answer, so nobody else can have something written here.
	if [ "$OURS" = yes ] && [ "$KIND" != files ]; then
		number=$(jq -r .pull_request.number "$GITHUB_EVENT_PATH")
		api POST "$repo/issues/$number/comments" -d "$(jq -n --arg body "$TEXT" '{$body}')" >/dev/null || echo "::warning::The comment could not be written."
	fi
	[ -n "$good" ] || exit 1
}

case ${1:-} in
look | google | tell) "$1" ;;
*) stop "usage: bash .github/release-test.sh look | google | tell" ;;
esac
