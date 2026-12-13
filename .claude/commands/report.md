---
description: Write the AGENTS.md §4 end-of-task report for the current branch
argument-hint: "(optional) task ID"
---

# /report $ARGUMENTS

Write the end-of-task report that AGENTS.md §4 requires, for the work on the current branch. Base it on facts, not memory:

1. `git fetch origin main`, then `git diff --name-status origin/main...HEAD` and `git log --oneline origin/main..HEAD`.
2. The task ID is `$ARGUMENTS` or the `task/<ID>-…` part of the branch name; read its entry in `docs/backlog.md` to
   check the work against **Acceptance** and **Tests**.
3. The commands are the ones run in this session, with their real results. Don't re-run checks that passed and whose
   inputs haven't changed since; say when a check was not run.
4. Find the PR for the branch, if there is one (`gh pr view --json number,url`, or
   `gh api 'repos/{owner}/{repo}/pulls?head={owner}:<branch>'`), and its CI state.

Output exactly these sections, short and plain:

**Summary** — 2–4 sentences: what changed and why, and whether Acceptance is met. PR link.

**Files** — created / changed / deleted, one line each from the diff (`A` / `M` / `D`), grouped.

**Commands run** — each command with its result (pass/fail, counts, cost of any live model run).

**Decisions made that weren't specified** — each with the reason; mention any ADR added. "None" if none.

**Open questions / TODOs** — what the owner must decide or what's left, with issue links. "None" if none.

Never include player message text, secrets or `.env` contents in the report.
