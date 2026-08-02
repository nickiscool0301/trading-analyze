-- +goose Up
ALTER TABLE sources ADD COLUMN ticker_hint text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sources DROP COLUMN ticker_hint;
