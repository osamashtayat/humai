---
description: Do one backlog task end to end (branch, work, checks, review, PR) following AGENTS.md §3
argument-hint: "<task ID, e.g. BE-02> (empty = pick the next free task in a lane)"
---

# /do-task $ARGUMENTS

You are doing **one** task from `docs/backlog.md`, from a fresh session, as one pull request the owner reviews and merges.
Everything you need is in the repository; don't rely on earlier conversations. Follow the steps in order.

## 1. Read the rules

1. Read `AGENTS.md` in full (commands, rules, process, end-of-task report).
2. Read `docs/architecture.md` (package map, import table, named rules) before editing code.
3. Read `docs/backlog.md` → **How to use**, **Definition of Done**, **Lanes and order**, and the full entry for the task.
4. Read `docs/plan.md` once (if not read in this session), then re-read the sections the task names, owner decisions
   D1–D12 (plan §8), and every ADR in `docs/decisions/`. Where they disagree: ADR-0001 and D1–D12 win, then the backlog,
   then the plan.

## 2. Pick and check the task

- Task ID: `$ARGUMENTS`. If empty, pick the lowest-numbered task in your lane whose **Deps are all `Done`** (lane order in
  the backlog); `P-` tasks need the owner, so never pick one.
- Check that nobody has taken it:
  - `git fetch origin main` then `git ls-remote origin 'refs/heads/task/<ID>-*'` must print nothing;
  - no open PR titled `[<ID>]`: `gh pr list --state open --search "[<ID>] in:title"`
    (where `gh pr` is unavailable: `gh api 'repos/{owner}/{repo}/pulls?state=open' --jq '.[].title'`).
- If a dep isn't `Done` or the task is taken, **stop** and say so, with what you found. Don't start a different task
  unless the argument was empty.

## 3. Branch

`git switch -c task/<ID>-<short-name> origin/main` (lowercase, hyphens). Never commit to `main`.

## 4. Do the work

- Stay inside the task's **Scope** and **Modules**. Things outside it (bugs, missing decisions, contract changes a frontend
  task needs) become GitHub issues that you link from the PR, not extra changes.
- Contract changes are backend work: `contracts/protocol.schema.json` changes land with their Go types and contract test.
- Meet the **Acceptance** line and write at least the **Tests** the entry lists.
- Rules that are easy to break (AGENTS.md §2, plan §1.2): explicit wiring in `main.go`; consumer-defined small interfaces;
  `context.Context` everywhere; errors as values wrapped with `%w`; `log/slog`; one owning goroutine per piece of state;
  **never log or store player message text**; prompts are new `backend/prompts/<name>.vN.md` files, never edits; secrets only in
  `.env` (never read it; `.env.example` lists the keys); state the rough cost **before** any live model run.
- Update the docs the task changes (plan, `docs/protocol.md`, ADRs) in the same branch. A decision that wasn't specified
  and matters later gets an ADR in `docs/decisions/` (next number).

## 5. Check

Run the AGENTS.md §1 checks from `backend/` and fix until all pass:

```bash
gofmt -l .        # prints nothing
go vet ./...
go run ./cmd/archcheck   # architecture rules (docs/architecture.md); also part of go test
go test -race ./...
go run ./cmd/m0probe -fake -repeats 1 -workers 8 -root ..
```

Once `frontend/` exists, also from `frontend/`: `npm run typecheck && npm run lint && npm run test && npm run build`.
Never run a live model probe without saying the cost first and getting the owner's go-ahead.

## 6. Review

Run the `architecture-reviewer` agent on the branch (`git diff origin/main...HEAD`). Fix every **blocker**; fix or
justify each **should-fix** in the PR body.

## 7. Commit, push, open the PR

1. Commit with a message starting `[<ID>]`. Push: `git push -u origin task/<ID>-<short-name>`.
2. Open the PR **only now** that the work is pushed. Title `[<ID>] <what>`. The body says the problem and how it was
   solved (not a list of changed files), links any issues, and has **no tool-generated footer**.
3. With the PR number known, set the task's status line in `docs/backlog.md` to `` `Done (PR #n)` ``, commit
   (`[<ID>] Backlog status`) and push to the same branch. If you had to stop on a blocker instead, open an issue and set
   `` `Blocked (#n)` ``.
4. Check that CI is green on the PR; fix failures on the same branch. **Never merge**, never force-push `main`.

## 8. Report

End your reply with the AGENTS.md §4 report (run `/report`): Summary · Files created / changed / deleted · Commands run
with results · Decisions made that weren't specified · Open questions / TODOs. Include the PR link.
