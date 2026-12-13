# ADR-0002: Prompt files live in `backend/prompts/` and are embedded

- **Status:** Accepted (BE-10)
- **Date:** 2026-12-13
- **Inputs:** docs/plan.md §4.3, backlog BE-10, AGENTS.md §2

## Context
The server must carry its prompts inside the binary (one static binary, plan §1.1). `go:embed` can only read files in
or below the directory of the package that embeds them, so it can't read the repo-root `prompts/` from
`backend/internal/...`. BE-10 asked to choose between moving the files under `backend/` and copying them there at
build time with `go generate`.

## Decision
Move them: `prompts/` → `backend/prompts/`, which is also the Go package that embeds and renders them
(`github.com/osamashtayat/humai/backend/prompts`). There is exactly one copy of every prompt.

- The live versions are constants in that package (`prompts.Partner` = `partner.v2`, `prompts.Persona` =
  `persona.v1`); analytics records `Partner.String()` as `prompt_version`.
- The rules are unchanged: a version that produced a recorded result or shipped is never edited; changes are a new
  `<name>.vN+1.md` file. Player text is never rendered into a prompt.
- `cmd/m0probe` now reads the same embedded files, so the probe and the server can't drift.
- A test renders every declared prompt, checks the static part is byte-identical across sessions and long enough to
  be cached (≥ 512 tokens), and `Render` fails on a missing or unused variable.

## Rejected
Copying with `go generate`: two copies of every prompt, a generate step to forget, and a drift check to keep both in
step. The only gain would be a shorter path for people editing prompts.

## Consequences
AGENTS.md, `/do-task` and the architecture reviewer now name `backend/prompts/<name>.vN.md`. ADR-0001 and the
`results/` files keep the old path because they record what was true when they were written.
