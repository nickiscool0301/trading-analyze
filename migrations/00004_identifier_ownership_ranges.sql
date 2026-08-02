-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE UNIQUE INDEX issuer_identifiers_ticker_owner ON issuer_identifiers (kind, value, valid_from) WHERE kind = 'ticker';
ALTER TABLE issuer_identifiers ADD CONSTRAINT issuer_identifiers_ticker_no_overlap
  EXCLUDE USING gist (kind WITH =, value WITH =, daterange(valid_from, COALESCE(valid_to + 1, 'infinity'::date), '[)') WITH &&)
  WHERE (kind = 'ticker');
ALTER TABLE issuer_identifiers ADD CONSTRAINT issuer_identifiers_venue_no_overlap
  EXCLUDE USING gist (issuer_id WITH =, kind WITH =, value WITH =, daterange(valid_from, COALESCE(valid_to + 1, 'infinity'::date), '[)') WITH &&)
  WHERE (kind = 'venue');

-- +goose Down
ALTER TABLE issuer_identifiers DROP CONSTRAINT issuer_identifiers_venue_no_overlap;
ALTER TABLE issuer_identifiers DROP CONSTRAINT issuer_identifiers_ticker_no_overlap;
DROP INDEX issuer_identifiers_ticker_owner;
