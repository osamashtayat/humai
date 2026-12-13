// Package protocol holds the Go side of the WebSocket contract in contracts/protocol.schema.json: one struct per
// event, strict Decode for client frames, Encode for server frames, the error codes and the GET /api/stats body.
//
// The schema is the source of truth. The contract test in this package fails when a Go type and the schema drift
// apart. Rules for changing the contract are in docs/protocol.md.
package protocol
