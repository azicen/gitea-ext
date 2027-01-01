-- +goose Up
ALTER TABLE agent_slots ADD COLUMN gitea_username text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agent_slots DROP COLUMN gitea_username;
