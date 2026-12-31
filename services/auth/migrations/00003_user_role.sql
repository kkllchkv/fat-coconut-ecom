-- +goose Up
ALTER TABLE users ADD COLUMN role text NOT NULL DEFAULT 'customer' CHECK (role IN ('customer', 'admin'));

-- +goose Down
ALTER TABLE users DROP COLUMN role;
