-- +goose Up
-- +goose StatementBegin
-- One row per observation tick that actually earned watch time. Sessions carry
-- a running total; the delta between two ticks is what this table records, so a
-- range total is a plain SUM over sample timestamps and never needs to apportion
-- a session total across a range boundary.
CREATE TABLE observed_samples (
    id               TEXT PRIMARY KEY,
    session_key      TEXT NOT NULL,
    user_id          TEXT NOT NULL,
    item_id          TEXT NOT NULL,
    sample_at        TEXT NOT NULL,
    credited_seconds INTEGER NOT NULL,
    play_method      TEXT,
    created_at       TEXT NOT NULL
);
-- +goose StatementEnd

CREATE INDEX idx_observed_samples_sample_at ON observed_samples (sample_at);
CREATE INDEX idx_observed_samples_user_time ON observed_samples (user_id, sample_at);
CREATE INDEX idx_observed_samples_session ON observed_samples (session_key);

-- +goose Down
DROP INDEX IF EXISTS idx_observed_samples_session;
DROP INDEX IF EXISTS idx_observed_samples_user_time;
DROP INDEX IF EXISTS idx_observed_samples_sample_at;
DROP TABLE IF EXISTS observed_samples;
