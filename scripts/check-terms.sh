#!/usr/bin/env bash
# Copyright 2026 The go-runtime Authors
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# check-terms.sh searches files and commit messages for banned terms.
#
# Usage: scripts/check-terms.sh [--all] [--staged] [--range A..B] [--message FILE]
#
#   --all           all files tracked by git, as in the working tree
#   --staged        the staged content of the files changed in the index
#   --range A..B    the files changed in the range (as at B) and the
#                   messages of its commits
#   --message FILE  a commit message file, as passed to a commit-msg hook;
#                   lines starting with '#' and everything from the scissors
#                   line of git commit -v on are ignored
#
# The modes can be combined; without a mode --all is used. The script works
# on the git repository of the current directory.
#
# The list of terms is read from the file named by RT_BANNED_TERMS_FILE. The
# list is kept outside the repository: a file inside the working tree of the
# repository, tracked or not, is refused. Without the variable the script
# prints a notice and exits 0.
#
# Format of the terms file, one entry per line:
#   term        a banned term, matched as a whole word, ignoring case
#   !text       an exclusion: a reported line ("file:line: text") that
#               contains text, ignoring case, is dropped; for unavoidable
#               uses such as identifiers of other libraries
#   # comment   ignored, as are blank lines; CR line ends are accepted
# Terms are fixed strings, not patterns. Whole-word matching misses a term
# glued to other letters or digits (e.g. inside a longer identifier); add
# such spellings as terms of their own.
#
# Output: "file:line: text" for files and "commit <sha>: text" for commit
# messages. Exit status: 0 no matches, 1 matches found, 2 error.

set -euo pipefail

usage() {
	sed -n '/^# Usage:/,/^# messages/p' "$0" | sed 's/^# \{0,1\}//' >&2
	exit 2
}

die() {
	echo "check-terms: $*" >&2
	exit 2
}

all=0 staged=0 range="" message=""
while [ $# -gt 0 ]; do
	case "$1" in
	--all) all=1 ;;
	--staged) staged=1 ;;
	--range)
		[ $# -ge 2 ] || usage
		range="$2"
		shift
		;;
	--message)
		[ $# -ge 2 ] || usage
		message="$2"
		shift
		;;
	-h | --help) usage ;;
	*) usage ;;
	esac
	shift
done
if [ "$staged" = 0 ] && [ -z "$range" ] && [ -z "$message" ]; then
	all=1
fi

if [ -z "${RT_BANNED_TERMS_FILE:-}" ]; then
	echo "check-terms: RT_BANNED_TERMS_FILE is not set; skipping the check for banned terms" >&2
	exit 0
fi
[ -f "$RT_BANNED_TERMS_FILE" ] && [ -r "$RT_BANNED_TERMS_FILE" ] ||
	die "cannot read the terms file $RT_BANNED_TERMS_FILE"

top="$(git rev-parse --show-toplevel 2>/dev/null)" || die "not inside a git repository"
top="$(realpath "$top")"
list="$(realpath "$RT_BANNED_TERMS_FILE")"
case "$list" in
"$top"/*) die "the terms file $RT_BANNED_TERMS_FILE lies inside the repository; keep it outside" ;;
esac
cd "$top"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Split the list into terms and exclusions.
tr -d '\r' <"$list" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' |
	grep -v -e '^$' -e '^#' >"$tmp/entries" || true
grep -v '^!' "$tmp/entries" >"$tmp/terms" || true
{ grep '^!' "$tmp/entries" || true; } | sed 's/^!//' | grep -v '^$' >"$tmp/excl" || true
if [ ! -s "$tmp/terms" ]; then
	echo "check-terms: the terms file lists no terms; nothing to check" >&2
	exit 0
fi

found=0

# filter reports the lines of file $1 ("name:line: text", "commit <sha>:
# text" or "message: text") that hold a term, minus the excluded ones. grep
# exits 1 for no match and 2 or more for errors, which must not be taken for
# "no match".
filter() {
	local rc=0
	[ -s "$1" ] || return 0
	grep -i -w -F -f "$tmp/terms" "$1" >"$tmp/hits" || rc=$?
	[ "$rc" -le 1 ] || die "grep failed"
	if [ -s "$tmp/excl" ]; then
		rc=0
		grep -v -i -F -f "$tmp/excl" "$tmp/hits" >"$tmp/hits2" || rc=$?
		[ "$rc" -le 1 ] || die "grep failed"
		mv "$tmp/hits2" "$tmp/hits"
	fi
	if [ -s "$tmp/hits" ]; then
		cat "$tmp/hits"
		found=1
	fi
}

# fileref turns "name:line:text" into "name:line: text".
fileref() {
	sed 's/^\([^:]*\):\([0-9][0-9]*\):/\1:\2: /' "$1" >"$1.out"
	mv "$1.out" "$1"
}

# grep_rev appends the hits in the content of the files listed NUL-separated
# in $1, at revision $2 (":" for the index), to file $3.
grep_rev() {
	local f rc
	: >"$3"
	while IFS= read -r -d '' f; do
		rc=0
		git show "$2$f" | grep -I -H -n --label="$f" -i -w -F -f "$tmp/terms" >>"$3" || rc=$?
		[ "$rc" -le 1 ] || die "cannot search $f at ${2%:}"
	done <"$1"
	fileref "$3"
}

if [ "$all" = 1 ]; then
	rc=0
	git -c core.quotePath=false grep --no-color -I -n -i -w -F -f "$tmp/terms" >"$tmp/araw" || rc=$?
	[ "$rc" -le 1 ] || die "git grep failed"
	fileref "$tmp/araw"
	filter "$tmp/araw"
fi

if [ "$staged" = 1 ]; then
	git diff --cached --name-only -z --diff-filter=ACMR >"$tmp/sfiles"
	grep_rev "$tmp/sfiles" ":" "$tmp/sraw"
	filter "$tmp/sraw"
fi

if [ -n "$range" ]; then
	case "$range" in
	*..*) ;;
	*) die "--range needs the form A..B" ;;
	esac
	end="${range#*..}"
	end="${end#.}"
	[ -n "$end" ] || end=HEAD
	git rev-parse --verify --quiet "$end^{commit}" >/dev/null || die "unknown revision $end"
	git diff --name-only -z --diff-filter=ACMR "$range" -- >"$tmp/rfiles" || die "cannot list the files of $range"
	grep_rev "$tmp/rfiles" "$end:" "$tmp/rraw"
	filter "$tmp/rraw"
	git rev-list "$range" >"$tmp/commits" || die "cannot list the commits of $range"
	: >"$tmp/craw"
	while IFS= read -r c; do
		git log -1 --format=%B "$c" | tr -d '\r' | sed "s/^/commit $c: /" >>"$tmp/craw"
	done <"$tmp/commits"
	filter "$tmp/craw"
fi

if [ -n "$message" ]; then
	[ -r "$message" ] || die "cannot read the message file $message"
	tr -d '\r' <"$message" |
		sed '/^# -\{24\} >8 -\{24\}$/,$d' |
		{ grep -v '^#' || true; } | sed 's/^/message: /' >"$tmp/msg"
	filter "$tmp/msg"
fi

if [ "$found" = 1 ]; then
	echo "check-terms: banned terms found; see the list in $RT_BANNED_TERMS_FILE" >&2
	exit 1
fi
exit 0
