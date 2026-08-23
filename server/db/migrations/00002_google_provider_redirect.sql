-- +goose Up
ALTER TABLE oauth_states ADD COLUMN provider_redirect_uri TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE oauth_states DROP COLUMN provider_redirect_uri;
