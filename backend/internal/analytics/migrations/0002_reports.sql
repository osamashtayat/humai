-- Reported conversations (D6, plan §5.5): one age-encrypted blob per report, deleted 14 days after created_at.
-- Nothing here links to round_outcomes, and nothing is readable without the private key, which is not on the server.
CREATE TABLE reports (
  id         INTEGER PRIMARY KEY,
  created_at INTEGER NOT NULL, -- unix seconds
  expires_at INTEGER NOT NULL, -- unix seconds
  ciphertext BLOB    NOT NULL
);
CREATE INDEX idx_reports_expires ON reports(expires_at);
