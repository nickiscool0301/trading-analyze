-- +goose Up
ALTER TABLE issuer_identifiers DROP CONSTRAINT issuer_identifiers_kind_value_valid_from_key;
ALTER TABLE issuer_identifiers ADD CONSTRAINT issuer_identifiers_issuer_kind_value_valid_from_key UNIQUE (issuer_id, kind, value, valid_from);
CREATE UNIQUE INDEX issuer_identifiers_ticker_identity ON issuer_identifiers (kind, value, valid_from) WHERE kind = 'ticker';

-- +goose Down
DROP INDEX issuer_identifiers_ticker_identity;
ALTER TABLE issuer_identifiers DROP CONSTRAINT issuer_identifiers_issuer_kind_value_valid_from_key;
ALTER TABLE issuer_identifiers ADD CONSTRAINT issuer_identifiers_kind_value_valid_from_key UNIQUE (kind, value, valid_from);
