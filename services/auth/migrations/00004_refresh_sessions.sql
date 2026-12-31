-- +goose Up
-- Один вход это одна сессия. В ней недолго живут два токена: новый и только что заменённый.
ALTER TABLE refresh_tokens ADD COLUMN session_id uuid NOT NULL DEFAULT gen_random_uuid();
CREATE INDEX refresh_tokens_session_id_idx ON refresh_tokens (session_id);

-- +goose Down
ALTER TABLE refresh_tokens DROP COLUMN session_id;
