#!/usr/bin/env bash
# Puts the tested files of a release into a draft on GitHub. It works from any computer with bash, curl and jq, with a
# token for the repository in GH_TOKEN, and takes all that it has to know about the commit from GitHub:
#
#   bash .github/draft.sh check COMMIT         says whether the commit can become a release
#   bash .github/draft.sh make COMMIT FOLDER   makes the draft from the files in the folder
#
# The folder has what release.sh made from that commit, and the .tested that "go run ./bench/release" put beside it
# because every test passed: the SHA-256 and the name of the file as sha256sum prints them, then a test in each line.
#
# The tag is made by GitHub when the person publishes. So that it is on exactly this commit, the draft is for a branch
# of its own, release-1.2.3, which nothing else moves: dev may have gone on by then. It is not for the number of the
# commit, because the old Swarm on a server takes such a release for one of its own: see docs/releasing.md.
set -euo pipefail
shopt -s inherit_errexit

file=swarm-linux-x86_64.tar.gz
repo=https://api.github.com/repos/swarm-agent/swarm
page=https://github.com/swarm-agent/swarm
id=   # of the draft
made= # yes, once there is the branch

stop() {
	echo "$*" >&2
	exit 1
}

# api METHOD ADDRESS [what curl sends] prints the answer. If GitHub refuses, it says what GitHub said. With $missing
# it prints that if there is no such thing. The token goes through a pipe, because everybody can see arguments.
api() {
	local method=$1 address=$2 answer code
	shift 2
	answer=$(curl -q -sS -w '\n%{http_code}' --connect-timeout 30 --max-time 600 -X "$method" "$address" \
		-H @<(echo "Authorization: Bearer $token") -H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28" "$@") ||
		stop "GitHub did not answer: $method ${address#"$repo"}"
	code=${answer##*$'\n'}
	answer=${answer%$'\n'*}
	if [ "$code" = 404 ] && [ -n "${missing:-}" ]; then
		answer=$missing
	elif [[ $code != 2?? ]]; then
		stop "GitHub did not do this: $method ${address#"$repo"}: $code $(jq -r '.message // .' <<<"$answer" 2>/dev/null || echo "$answer")"
	fi
	echo "$answer"
}

# there says whether GitHub has a branch or tag, such as heads/dev. Without an answer it stops.
there() {
	local found
	found=$(api GET "$repo/git/matching-refs/$1") || exit 1 # because set -e does not count inside an if
	found=$(jq --arg ref "refs/$1" 'any(.[]; .ref == $ref)' <<<"$found") || exit 1
	[ "$found" != false ]
}

# free stops if the version is taken. A draft from before is never replaced: it may have been changed by hand.
free() {
	local drafts
	if there "tags/$tag"; then stop "There is a tag $tag already. Change internal/api/version.txt first."; fi
	drafts=$(api GET "$repo/releases?per_page=100")
	if [ "$(jq --arg tag "$tag" 'any(.[]; .tag_name == $tag)' <<<"$drafts")" != false ]; then
		stop "There is a draft of $version already: $page/releases. Publish it, or delete it and the branch $branch, and start again."
	fi
	if there "heads/$branch"; then stop "There is a branch $branch already, without a draft. Delete it at $page/branches, and start again."; fi
}

# ready stops if the commit cannot become a release, and finds out its version.
ready() {
	local answer main other
	answer=$(missing='{"status": "not there"}' api GET "$repo/compare/dev...$commit" | jq -r .status)
	[ "$answer" = behind ] || [ "$answer" = identical ] || stop "Releases are made from the branch dev, and $commit is not in dev on GitHub."
	version=$(missing='{"content": ""}' api GET "$repo/contents/internal/api/version.txt?ref=$commit" | jq -r '.content | gsub("\n"; "") | @base64d')
	[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || stop "$commit has no version like 1.2.3 in internal/api/version.txt, so it has no Swarm that can be released."
	tag=v$version
	branch=release-$version
	free
	main=$(missing='[]' api GET "$repo/contents/.github/workflows?ref=main")
	answer=$(missing='[]' api GET "$repo/contents/.github/workflows?ref=$commit")
	other=$(jq -r --argjson main "$main" 'map({path, sha}) - ($main | map({path, sha})) | map(.path) | join(", ")' <<<"$answer")
	[ -z "$other" ] || stop "GitHub would refuse the draft, because this is not the same on main: $other. Bring it to main first."
}

check() {
	ready
	echo "$version can be made from $commit"
}

# has says whether a program in the archive has a line in it. It is not started: here it could take the token.
has() {
	local program=$1 count
	shift
	count=$(tar -xzOf "$folder/$file" "$program" | { LC_ALL=C grep -ca "$@" || [ $? = 1 ]; }) || stop "$program cannot be read from $folder/$file."
	[ "$count" != 0 ]
}

# undo takes away what is not complete, so that nobody publishes it.
undo() {
	local code=$?
	trap - EXIT
	trap '' INT TERM HUP
	set +e # also without a terminal to write to
	if [ -n "$id" ]; then (api DELETE "$repo/releases/$id" >/dev/null) || echo "A draft that is NOT COMPLETE is left. Delete it: $page/releases" >&2; fi
	if [ -n "$made" ]; then (api DELETE "$repo/git/refs/heads/$branch" >/dev/null) || echo "The branch $branch is left. Delete it: $page/branches" >&2; fi
	exit $code
}

make() {
	local name sum line tests release upload want assets told other text
	for name in "$file" "$file.sha256" "$file.tested"; do
		[ -f "$folder/$name" ] || stop "There is no $folder/$name. Only files that passed every test become a draft."
	done
	sum=$(sha256sum <"$folder/$file")
	sum=${sum%% *}
	line="$sum  $file"
	[ "$(head -n 1 "$folder/$file.tested")" = "$line" ] || stop "$folder/$file is not the file that was tested."
	tests=$(tail -n +2 "$folder/$file.tested" | sed '/^[[:space:]]*$/d; s/^/- /')
	[ -n "$tests" ] || stop "$folder/$file.tested names no test that passed."
	cmp -s "$folder/$file.sha256" <(echo "$line") || stop "$folder/$file.sha256 is not for the file that was tested."
	ready
	# release.sh has the compiler put both into swarm, where a zero byte is before and after each. The app only says its version.
	has swarm -zxF -e "$commit" || stop "$folder/$file was not made from $commit."
	has swarm -zxF -e "$version" || stop "swarm in $folder/$file is not $version, which $commit is."
	has swarm-app -e "swarm-app ${version//./\\.}\$" || stop "swarm-app in $folder/$file is not $version, which $commit is."

	trap undo EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM HUP
	api POST "$repo/git/refs" -d "$(jq -n --arg ref "refs/heads/$branch" --arg sha "$commit" '{$ref, $sha}')" >/dev/null
	made=yes
	text="[README.md]($page/blob/$tag/README.md) says how to install and update it.

Made from commit $commit. SHA-256 of \`$file\`: \`$sum\`

These tests passed on exactly that file:

$tests"
	release=$(jq -n --arg tag_name "$tag" --arg target_commitish "$branch" --arg body "$text" '{$tag_name, $target_commitish, $body, draft: true, name: "NOT COMPLETE, do not publish"}')
	release=$(api POST "$repo/releases" -d "$release")
	id=$(jq -er .id <<<"$release")
	upload=$(jq -er '.upload_url | sub("\\{.*"; "")' <<<"$release")
	for name in "$file" "$file.sha256"; do
		api POST "$upload?name=$name" -H "Content-Type: application/octet-stream" --data-binary "@$folder/$name" >/dev/null
	done

	# What counts is what GitHub has now.
	want=$(echo "$line" | sha256sum)
	want="$file sha256:$sum
$file.sha256 sha256:${want%% *}"
	assets=$(api GET "$repo/releases/$id/assets" | jq -r 'sort_by(.name)[] | "\(.name) \(.digest)"')
	[ "$assets" = "$want" ] || stop "GitHub has other files in the draft than those that were tested: $assets"
	[ "$(api GET "$repo/git/ref/heads/$branch" | jq -r .object.sha)" = "$commit" ] || stop "The branch $branch is not at the tested commit."
	# The tag is sent again, so that the draft keeps it with its new name.
	told=$(jq -n --arg tag_name "$tag" --arg target_commitish "$branch" '{draft: true, $tag_name, $target_commitish}')
	release=$(api PATCH "$repo/releases/$id" -d "$(jq --arg name "Swarm $version" '. + {$name}' <<<"$told")")
	other=$(jq -nr --argjson told "$told" 'input as $got | [$told | to_entries[] | select($got[.key] != .value)
		| "\(.key) was told as \(.value | tojson) and came back as \($got[.key] | tojson)"] | join(", ")' <<<"$release") || stop "GitHub's answer about the draft cannot be read."
	[ -z "$other" ] || stop "GitHub made another draft than it was told: $other."
	text=$(jq -er '.html_url | sub("/releases/tag/"; "/releases/edit/")' <<<"$release")
	trap - EXIT INT TERM HUP

	cat <<-END
		Swarm $version is ready, and not public yet. Every test ran and passed on the files in the draft:

		    $text

		Leave the tag, the target $branch and "Set as the latest release" as they are, and click "Publish release".

		Commit, which gets the tag $tag: $commit
		SHA-256 of $file: $sum

		If you do not want it, delete the draft, and then the branch $branch at $page/branches
	END
}

usage="usage: bash .github/draft.sh check COMMIT
       bash .github/draft.sh make COMMIT FOLDER"
case ${1:-} in
check) [ $# = 2 ] || stop "$usage" ;;
make) [ $# = 3 ] || stop "$usage" ;;
*) stop "$usage" ;;
esac
commit=$2
folder=${3:-}
[[ $commit =~ ^[0-9a-f]{40}$ ]] || stop "COMMIT is all 40 characters of its number, as \"git rev-parse HEAD\" prints it."
for name in curl jq; do
	command -v "$name" >/dev/null || stop "$name is missing on this computer."
done
[[ ${GH_TOKEN:-} =~ ^[A-Za-z0-9._-]+$ ]] || stop "GH_TOKEN has no token for GitHub."
export -n token="$GH_TOKEN" # for this script, and for no program that it starts
unset GH_TOKEN
"$1"
