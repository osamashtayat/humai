// Package ratelimit holds the per-client limits of plan §5.2: who the client is (ClientIP, from a trusted proxy only),
// a salted in-memory hash of that address (IPHasher), and a token bucket (Bucket).
//
// Client IPs are never stored or logged: callers keep only the IPHasher's hash, and the salt lives in RAM for the
// life of the process.
package ratelimit
