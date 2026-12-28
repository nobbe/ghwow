#!/bin/bash
# Refuses commits and pushes that add secrets. Only added lines are checked.
#
# Usage: secret-gate.sh --staged
#        secret-gate.sh --range <git log revision args...>
#
# A deliberate fixture can be let through with "secret-gate:allow" on the line.
# Same idea as the gate in allodswg, with the patterns that only matter there left out.
set -euo pipefail

case "${1:-}" in
  --staged)
    patch() { git diff --cached -U0 --no-color --no-ext-diff; }
    added() { git diff --cached --name-only --diff-filter=ACR; }
    ;;
  --range)
    shift
    revs=("$@")
    patch() { git log -p -U0 --no-color --no-ext-diff --diff-merges=first-parent --format= "${revs[@]}"; }
    added() { git log --name-only --diff-filter=ACR --diff-merges=first-parent --format= "${revs[@]}"; }
    ;;
  *)
    echo "usage: $0 --staged | --range <revs...>" >&2
    exit 2
    ;;
esac

# Findings name the file and the rule, never the value.
content=$(patch | awk '
  function hit(rule) { print "  " file ": " rule }
  /^\+\+\+ / { file = substr($0, 7); key = 0; next }
  !/^\+/ { key = 0; next }
  /secret-gate:allow/ { next }
  {
    line = substr($0, 2)
    if (key && line ~ /^[A-Za-z0-9+\/=]{40,}/) hit("private key")
    key = line ~ /^-----BEGIN [A-Z ]*PRIVATE KEY-----$/
    if (line ~ /AKIA[0-9A-Z]{16}/ && line !~ /EXAMPLE/) hit("AWS access key")
    if (line ~ /gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{50}/) hit("GitHub token")
    if (line ~ /sk-ant-[A-Za-z0-9_-]{32}/) hit("Anthropic API key")
    if (line ~ /xox[baprs]-[0-9A-Za-z-]{24}/) hit("Slack token")
  }' | sort -u)

files=$(added | sort -u | grep -vE '(^|/)testdata/' |
  grep -E '\.(pem|key|p12|pfx|jks|keystore)$|(^|/)\.env$|(^|/)(token|tokens|credentials)\.(json|toml|ya?ml)$|(^|/)state\.json$' |
  sed 's/^/  /; s/$/: file that normally holds secrets/' || true)

if [[ -n "$content$files" ]]; then
  echo "secret-gate: refusing, possible secrets:" >&2
  printf '%s\n' "$content" "$files" | sed '/^$/d' >&2
  echo "Remove them (and rotate any real key). False positive: add secret-gate:allow to the line." >&2
  exit 1
fi
