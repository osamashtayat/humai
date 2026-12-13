// Package protocol holds the HUMAI wire types and the only code that turns frames into events and back.
//
// contracts/protocol.schema.json is the single source of truth. Every event there has one Go type here, and the
// contract test checks both directions. Decode is strict: unknown types, unknown or mis-cased fields, wrong value
// types, trailing data and oversize text are rejected with a typed *Error that carries an ErrorCode.
//
// Errors never include player text, so they are safe to log.
package protocol
