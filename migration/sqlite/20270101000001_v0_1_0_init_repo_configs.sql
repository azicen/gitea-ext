-- +goose Up
CREATE TABLE IF NOT EXISTS repo_configs (
    owner text NOT NULL,
    repo text NOT NULL,
    enabled numeric NOT NULL DEFAULT 0,
    enable_dag numeric NOT NULL DEFAULT 0,
    enable_rulings numeric NOT NULL DEFAULT 0,
    enable_dispatches numeric NOT NULL DEFAULT 0,
    enable_label_guard numeric NOT NULL DEFAULT 0,
    updated_at datetime
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_repo_configs_owner_repo ON repo_configs(owner, repo);

-- +goose Down
DROP INDEX IF EXISTS idx_repo_configs_owner_repo;
DROP TABLE IF EXISTS repo_configs;
