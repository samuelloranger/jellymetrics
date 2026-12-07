-- +goose Up
-- +goose StatementBegin
-- A paused player is still an open session: the sampler keeps sampling it so
-- watch time stays continuous across the pause. This flag lets the live panel
-- say "paused" instead of claiming someone is watching right now.
ALTER TABLE observed_sessions ADD COLUMN is_paused INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE observed_sessions DROP COLUMN is_paused;
-- +goose StatementEnd
