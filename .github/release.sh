#!/usr/bin/env bash
# Publishes the release that .github/release.json names. Only .github/workflows/release.yml calls it:
#
#   publish   ends at once if this push to main brought no new release.json. Else it stops unless the owner approved
#             exactly what was merged, and main, the branch of the release, the tag and the draft with both files are
#             what was approved. Then it makes the tag on the tested commit, publishes the draft as the latest release,
#             and looks at once whether people get the approved files
#   outside   without any sign-in: the release, the checksums, and install.sh from main in an empty home
#   tell      writes into the pull request how it went
#
# Each can run again: what is done already is only checked.
set -euo pipefail
shopt -s inherit_errexit

page=https://github.com/swarm-agent/swarm
repo=https://api.github.com/repos/swarm-agent/swarm
raw=https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh
archive=swarm-linux-x86_64.tar.gz
# The account swarm-agent, which owns the repository: https://api.github.com/users/swarm-agent. A name can change, this number cannot.
owner=216872391
# What main may have beside the files of the tested commit.
ours=".github/release.json
.github/release.sh
.github/workflows/release.yml"

out() { echo "$1=$2" >>"${GITHUB_OUTPUT:-/dev/null}"; }

stop() {
	local why
	why=$(tr '\r\n' '  ' <<<"$*")
	out why "$why"
	echo "::error::$why" >&2
	exit 1
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# api METHOD ADDRESS [what curl sends] prints the answer. The token goes through a pipe, because everybody can see arguments.
api() {
	local method=$1 address=$2 answer code
	shift 2
	answer=$(curl -q -sS -w '\n%{http_code}' --connect-timeout 30 --max-time 300 -X "$method" "$address" \
		-H @<(echo "Authorization: Bearer $GH_TOKEN") -H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28" "$@") || {
		echo "GitHub did not answer: $method ${address#"$repo"}" >&2
		return 1
	}
	code=${answer##*$'\n'}
	answer=${answer%$'\n'*}
	[[ $code == 2?? ]] || {
		echo "GitHub did not do this: $method ${address#"$repo"}: $code $(jq -r '.message // .' <<<"$answer" 2>/dev/null || true)" >&2
		return 1
	}
	echo "$answer"
}

sum() { sha256sum <"$1" | cut -d' ' -f1; }

# at prints the commit of a branch or tag on GitHub, such as refs/heads/main, or nothing.
at() {
	local found
	found=$(git ls-remote "$page" "$1") || stop "GitHub does not say where $1 is."
	cut -f1 <<<"$found"
}

read_plan() {
	[ -f .github/release.json ] || stop "There is no .github/release.json."
	version=$(jq -r .version .github/release.json)
	commit=$(jq -r .commit .github/release.json)
	[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && $commit =~ ^[0-9a-f]{40}$ ]] &&
		jq -e --arg a "$archive" '(.files | keys) == [$a, $a + ".sha256"] and all(.files[]; test("^[0-9a-f]{64}$"))' .github/release.json >/dev/null ||
		stop ".github/release.json is not as it has to be."
	tag=v$version
	branch=release-$version
	want=$(jq -r '.files | to_entries | sort_by(.key)[] | "\(.key) sha256:\(.value)"' .github/release.json)
}

# find gets the one release with the tag, draft or not, into $release, and stops if it is not the approved one.
find() {
	local all
	all=$(api GET "$repo/releases?per_page=100") || stop "The releases cannot be read."
	all=$(jq --arg tag "$tag" '[.[] | select(.tag_name == $tag)]' <<<"$all")
	[ "$(jq length <<<"$all")" = 1 ] || stop "There have to be exactly one draft or release with the tag $tag, and there are $(jq length <<<"$all")."
	release=$(jq '.[0]' <<<"$all")
	id=$(jq -r .id <<<"$release")
	draft=$(jq -r .draft <<<"$release")
	[ "$(jq -r .name <<<"$release")" = "Swarm $version" ] || stop "The draft has another title than Swarm $version."
	[ "$(jq -r .prerelease <<<"$release")" = false ] || stop "The draft is marked as a pre-release."
	[ "$draft" = false ] || [ "$(jq -r .target_commitish <<<"$release")" = "$branch" ] || stop "The draft has another target than $branch."
	[ "$(jq -r '.assets | sort_by(.name)[] | "\(.name) \(.digest)"' <<<"$release")" = "$want" ] && return
	[ "$draft" = true ] || stop "DANGER: The published release does not have exactly the two approved files."
	stop "The draft does not have exactly the two approved files."
}

# pull gets the number of the pull request that made this commit of main into $number, or nothing.
pull() {
	local all
	all=$(api GET "$repo/commits/$GITHUB_SHA/pulls") || stop "The pull request cannot be found."
	number=$(jq -r --arg sha "$GITHUB_SHA" '[.[] | select(.merge_commit_sha == $sha and .base.ref == "main")][0].number // empty' <<<"$all")
}

# approved stops unless the last word of the owner on the pull request is an approval of exactly the commit that was
# merged. The rule of main also counts others who may write, such as an app. This does not.
approved() {
	local parents all last n number=
	parents=$(git cat-file commit HEAD | sed -n '/^$/q; s/^parent //p')
	[ "$(wc -l <<<"$parents")" = 2 ] || stop "main is not at the merge of a pull request."
	for ((n = 5; ; n--)); do # right after the merge GitHub may not know it yet
		pull
		if [ -n "$number" ] || [ "$n" = 1 ]; then break; fi
		sleep "${PAUSE:-20}"
	done
	[ -n "$number" ] || stop "main is not at the merge of a pull request."
	all=$(api GET "$repo/pulls/$number/reviews?per_page=100") || stop "The approval cannot be read."
	[ "$(jq length <<<"$all")" -lt 100 ] || stop "There are too many reviews to be sure of the approval."
	last=$(jq -r --argjson owner $owner '[.[] | select(.user.id == $owner and .user.type == "User" and (.state | IN("APPROVED", "CHANGES_REQUESTED", "DISMISSED")))]
		| sort_by(.submitted_at) | last // empty | "\(.state) \(.commit_id)"' <<<"$all")
	case $last in
	"APPROVED ${parents##*$'\n'}") echo "The owner approved it." ;;
	"") stop "The owner did not approve pull request $number. Only their own approval publishes." ;;
	APPROVED*) stop "The owner approved another commit of pull request $number than the one that was merged." ;;
	*) stop "The owner's approval of pull request $number does not stand any more." ;;
	esac
}

# new says whether this push to main brought a new release.json. By hand it always counts as new.
new() {
	[ "${GITHUB_EVENT_NAME:-}" = push ] || return 0
	[ -f .github/release.json ] || return 1
	git fetch -q --depth 1 "$page" "$BEFORE" || stop "The commit before this push cannot be read."
	! git diff --quiet "$BEFORE" HEAD -- .github/release.json
}

# check stops unless all is as it was approved. It needs what find got.
check() {
	local other name main released
	approved
	main=$(at refs/heads/main)
	released=$(at "refs/heads/$branch")
	[ "$main" = "$GITHUB_SHA" ] || stop "main went on after the approved pull request."
	[ "$released" = "$commit" ] || stop "The branch $branch is not at the tested commit."
	git fetch -q --depth 1 "$page" "$commit" || stop "The tested commit cannot be read."
	other=$(git diff-tree -r --no-renames --name-only "$commit" HEAD)
	[ "$other" = "$ours" ] || stop "main has other files than the tested commit: $(grep -vxF "$ours" <<<"$other" | head -n 5 || true)"
	for name in "$archive" "$archive.sha256"; do
		curl -q -fsSL --retry 3 --max-time 600 -o "$work/$name" -H @<(echo "Authorization: Bearer $GH_TOKEN") -H "Accept: application/octet-stream" \
			"$(jq -r --arg name "$name" '.assets[] | select(.name == $name).url' <<<"$release")" || stop "$name cannot be loaded from the draft."
		[ "$name sha256:$(sum "$work/$name")" = "$(grep "^$name " <<<"$want")" ] || stop "$name in the draft is not the approved file."
	done
	echo "All is as approved."
}

publish() {
	local answer name got there
	# Said only after every comparison was right.
	local byhand="Every comparison was right, so the owner can publish the draft by hand: $page/releases"
	if ! new; then
		out new no
		echo "This push brought no new release."
		return
	fi
	out new yes
	read_plan
	there=$(at "refs/tags/$tag")
	[ -z "$there" ] || [ "$there" = "$commit" ] || stop "The tag $tag is on another commit than the tested one."
	find
	if [ "$draft" = true ]; then
		check
		# The tag comes first and by the number of the commit, so a branch that moves now changes nothing.
		if [ -z "$there" ]; then
			answer=$(api POST "$repo/git/refs" -d "$(jq -n --arg ref "refs/tags/$tag" --arg sha "$commit" '{$ref, $sha}')" 2>&1) || answer="GitHub refused the tag $tag. $answer"
			there=$(at "refs/tags/$tag")
			[ -n "$there" ] || stop "$answer $byhand"
		fi
		[ "$there" = "$commit" ] || stop "The tag $tag is not on the tested commit."
		find
		# Without its tag GitHub would take the tag away from the draft. Tag and target stay what they are.
		answer=$(api PATCH "$repo/releases/$id" -d "$(jq -n --arg tag_name "$tag" --arg target_commitish "$branch" '{$tag_name, $target_commitish, draft: false, make_latest: "true"}')" 2>&1) || {
			find
			[ "$draft" = false ] || stop "GitHub refused to publish the draft. $answer $byhand"
		}
	fi
	there=$(at "refs/tags/$tag")
	[ "$there" = "$commit" ] || stop "$version is published, but its tag is not on the tested commit."
	# The draft could have been changed after the check. What counts is what people get.
	for name in "$archive" "$archive.sha256"; do
		curl -q -fsSL --retry 6 --retry-all-errors --max-time 600 -o "$work/$name" "$page/releases/download/$tag/$name" || stop "$name of the published release cannot be downloaded."
		got=$(sum "$work/$name")
		if [ "$name sha256:$got" != "$(grep "^$name " <<<"$want")" ]; then
			api PATCH "$repo/releases/$id" -d "$(jq -n --arg tag_name "$tag" '{$tag_name, draft: true}')" >/dev/null ||
				stop "DANGER: $name in the published release is not the approved file, and it could not be taken back."
			stop "$name was not the approved file after publishing, so the release was taken back and is a draft again."
		fi
	done
	echo "$version is published."
}

# seen says whether the public addresses already give the new release. GitHub keeps install.sh for some minutes.
seen() {
	local name latest
	latest=$(curl -q -sS --max-time 60 -o /dev/null -w '%{redirect_url}' "$page/releases/latest") || latest=
	[ "$latest" = "$page/releases/tag/$tag" ] || { echo "The latest release is not $tag: $latest" && return 1; }
	curl -q -fsSL --max-time 60 -o "$work/install.sh" "$raw" || { echo "install.sh cannot be downloaded." && return 1; }
	cmp -s "$work/install.sh" install.sh || { echo "install.sh on main is not the approved one yet." && return 1; }
	for name in "$archive" "$archive.sha256"; do
		curl -q -fsSL --max-time 600 -o "$work/$name" "$page/releases/latest/download/$name" || { echo "$name cannot be downloaded." && return 1; }
		[ "$name sha256:$(sum "$work/$name")" = "$(grep "^$name " <<<"$want")" ] || { echo "DANGER: $name of the published release is not the approved file." && return 1; }
	done
}

outside() {
	local n why said there
	read_plan
	[ -z "${GH_TOKEN:-}" ] || stop "This must not have a token."
	for ((n = ${TRIES:-40}; ; n--)); do
		if why=$(seen); then break; fi
		[ "$n" -gt 1 ] || stop "$why"
		echo "$why Again in 20 seconds."
		sleep "${PAUSE:-20}"
	done
	there=$(at "refs/tags/$tag")
	[ "$there" = "$commit" ] || stop "The tag $tag is not on the tested commit."
	mkdir "$work/home"
	# The command from the README, as somebody who has nothing.
	env -i PATH="$PATH" HOME="$work/home" SHELL=/bin/bash SWARM_NOT_COUNTED=1 bash -o pipefail -c "wget -qO- $raw | sh" || stop "install.sh did not install it."
	said=$(env -i PATH="$PATH" HOME="$work/home" SWARM_NOT_COUNTED=1 "$work/home/.local/bin/swarm" version) || stop "The installed swarm does not start."
	[ "$said" = "swarm $version (release)" ] || stop "The installed swarm is another one: $said"
	tar -xzOf "$work/$archive" swarm | cmp -s - "$work/home/.local/lib/swarm-agents/swarm" || stop "The installed swarm is not the one in the approved file."
	echo "Anybody can install $version."
}

# public says what people see now, without a sign-in: yes, no, or nothing if that cannot be found out.
public() {
	local code
	code=$(curl -q -sSL --retry 3 --max-time 60 -o /dev/null -w '%{http_code}' "$page/releases/download/v$version/$archive.sha256") || return 0
	case $code in 200) echo yes ;; 404) echo no ;; esac
}

tell() {
	local number text run again
	version=$(jq -r .version .github/release.json 2>/dev/null) || version=unknown
	run=$page/actions/runs/${GITHUB_RUN_ID:-}
	again="\"Re-run failed jobs\" at $run goes on. What is done already is not done twice."
	if [ "${OUTSIDE:-}" = success ]; then
		text="Swarm $version is published: $page/releases/latest

It has exactly the approved files. The command in the README installed it on a fresh computer. Nothing is left to do."
	else
		WHY=${WHY:-The run ended without saying why.}
		case "$WHY $(public)" in
		DANGER*)
			text="DANGER: Swarm $version is public with a wrong file. Delete it now, do not install: $page/releases

${WHY#DANGER: } If releases are locked in the settings, v$version is then used up for good: then use ${version%.*}.$((${version##*.} + 1))."
			;;
		*' yes')
			text="Swarm $version is published, but not everything was checked: $WHY

The installer changes nothing on a computer if a download is not right. Look at it before telling people. $again"
			;;
		*' no')
			text="Swarm $version is NOT published: $WHY

Until it is, the installer on main finds no files, says so, and changes nothing. Once the cause is gone, $again"
			;;
		*)
			text="It is not known whether Swarm $version is published: $WHY

Look at $page/releases first. $again"
			;;
		esac
		text+="

The exception for the tag v$version is still open in the rules."
	fi
	echo "$text"
	pull
	[ -n "$number" ] || { echo "No pull request belongs to this commit, so this stands only here." && return; }
	api POST "$repo/issues/$number/comments" -d "$(jq -n --arg body "$text" '{$body}')" >/dev/null || stop "The comment could not be written."
}

case ${1:-} in
publish | outside | tell) "$1" ;;
*) stop "usage: bash .github/release.sh publish | outside | tell" ;;
esac
