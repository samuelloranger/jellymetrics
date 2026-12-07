-- +goose Up
-- +goose StatementBegin
-- Titles the household decided not to review. Exclusions are applied when the
-- shortlist is read, never written into quality_findings, so a rule change or
-- a restore always sees the full finding set again. A series exclusion covers
-- episodes that arrive later.
CREATE TABLE quality_exclusions (
    kind       TEXT NOT NULL CHECK (kind IN ('item', 'series')),
    target_id  TEXT NOT NULL,
    label      TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (kind, target_id)
);
-- +goose StatementEnd

CREATE INDEX idx_quality_exclusions_created ON quality_exclusions (created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_quality_exclusions_created;
DROP TABLE IF EXISTS quality_exclusions;
