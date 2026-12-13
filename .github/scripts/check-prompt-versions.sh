#!/usr/bin/env bash
# prompt-version (docs/architecture.md): a prompts/<name>.vN.md that is already on the base branch is never changed,
# renamed or deleted. A change to a prompt is a new vN+1 file (AGENTS.md §2).
#
# Usage: .github/scripts/check-prompt-versions.sh [base]   (default base: origin/main)
# Compares the merge base of base and HEAD with HEAD, so only this branch's own changes count.
set -euo pipefail

base="${1:-origin/main}"
from="$(git merge-base "$base" HEAD)"

bad=0
while IFS=$'\t' read -r status path; do
  [[ -z "${status:-}" ]] && continue
  case "$status" in
    A) ;; # a new version is how prompts change
    *)
      echo "::error file=${path}::prompt-version: ${path} is a shipped prompt version (status ${status}). Leave it as it is and add the next version (for example partner.v3.md) instead. See docs/architecture.md#prompts."
      bad=1
      ;;
  esac
done < <(git diff --name-status --no-renames "$from" HEAD -- 'prompts/*.v[0-9]*.md')

if [[ "$bad" -eq 0 ]]; then
  echo "prompt-version: no shipped prompt version changed"
fi
exit "$bad"
