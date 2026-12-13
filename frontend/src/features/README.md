# src/features

One folder per phase or feature (plan §1.3): `game/`, `landing/`, `searching/`, `chat/`, `vote/`, `reveal/`, `report/` (the report sheet, shared by chat, vote and reveal), `stats/`.
Each task creates its own folder. Another feature uses it only through its `index.ts`; `game/` is the one
exception (see [docs/architecture.md](../../../docs/architecture.md), Frontend).
