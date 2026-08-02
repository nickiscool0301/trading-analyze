-- +goose Up
ALTER TABLE issuer_identifiers DROP CONSTRAINT issuer_identifiers_kind_value_valid_from_key;
ALTER TABLE issuer_identifiers ADD CONSTRAINT issuer_identifiers_issuer_kind_value_valid_from_key UNIQUE (issuer_id, kind, value, valid_from);

-- +goose Down
ALTER TABLE issuer_identifiers DROP CONSTRAINT issuer_identifiers_issuer_kind_value_valid_from_key;
ALTER TABLE issuer_identifiers ADD CONSTRAINT issuer_identifiers_kind_value_valid_from_key UNIQUE (kind, value, valid_from);
