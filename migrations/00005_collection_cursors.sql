-- +goose Up
CREATE TABLE collection_cursors (
  source_id text NOT NULL REFERENCES sources(id),
  issuer_id uuid NOT NULL REFERENCES issuers(id),
  next_window_start date,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (source_id, issuer_id)
);

-- +goose Down
DROP TABLE collection_cursors;
