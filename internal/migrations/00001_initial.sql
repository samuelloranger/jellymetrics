-- +goose Up
-- +goose StatementBegin
CREATE TABLE app_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE users (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    is_hidden    INTEGER NOT NULL DEFAULT 0,
    last_seen_at TEXT NOT NULL
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE libraries (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    type           TEXT NOT NULL,
    last_synced_at TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE media_items (
    id                TEXT PRIMARY KEY,
    library_id        TEXT,
    type              TEXT NOT NULL,
    name              TEXT NOT NULL,
    series_id         TEXT,
    season_number     INTEGER,
    episode_number    INTEGER,
    runtime_ticks     INTEGER,
    container         TEXT,
    video_codec       TEXT,
    width             INTEGER,
    height            INTEGER,
    video_bitrate     INTEGER,
    audio_codecs_json TEXT NOT NULL DEFAULT '[]',
    size_bytes        INTEGER,
    path              TEXT,
    date_created      TEXT,
    first_seen_at     TEXT NOT NULL,
    last_seen_at      TEXT NOT NULL
);
-- +goose StatementEnd

CREATE INDEX idx_media_items_library_type ON media_items (library_id, type);
CREATE INDEX idx_media_items_codec_dims ON media_items (video_codec, width, height);
CREATE INDEX idx_media_items_type ON media_items (type);

-- +goose StatementBegin
CREATE TABLE media_item_genres (
    item_id TEXT NOT NULL,
    genre   TEXT NOT NULL,
    PRIMARY KEY (item_id, genre),
    FOREIGN KEY (item_id) REFERENCES media_items (id) ON DELETE CASCADE
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE activity_log_entries (
    source_entry_key  TEXT PRIMARY KEY,
    jellyfin_entry_id TEXT,
    type              TEXT NOT NULL,
    item_id           TEXT,
    user_id           TEXT,
    occurred_at       TEXT NOT NULL,
    imported_at       TEXT NOT NULL
);
-- +goose StatementEnd

CREATE INDEX idx_activity_entries_occurred_at ON activity_log_entries (occurred_at);
CREATE INDEX idx_activity_entries_user_time ON activity_log_entries (user_id, occurred_at);
CREATE INDEX idx_activity_entries_item_time ON activity_log_entries (item_id, occurred_at);

-- +goose StatementBegin
CREATE TABLE observed_sessions (
    id                  TEXT PRIMARY KEY,
    session_key         TEXT NOT NULL UNIQUE,
    user_id             TEXT NOT NULL,
    item_id             TEXT NOT NULL,
    started_at          TEXT NOT NULL,
    ended_at            TEXT,
    observed_seconds    INTEGER NOT NULL DEFAULT 0,
    last_position_ticks INTEGER,
    last_sample_at      TEXT,
    max_position_ticks  INTEGER NOT NULL DEFAULT 0,
    play_method         TEXT,
    device_name         TEXT,
    client_name         TEXT,
    is_active           INTEGER NOT NULL DEFAULT 1
);
-- +goose StatementEnd

CREATE INDEX idx_observed_sessions_user_time ON observed_sessions (user_id, started_at);
CREATE INDEX idx_observed_sessions_item_time ON observed_sessions (item_id, started_at);
CREATE INDEX idx_observed_sessions_active ON observed_sessions (is_active);

-- +goose StatementBegin
CREATE TABLE history_import_state (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    status          TEXT NOT NULL,
    cursor          TEXT,
    imported_count  INTEGER NOT NULL DEFAULT 0,
    oldest_entry_at TEXT,
    newest_entry_at TEXT,
    last_polled_at  TEXT,
    last_error      TEXT,
    updated_at      TEXT NOT NULL
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE history_gaps (
    id         INTEGER PRIMARY KEY,
    from_at    TEXT NOT NULL,
    to_at      TEXT NOT NULL,
    reason     TEXT NOT NULL,
    created_at TEXT NOT NULL
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE quality_findings (
    id           TEXT PRIMARY KEY,
    item_id      TEXT NOT NULL,
    rule_id      TEXT NOT NULL,
    rule_version TEXT NOT NULL,
    confidence   TEXT NOT NULL,
    score        INTEGER NOT NULL,
    reason       TEXT NOT NULL,
    facts_json   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
-- +goose StatementEnd

CREATE INDEX idx_quality_findings_rank ON quality_findings (score DESC, updated_at);

-- +goose StatementBegin
CREATE TABLE job_runs (
    id            TEXT PRIMARY KEY,
    job_type      TEXT NOT NULL,
    status        TEXT NOT NULL,
    started_at    TEXT NOT NULL,
    finished_at   TEXT,
    error         TEXT,
    metadata_json TEXT NOT NULL DEFAULT '{}'
);
-- +goose StatementEnd

CREATE INDEX idx_job_runs_type_started ON job_runs (job_type, started_at);

-- +goose StatementBegin
INSERT INTO history_import_state (id, status, imported_count, updated_at)
VALUES (1, 'not_started', 0, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
-- +goose StatementEnd

-- +goose Down
DROP INDEX IF EXISTS idx_job_runs_type_started;
DROP TABLE IF EXISTS job_runs;
DROP INDEX IF EXISTS idx_quality_findings_rank;
DROP TABLE IF EXISTS quality_findings;
DROP TABLE IF EXISTS history_gaps;
DROP TABLE IF EXISTS history_import_state;
DROP INDEX IF EXISTS idx_observed_sessions_active;
DROP INDEX IF EXISTS idx_observed_sessions_item_time;
DROP INDEX IF EXISTS idx_observed_sessions_user_time;
DROP TABLE IF EXISTS observed_sessions;
DROP INDEX IF EXISTS idx_activity_entries_item_time;
DROP INDEX IF EXISTS idx_activity_entries_user_time;
DROP INDEX IF EXISTS idx_activity_entries_occurred_at;
DROP TABLE IF EXISTS activity_log_entries;
DROP TABLE IF EXISTS media_item_genres;
DROP INDEX IF EXISTS idx_media_items_type;
DROP INDEX IF EXISTS idx_media_items_codec_dims;
DROP INDEX IF EXISTS idx_media_items_library_type;
DROP TABLE IF EXISTS media_items;
DROP TABLE IF EXISTS libraries;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS app_settings;
