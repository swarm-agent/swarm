#!/usr/bin/env bash
# Publishes the files that Google tested. Only .github/workflows/release.yml calls it, after a push to main:
#
#   publish   ends at once if the push changed only .github. Else it stops unless the owner approved exactly the commit that
#             was merged, main has its files, and Google's store says that it passed. Then it puts the tested archive
#             into a draft, compares, makes the tag on the tested commit, publishes, and looks what people get
#   outside   without any sign-in: the release, the checksums, and install.sh from main in an empty home
#   tell      writes into the pull request how it went
#
# Each can run again: a draft that this made is made anew, and what is done already is only checked.
. "$(dirname "$0")/shared.sh"
raw=https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh
actions=41898282 # github-actions[bot], as whom this makes the draft
version=$(cat internal/api/version.txt 2>/dev/null) || version=
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || version=unknown
tag=v$version

sum_of() { sha256sum <"$1" | cut -d' ' -f1; }

# files sets what the release has to have. The checksum is made here, as release.sh of Swarm makes it.
files() {
	echo "$sum  $archive" >"$work/$archive.sha256"
	want="$archive sha256:$sum
$archive.sha256 sha256:$(sum_of "$work/$archive.sha256")"
}

# approved stops unless the last word of the owner on the pull request is an approval of exactly the commit that was
# merged. The rule of main could also count others who may write, such as an app. This does not.
approved() {
	local parents all pull= last n
	parents=$(git cat-file commit HEAD | sed -n '/^$/q; s/^parent //p')
	[ "$(wc -l <<<"$parents")" = 2 ] || stop "main is not at the merge of a pull request."
	commit=${parents##*$'\n'}
	for ((n = 5; n > 0; n--)); do # right after the merge GitHub may not know it yet
		all=$(api GET "$repo/commits/$GITHUB_SHA/pulls") || stop "The pull request cannot be found."
		pull=$(jq -c --arg sha "$GITHUB_SHA" '[.[] | select(.merge_commit_sha == $sha and .base.ref == "main")][0] // empty' <<<"$all")
		[ -z "$pull" ] || break
		sleep "${PAUSE:-20}"
	done
	[ -n "$pull" ] || stop "main is not at the merge of a pull request."
	number=$(jq -r .number <<<"$pull")
	out number "$number"
	jq -e --argjson repository $repository --arg branch "release-$version" '.head.repo.id == $repository and .head.ref == $branch' <<<"$pull" >/dev/null ||
		stop "Pull request $number is not from the branch release-$version of this repository."
	all=$(pages "$repo/pulls/$number/reviews") || stop "The approval cannot be read."
	last=$(jq -r --argjson owner $owner '[.[] | select(.user.id == $owner and .user.type == "User" and (.state | IN("APPROVED", "CHANGES_REQUESTED", "DISMISSED")))]
		| sort_by(.submitted_at) | last // empty | "\(.state) \(.commit_id)"' <<<"$all")
	case $last in
	"APPROVED $commit") echo "The owner approved it." ;;
	"") stop "The owner did not approve pull request $number. Only their own approval publishes." ;;
	APPROVED*) stop "The owner approved another commit of pull request $number than the one that was merged." ;;
	*) stop "The owner's approval of pull request $number does not stand any more." ;;
	esac
}

# tested stops unless Google's store says that the commit passed.
tested() {
	local code=0
	sign_in || stop "Google did not let this workflow in."
	stored "results/$commit.json" "$work/result" || code=$?
	case $code in
	0) ;;
	1) stop "Google has no result of the merged commit." ;;
	*) stop "Google's store did not answer." ;;
	esac
	judge "$work/result" "$commit" "$version" || stop "Google's result of the merged commit is not as agreed, so it does not count."
	[ -n "$passed" ] || stop "The merged commit did not pass at Google."
	out commit "$commit"
	out sum "$sum"
	files
	echo "It passed at Google."
}

still() { [ "$(at refs/heads/main)" = "$GITHUB_SHA" ] || stop "main went on after the approved pull request."; }

# find looks for a release with the tag. One that is public sets $id. A draft that this made before is removed.
find() {
	local all old
	id=
	all=$(pages "$repo/releases") || stop "The releases cannot be read."
	all=$(jq --arg tag "$tag" '[.[] | select(.tag_name == $tag)]' <<<"$all")
	if jq -e 'any(.[]; .draft == false)' <<<"$all" >/dev/null; then
		id=$(jq -r '[.[] | select(.draft == false)][0].id' <<<"$all")
		return
	fi
	jq -e --argjson actions $actions 'all(.[]; .author.id == $actions)' <<<"$all" >/dev/null || stop "There is a draft of $version that this did not make. Delete it first."
	for old in $(jq -r '.[].id' <<<"$all"); do
		api DELETE "$repo/releases/$old" >/dev/null || stop "The draft of a run before could not be removed."
	done
}

# same says whether the release is exactly what it has to be, as a draft or published.
same() { # true | false, whether it is a draft
	local now
	now=$(api GET "$repo/releases/$id") || stop "The release cannot be read."
	jq -e --argjson draft "$1" --arg tag "$tag" --arg name "Swarm $version" --arg want "$want" '.draft == $draft and .tag_name == $tag and .name == $name and .prerelease == false
		and ([.assets[] | "\(.name) \(.digest)"] | sort | join("\n")) == $want' <<<"$now" >/dev/null
}

draft() {
	local name notes answer
	stored "files/$commit/$archive" "$work/$archive" || stop "The tested archive cannot be loaded from Google's store."
	[ "$(stat -c %s "$work/$archive") $(sum_of "$work/$archive")" = "$bytes $sum" ] || stop "The archive in Google's store is not the one that was tested."
	notes="[README.md]($page/blob/$tag/README.md) says how to install and update it.

$text"
	# The target only counts where a tag is missing, and ours is made before publishing. It must not be the number of a
	# commit, because the old Swarm on a server takes such a release for one of its own: see docs/releasing.md.
	answer=$(api POST "$repo/releases" -d "$(jq -n --arg tag_name "$tag" --arg name "Swarm $version" --arg body "$notes" '{$tag_name, $name, $body, target_commitish: "main", draft: true, prerelease: false}')") ||
		stop "GitHub did not make the draft."
	id=$(jq -er .id <<<"$answer") || stop "GitHub did not say which draft it made."
	for name in "$archive" "$archive.sha256"; do
		api POST "${repo/api./uploads.}/releases/$id/assets?name=$name" -H "Content-Type: application/octet-stream" --data-binary "@$work/$name" >/dev/null || stop "$name could not be put into the draft."
	done
	same true || stop "The draft does not have exactly the tested files."
	echo "The draft has the tested files."
}

encode() { base64 -w 0 | tr '+/' '-_' | tr -d =; }

# make_tag puts the tag on the tested commit, by its number, so that a branch that moves now changes nothing. Only one app
# may do that, and it does nothing else: not GITHUB_TOKEN, which every workflow on every branch gets. Its key is in
# Google's closed store. The key and both sign-ins stay in this script, and never get into a file or an argument.
make_tag() {
	local key proof installation token code=0 now n
	[[ $publisher_app =~ ^[0-9]+$ ]] || stop "The number of the publishing app is not in .github/shared.sh yet."
	key=$(ask -H @<(echo "Authorization: Bearer $google") "https://secretmanager.googleapis.com/v1/projects/$project/secrets/release-tag-key/versions/latest:access" |
		jq -er .payload.data 2>/dev/null | base64 -d 2>/dev/null) || stop "Google did not give the key of the publishing app. Is it there?"
	now=$(date +%s)
	proof=$(printf '{"alg":"RS256","typ":"JWT"}' | encode).$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((now - 60)) $((now + 300)) "$publisher_app" | encode)
	proof+=.$(printf %s "$proof" | openssl dgst -sha256 -sign <(printf '%s\n' "$key") 2>/dev/null | encode) || stop "What Google has as the key of the publishing app is no key."
	key=
	installation=$(GH_TOKEN=$proof api GET "$repo/installation") || code=$? # jq also ends with 4, so it comes later
	case $code in
	0) ;;
	4) stop "The publishing app is not installed on swarm." ;;
	*) stop "GitHub did not accept the key of the publishing app. Do the key at Google and publisher_app in .github/shared.sh belong to the same app?" ;;
	esac
	token=$(GH_TOKEN=$proof api POST "https://api.github.com/app/installations/$(jq .id <<<"$installation")/access_tokens" -d '{"repository_ids": ['$repository'], "permissions": {"contents": "write"}}' | jq -er .token) ||
		stop "GitHub did not let the publishing app in. Does it have the right to write contents, and is it not suspended?"
	GH_TOKEN=$token api POST "$repo/git/refs" -d "$(jq -n --arg ref "refs/tags/$tag" --arg sha "$commit" '{$ref, $sha}')" >/dev/null || true # what counts is whether it is there
	GH_TOKEN=$token api DELETE https://api.github.com/installation/token >/dev/null || echo "::warning::The sign-in of the publishing app could not be ended. It ends by itself within an hour."
	for n in 1 2 3; do
		there=$(at "refs/tags/$tag")
		[ -z "$there" ] || return 0
		sleep "${PAUSE:-5}"
	done
	stop "GitHub refused the tag $tag. Is the publishing app named in the rule for tags?"
}

publish() {
	local name there ours=
	[[ ${BEFORE:-} =~ ^[0-9a-f]{40}$ ]] && git fetch -q --depth 1 "$page" "$BEFORE" || stop "The commit before this push cannot be read."
	if git diff --quiet "$BEFORE" HEAD -- . ':(exclude).github'; then
		out new no
		echo "This push changed only .github, so there is no new release."
		return
	fi
	out new yes
	[ "$version" != unknown ] || stop "There is no version like 1.2.3 in internal/api/version.txt."
	approved
	git fetch -q --depth 1 "$page" "$commit" || stop "The merged commit cannot be read."
	# .github may have been repaired on main meanwhile. That also took the owner's approval, and is not in the archive.
	git diff --quiet HEAD "$commit" -- . ':(exclude).github' || stop "main has other files than the merged commit."
	tested
	there=$(at "refs/tags/$tag")
	[ -z "$there" ] || [ "$there" = "$commit" ] || stop "The tag $tag is on another commit than the tested one."
	find
	if [ -z "$id" ]; then
		still
		draft
		still
		[ -n "$there" ] || make_tag
		[ "$there" = "$commit" ] || stop "The tag $tag is not on the tested commit."
		same true || stop "The draft was changed after it was made."
		ours=yes
		api PATCH "$repo/releases/$id" -d "$(jq -n --arg tag_name "$tag" '{$tag_name, draft: false, make_latest: "true"}')" >/dev/null ||
			[ "$(api GET "$repo/releases/$id" | jq -r .draft)" = false ] || stop "GitHub refused to publish the draft."
	fi
	there=$(at "refs/tags/$tag")
	[ "$there" = "$commit" ] || stop "DANGER: $version is published, but its tag is not on the tested commit."
	# Somebody who may write could have changed the draft in its last seconds. What counts is what people get.
	for name in "$archive" "$archive.sha256"; do
		curl -q -fsSL --retry 6 --retry-all-errors --max-time 600 -o "$work/got" "$page/releases/download/$tag/$name" || stop "$name of the published release cannot be downloaded."
		[ "$name sha256:$(sum_of "$work/got")" != "$(grep "^$name " <<<"$want")" ] || continue
		[ -n "$ours" ] && api DELETE "$repo/releases/$id" >/dev/null || stop "DANGER: $name in the published release is not the tested file."
		stop "$name was not the tested file after publishing, so the release was deleted at once. The number $version is used up: take ${version%.*}.$((${version##*.} + 1))."
	done
	same false || stop "DANGER: The published release does not have exactly the two tested files, or has another name."
	echo "$version is published."
}

# seen says whether the public addresses already give the new release. GitHub keeps install.sh for some minutes.
seen() {
	local name latest
	latest=$(curl -q -sS --max-time 60 -o /dev/null -w '%{redirect_url}' "$page/releases/latest") || latest=
	[ "$latest" = "$page/releases/tag/$tag" ] || { echo "The latest release is not $tag." && return 1; }
	curl -q -fsSL --max-time 60 -o "$work/install.sh" "$raw" || { echo "install.sh cannot be downloaded." && return 1; }
	cmp -s "$work/install.sh" install.sh || { echo "install.sh on main is not the approved one yet." && return 1; }
	for name in "$archive" "$archive.sha256"; do
		curl -q -fsSL --max-time 600 -o "$work/$name" "$page/releases/latest/download/$name" || { echo "$name cannot be downloaded." && return 1; }
		[ "$name sha256:$(sum_of "$work/$name")" = "$(grep "^$name " <<<"$want")" ] || { echo "DANGER: $name of the published release is not the tested file." && return 1; }
	done
}

outside() {
	local n why said
	commit=$COMMIT sum=$SUM
	[ -z "${GH_TOKEN:-}${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}" ] || stop "This must not have a token."
	files
	for ((n = ${TRIES:-40}; ; n--)); do
		if why=$(seen); then break; fi
		[ "$n" -gt 1 ] || stop "$why"
		echo "$why Again in 20 seconds."
		sleep "${PAUSE:-20}"
	done
	[ "$(at "refs/tags/$tag")" = "$commit" ] || stop "The tag $tag is not on the tested commit."
	mkdir "$work/home"
	# The command from the README, as somebody who has nothing.
	env -i PATH="$PATH" HOME="$work/home" SHELL=/bin/bash SWARM_NOT_COUNTED=1 bash -o pipefail -c "wget -qO- $raw | sh" || stop "install.sh did not install it."
	said=$(env -i PATH="$PATH" HOME="$work/home" SWARM_NOT_COUNTED=1 "$work/home/.local/bin/swarm" version) || stop "The installed swarm does not start."
	[ "$said" = "swarm $version (release)" ] || stop "The installed swarm is another one: $said"
	tar -xzOf "$work/$archive" swarm | cmp -s - "$work/home/.local/lib/swarm-agents/swarm" || stop "The installed swarm is not the one in the tested archive."
	echo "Anybody can install $version."
}

# public says what people see now, without a sign-in: yes, no, or nothing if that cannot be found out.
public() {
	local code
	code=$(curl -q -sSL --retry 3 --max-time 60 -o /dev/null -w '%{http_code}' "$page/releases/download/$tag/$archive.sha256") || return 0
	case $code in 200) echo yes ;; 404) echo no ;; esac
}

tell() {
	local text again="\"Re-run failed jobs\" at $page/actions/runs/${GITHUB_RUN_ID:-} goes on. What is done already is not done twice."
	WHY=${WHY:-The run ended without saying why.}
	if [ "$OUTSIDE" = success ]; then
		text="Swarm $version is published: $page/releases/latest

It has exactly the tested files. The command in the README installed it on a fresh computer. Nothing is left to do."
	else
		case "$WHY $(public)" in
		DANGER*)
			text="DANGER: Something is wrong with Swarm $version, which is public. Delete it now, do not install: $page/releases

${WHY#DANGER: } The number $version is then used up." ;;
		*"is used up"*) text="Swarm $version is NOT published: $WHY" ;;
		*' yes') text="Swarm $version is published, but not everything was checked: $WHY

The installer changes nothing on a computer if a download is not right. Look at it before telling people. $again" ;;
		*' no') text="Swarm $version is NOT published: $WHY

Until it is, the installer on main gives the release before. Once the cause is gone, $again" ;;
		*) text="It is not known whether Swarm $version is published: $WHY

Look at $page/releases first. $again" ;;
		esac
	fi
	echo "$text"
	[ -n "$NUMBER" ] || { echo "No pull request belongs to this commit, so this stands only here." && return; }
	api POST "$repo/issues/$NUMBER/comments" -d "$(jq -n --arg body "$text" '{$body}')" >/dev/null || stop "The comment could not be written."
}

case ${1:-} in
publish | outside | tell) "$1" ;;
*) stop "usage: bash .github/release.sh publish | outside | tell" ;;
esac
