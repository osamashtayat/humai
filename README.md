# HUMAI (HumanOrAI)

A two-minute anonymous chat: guess whether your partner is a human or an AI.
Design and decisions: [docs/plan.md](docs/plan.md) (owner decisions D1–D12 in §8). ADRs: [docs/decisions/](docs/decisions/).

Status: **M0 (spikes) done**; findings in [ADR-0001](docs/decisions/0001-m0-findings.md), raw results in `results/`. The server itself starts at M1. Agents: read [AGENTS.md](AGENTS.md).

## M0 probes

Requires Go (latest stable). From `backend/`:

```bash
go test ./...
```

```bash
go run ./cmd/m0probe -fake -repeats 1
```

```bash
go run ./cmd/m0probe
```

- `m0probe` plays 12 scripted chats (`cmd/m0probe/scenarios.go`) against each candidate model in two output formats
  (`lines`, `tool`) and writes `results/m0-<time>.md` (summary) and `results/raw/…jsonl` (every call).
  Live runs need `ANTHROPIC_API_KEY` and `OPENROUTER_API_KEY`, in the environment or in a `.env` at the repo root
  (copy `.env.example`; `.env` is git-ignored). A full live run is about 300 calls and costs well under $1.
  `-include-glm` adds GLM 5.3 Flash at reasoning effort `low` (D4 reference). `-models haiku-5.5` runs one model.
- `wsprobe` measures WebSocket capacity with the same per-connection shape as the planned server:

```bash
go run ./cmd/wsprobe server -addr 127.0.0.1:9000
```

```bash
go run ./cmd/wsprobe client -n 12000 -rate 600 -msg-every 10s -hold 30s
```

  On one Mac, the client runs out of local ports (~16k) after a run or two: wait ~30 s between runs. Repeat on the
  target VPS (with Caddy and TLS in front) before launch.
