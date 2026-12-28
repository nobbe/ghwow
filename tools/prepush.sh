#!/bin/bash
# What pre-push checks: gofmt and go vet over everything (cheap, and vet compiles every package and
# its tests, so a change that breaks a caller is found), then the tests of what this push changes:
# the Go packages it touches (go test -race). The whole suite runs with `make test`.
#
# Which files changed: the pre-push hook hands over the refs being pushed on stdin; each is taken
# against what the remote has (or, for a new branch, against where it left origin/main). By hand,
# with a terminal for stdin, it is what this branch adds to origin/main. PREPUSH_DRYRUN=1 prints
# the plan and runs nothing. A repository with no origin/main yet is tested in full.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

ZERO=0000000000000000000000000000000000000000
changed=$(mktemp)
trap 'rm -f "$changed"' EXIT
everything=0

note_range() { # base head: add the files that differ
  git diff --name-only --diff-filter=ACMR "$1" "$2" >> "$changed"
}

have_refs=0
if [[ ! -t 0 ]]; then
  while read -r _ local_sha _ remote_sha; do
    [[ -z "${local_sha:-}" ]] && continue
    have_refs=1
    [[ "$local_sha" == "$ZERO" ]] && continue # a branch being deleted
    if [[ "$remote_sha" != "$ZERO" ]] && git merge-base --is-ancestor "$remote_sha" "$local_sha" 2>/dev/null; then
      base="$remote_sha"
    else
      base=$(git merge-base origin/main "$local_sha" 2>/dev/null || true)
    fi
    if [[ -n "$base" ]]; then note_range "$base" "$local_sha"; else everything=1; fi
  done
fi
if [[ "$have_refs" == 0 ]]; then
  base=$(git merge-base origin/main HEAD 2>/dev/null || true)
  if [[ -n "$base" ]]; then note_range "$base" HEAD; else everything=1; fi
fi
sort -u -o "$changed" "$changed"

# The Go packages to test: those with a changed file. A changed module file can change any of them.
go_pkgs=""
if [[ "$everything" == 1 ]] || grep -qE '^(go\.mod|go\.sum|go\.work)$' "$changed"; then
  go_pkgs="./..."
else
  while read -r dir; do
    # A package that build tags leave empty here (cmd/ghwow-gui needs -tags gui) has nothing to test.
    [[ -d "$dir" && "$(go list -e -f '{{len .GoFiles}}' "./$dir")" != 0 ]] && go_pkgs="$go_pkgs ./$dir"
  done < <(grep '\.go$' "$changed" | xargs -r -n1 dirname | sort -u)
fi

echo "pre-push: $(wc -l < "$changed") changed files; Go: ${go_pkgs:-none}"
if [[ "${PREPUSH_DRYRUN:-}" == 1 ]]; then
  exit 0
fi

test -z "$(gofmt -l .)" || { echo "gofmt needed on:"; gofmt -l .; exit 1; }
go vet ./...
go vet -tags gui ./cmd/ghwow-gui
if [[ -n "$go_pkgs" ]]; then
  # shellcheck disable=SC2086
  go test -race $go_pkgs
fi
