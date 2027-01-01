-- +goose Up
ALTER TABLE repo_configs ADD COLUMN auto_merge boolean NOT NULL DEFAULT 1;
ALTER TABLE repo_configs ADD COLUMN max_rework_rounds integer NOT NULL DEFAULT 3;
ALTER TABLE repo_configs ADD COLUMN merge_style text NOT NULL DEFAULT 'squash';
ALTER TABLE dispatch_runs ADD COLUMN rework_round integer NOT NULL DEFAULT 0;
ALTER TABLE dispatch_runs ADD COLUMN preferred_agent text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN exclude_agent text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN review_verdict text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN merge_sha text NOT NULL DEFAULT '';
ALTER TABLE rulings ADD COLUMN override_tier text NOT NULL DEFAULT '';
ALTER TABLE rulings ADD COLUMN override_agent text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE rulings DROP COLUMN override_agent;
ALTER TABLE rulings DROP COLUMN override_tier;
ALTER TABLE dispatch_runs DROP COLUMN merge_sha;
ALTER TABLE dispatch_runs DROP COLUMN review_verdict;
ALTER TABLE dispatch_runs DROP COLUMN exclude_agent;
ALTER TABLE dispatch_runs DROP COLUMN preferred_agent;
ALTER TABLE dispatch_runs DROP COLUMN rework_round;
ALTER TABLE repo_configs DROP COLUMN merge_style;
ALTER TABLE repo_configs DROP COLUMN max_rework_rounds;
ALTER TABLE repo_configs DROP COLUMN auto_merge;
