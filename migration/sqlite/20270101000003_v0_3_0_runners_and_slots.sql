-- +goose Up
CREATE TABLE IF NOT EXISTS agent_runners (
    runner_id text PRIMARY KEY,
    capabilities_json text NOT NULL DEFAULT '[]',
    last_heartbeat_at datetime NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL
);
CREATE TABLE IF NOT EXISTS agent_slots (
    name text PRIMARY KEY,
    roles_json text NOT NULL DEFAULT '["executor"]',
    max_concurrency integer NOT NULL DEFAULT 1,
    enabled integer NOT NULL DEFAULT 1,
    default_model text NOT NULL DEFAULT '',
    default_effort text NOT NULL DEFAULT '',
    priority integer NOT NULL DEFAULT 0,
    updated_at datetime NOT NULL
);
ALTER TABLE dispatch_runs ADD COLUMN role text NOT NULL DEFAULT 'executor';
ALTER TABLE dispatch_runs ADD COLUMN effort text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN runner_id text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN branch text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN pr_url text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN stage text NOT NULL DEFAULT '';
ALTER TABLE dispatch_runs ADD COLUMN pr_number integer NOT NULL DEFAULT 0;
ALTER TABLE dispatch_runs ADD COLUMN lease_expires_at datetime;
CREATE INDEX IF NOT EXISTS idx_dispatch_runs_status_agent ON dispatch_runs(status, agent_name);

-- +goose Down
DROP INDEX IF EXISTS idx_dispatch_runs_status_agent;
DROP TABLE IF EXISTS agent_slots;
DROP TABLE IF EXISTS agent_runners;
ALTER TABLE dispatch_runs DROP COLUMN role;
ALTER TABLE dispatch_runs DROP COLUMN effort;
ALTER TABLE dispatch_runs DROP COLUMN runner_id;
ALTER TABLE dispatch_runs DROP COLUMN branch;
ALTER TABLE dispatch_runs DROP COLUMN pr_url;
ALTER TABLE dispatch_runs DROP COLUMN stage;
ALTER TABLE dispatch_runs DROP COLUMN pr_number;
ALTER TABLE dispatch_runs DROP COLUMN lease_expires_at;
