-- Anonymous round outcomes, one row per player (plan §5.4). No text, IP, id or round link: never add one.
CREATE TABLE round_outcomes (
  id              INTEGER PRIMARY KEY,
  created_hour    TEXT    NOT NULL,
  partner_type    TEXT    NOT NULL CHECK (partner_type IN ('human','ai')),
  intended_target TEXT    NOT NULL CHECK (intended_target IN ('human','ai')),
  fell_back       INTEGER NOT NULL CHECK (fell_back IN (0,1)),
  wait_ms         INTEGER NOT NULL,
  model_id        TEXT,
  failover_count  INTEGER NOT NULL DEFAULT 0,
  prompt_version  TEXT,
  persona_vibe    TEXT,
  bot_opened      INTEGER CHECK (bot_opened IN (0,1)),
  player_guess    TEXT    CHECK (player_guess IN ('human','ai')),
  is_correct      INTEGER CHECK (is_correct IN (0,1)),
  end_reason      TEXT    NOT NULL CHECK (end_reason IN ('timeout','early_guess','partner_left','abandoned')),
  duration_sec    INTEGER NOT NULL,
  message_count   INTEGER NOT NULL,
  player_messages INTEGER NOT NULL
);
CREATE INDEX idx_outcomes_hour  ON round_outcomes(created_hour);
CREATE INDEX idx_outcomes_model ON round_outcomes(model_id, prompt_version);
