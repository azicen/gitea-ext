-- +goose Up
ALTER TABLE repo_configs ADD COLUMN require_ci INTEGER NOT NULL DEFAULT 0;
ALTER TABLE dispatch_runs ADD COLUMN gitea_username TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE dispatch_runs DROP COLUMN gitea_username;
ALTER TABLE repo_configs DROP COLUMN require_ci;
