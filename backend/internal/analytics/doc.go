// Package analytics records anonymous round outcomes in SQLite and, from BE-15, answers the stats endpoint
// (plan §5.4; D1, D12).
//
// One row per player and round: no text, no IP or IP hash, no connection, round or player id, and the time only to the
// hour, so the two humans of one round can't be linked. Rooms hand finished outcomes to a Writer as values; Record
// never blocks, a full buffer drops the outcome and counts it, and the Writer batches inserts on its own goroutine
// through the single write connection of a WAL database. Reads use a separate pool.
package analytics
