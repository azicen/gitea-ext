-- +goose Up
DROP TABLE IF EXISTS agent_slots;
CREATE TABLE agents (
 name text PRIMARY KEY,
 gitea_username text NOT NULL DEFAULT '',
 harness text NOT NULL,
 model text NOT NULL DEFAULT '',
 effort text NOT NULL DEFAULT '',
 roles_json text NOT NULL DEFAULT '["executor"]',
 tiers_json text NOT NULL DEFAULT '["simple","medium","hard"]',
 max_concurrency integer NOT NULL DEFAULT 1,
 priority integer NOT NULL DEFAULT 0,
 enabled boolean NOT NULL DEFAULT 1,
 created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);
ALTER TABLE agent_runners RENAME COLUMN capabilities_json TO harnesses_json;
ALTER TABLE dispatch_runs ADD COLUMN harness text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE dispatch_runs DROP COLUMN harness;
ALTER TABLE agent_runners RENAME COLUMN harnesses_json TO capabilities_json;
DROP TABLE agents;
