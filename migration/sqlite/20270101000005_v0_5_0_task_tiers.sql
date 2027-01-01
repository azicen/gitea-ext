-- +goose Up
ALTER TABLE agent_slots ADD COLUMN tiers_json text NOT NULL DEFAULT '["simple","medium","hard"]';
ALTER TABLE dispatch_runs ADD COLUMN tier text NOT NULL DEFAULT 'medium';

-- +goose Down
ALTER TABLE dispatch_runs DROP COLUMN tier;
ALTER TABLE agent_slots DROP COLUMN tiers_json;
