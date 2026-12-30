#!/usr/bin/env bash
# The two parts of .github/workflows/release.yml that talk to GitHub:
#
#   bash .github/draft.sh check   says whether the last commit can become a release
#   bash .github/draft.sh make    puts the files in the folder release into a draft, if their SHA-256 is $TESTED
#
# The tag is made by GitHub when the person publishes. So that it is on exactly this commit, the draft is for a branch
# of its own, release-1.2.3, which nothing else moves: dev may have gone on by then. It is not for the number of the
# commit, because the old Swarm on a server takes such a release for one of its own: see docs/releasing.md.
set -euo pipefail
shopt -s inherit_errexit
cd "$(dirname "$0")/.."

file=swarm-linux-x86_64.tar.gz
repo=$GITHUB_API_URL/repos/$GITHUB_REPOSITORY
page=$GITHUB_SERVER_URL/$GITHUB_REPOSITORY
commit=$(git rev-parse HEAD)
id=   # of the draft
made= # yes, once there is the branch

stop() {
	echo "$*" >&2
	exit 1
}

# api METHOD ADDRESS [what curl sends] prints the answer. If GitHub refuses, it says what GitHub said.
api() {
	local method=$1 address=$2 answer
	shift 2
	if ! answer=$(curl -sS --fail-with-body --connect-timeout 30 --max-time 600 -X "$method" "$address" \
		-H @<(echo "Authorization: Bearer $GH_TOKEN") -H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28" "$@"); then
		stop "GitHub did not do this: $method ${address#"$repo"}: $(jq -r '.message // .' <<<"$answer" 2>/dev/null || echo "$answer")"
	fi
	echo "$answer"
}

# there says whether GitHub has a branch or tag. Without an answer it stops.
there() {
	local code=0
	git ls-remote --exit-code origin "$1" >/dev/null || code=$?
	[ $code = 0 ] || [ $code = 2 ] || stop "GitHub does not say whether there is $1"
	[ $code = 0 ]
}

# free stops if the version is taken. A draft from before is never replaced: it may have been changed by hand.
free() {
	local drafts
	if there "refs/tags/$tag"; then stop "There is a tag $tag already. Change internal/api/version.txt first."; fi
	drafts=$(api GET "$repo/releases?per_page=100")
	if [ "$(jq --arg tag "$tag" 'any(.[]; .tag_name == $tag)' <<<"$drafts")" != false ]; then
		stop "There is a draft of $version already: $page/releases. Publish it, or delete it and the branch $branch, and start again."
	fi
	if there "refs/heads/$branch"; then stop "There is a branch $branch already, without a draft. Delete it at $page/branches, and start again."; fi
}

check() {
	local other
	[ "$GITHUB_REF" = refs/heads/dev ] || stop "Releases are made from the branch dev, and this was started with ${GITHUB_REF#refs/heads/}. Start it again and choose dev under \"Use workflow from\"."
	free
	git fetch -q --depth 1 origin main
	other=$(git diff --name-only --diff-filter=d FETCH_HEAD HEAD -- .github/workflows)
	[ -z "$other" ] || stop "GitHub would refuse the draft, because this is not the same on main: $other. Bring it to main first: see docs/releasing.md."
	echo "$version can be made from $commit"
}

# undo takes away what is not complete, so that nobody publishes it.
undo() {
	local code=$?
	trap - EXIT
	if [ -n "$id" ]; then (api DELETE "$repo/releases/$id") || echo "A draft that is NOT COMPLETE is left. Delete it: $page/releases" >&2; fi
	if [ -n "$made" ]; then (api DELETE "$repo/git/refs/heads/$branch") || echo "The branch $branch is left. Delete it: $page/branches" >&2; fi
	exit $code
}

make() {
	local sum release upload name want assets text
	[[ ${TESTED:-} =~ ^[0-9a-f]{64}$ ]] || stop "It is not known which files were tested."
	sum=$(sha256sum <"release/$file")
	[ "${sum%% *}" = "$TESTED" ] || stop "release/$file is not the file that was tested any more."
	[ "$(cat "release/$file.sha256")" = "$TESTED  $file" ] || stop "release/$file.sha256 is not for the file that was tested."
	free

	trap undo EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM HUP
	api POST "$repo/git/refs" -d "$(jq -n --arg ref "refs/heads/$branch" --arg sha "$commit" '{$ref, $sha}')" >/dev/null
	made=yes
	text="[README.md]($page/blob/$tag/README.md) says how to install and update it.

Made from commit $commit and [tested]($page/actions/runs/$GITHUB_RUN_ID). SHA-256 of \`$file\`: \`$TESTED\`"
	release=$(jq -n --arg tag_name "$tag" --arg target_commitish "$branch" --arg body "$text" '{$tag_name, $target_commitish, $body, draft: true, name: "NOT COMPLETE, do not publish"}')
	release=$(api POST "$repo/releases" -d "$release")
	id=$(jq -er .id <<<"$release")
	upload=$(jq -er '.upload_url | sub("\\{.*"; "")' <<<"$release")
	for name in "$file" "$file.sha256"; do
		api POST "$upload?name=$name" -H "Content-Type: application/octet-stream" --data-binary "@release/$name" >/dev/null
	done

	# What counts is what GitHub has now.
	want=$(for name in "$file" "$file.sha256"; do echo "$name sha256:$(sha256sum <"release/$name" | cut -d ' ' -f 1)"; done)
	assets=$(api GET "$repo/releases/$id/assets" | jq -r 'sort_by(.name)[] | "\(.name) \(.digest)"')
	[ "$assets" = "$want" ] || stop "GitHub has other files in the draft than those that were tested: $assets"
	[ "$(api GET "$repo/git/ref/heads/$branch" | jq -r .object.sha)" = "$commit" ] || stop "The branch $branch is not at the tested commit."
	release=$(api PATCH "$repo/releases/$id" -d "$(jq -n --arg name "Swarm $version" --arg target_commitish "$branch" '{$name, $target_commitish, draft: true}')")
	jq -e --arg tag "$tag" --arg branch "$branch" '.draft and .tag_name == $tag and .target_commitish == $branch' <<<"$release" >/dev/null || stop "GitHub made another draft than it was told."
	trap - EXIT INT TERM HUP

	text=$(jq -r '.html_url | sub("/releases/tag/"; "/releases/edit/")' <<<"$release")
	echo "The draft of $version is there: $text"
	cat >>"$GITHUB_STEP_SUMMARY" <<-END
		## Swarm $version is ready, and not public yet

		Every test ran and passed on the files in the draft. Leave the tag, the target \`$branch\` and **Set as the latest release** as they are, and click **Publish release**:

		### [Open the draft]($text)

		- Commit, which gets the tag \`$tag\`: \`$commit\`
		- SHA-256 of \`$file\`: \`$TESTED\`

		If you do not want it, delete the draft and the [branch]($page/branches) \`$branch\`.
	END
}

version=$(cat internal/api/version.txt 2>/dev/null) || version=
if [ -z "$version" ] && [ "${1:-}" = check ]; then
	stop "The branch ${GITHUB_REF#refs/heads/} has no Swarm that can be released. Start it again and choose dev under \"Use workflow from\"."
fi
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || stop "internal/api/version.txt has no version like 1.2.3"
tag=v$version
branch=release-$version
case ${1:-} in
check | make) "$1" ;;
*) stop "usage: bash .github/draft.sh check|make" ;;
esac
