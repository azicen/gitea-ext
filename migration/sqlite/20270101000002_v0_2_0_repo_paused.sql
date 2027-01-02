-- +goose Up
ALTER TABLE repo_configs ADD COLUMN paused boolean NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE repo_configs DROP COLUMN paused;
