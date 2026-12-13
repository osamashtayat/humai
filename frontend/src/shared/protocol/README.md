# src/shared/protocol

`types.ts` here is **generated** from `contracts/protocol.schema.json` by `npm run protocol:types`. Never edit it by
hand: change the schema (a backend task, see docs/backlog.md "Contract changes are backend work") and regenerate.
CI runs `npm run protocol:check` and fails when the file is stale.

Until BE-01 adds the schema there is no `types.ts`, and both commands print a notice and exit 0.
