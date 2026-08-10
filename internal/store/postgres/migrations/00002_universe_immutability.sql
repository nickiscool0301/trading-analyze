-- +goose Up
ALTER TABLE universe_snapshots ADD COLUMN evidence_object_key text;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM universe_snapshots WHERE evidence_object_key IS NULL OR btrim(evidence_object_key) = '') THEN
    RAISE EXCEPTION 'universe_snapshots.evidence_object_key requires an explicit backfill before migration can continue';
  END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE universe_snapshots ALTER COLUMN evidence_object_key SET NOT NULL;
ALTER TABLE collection_runs ADD COLUMN universe_snapshot_id uuid REFERENCES universe_snapshots(id);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reject_used_universe_snapshot_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM collection_runs WHERE universe_snapshot_id = OLD.id) THEN
    RAISE EXCEPTION 'universe snapshot % is immutable after collection use', OLD.id USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER universe_snapshot_used_immutable BEFORE UPDATE OR DELETE ON universe_snapshots FOR EACH ROW EXECUTE FUNCTION reject_used_universe_snapshot_update();

-- +goose Down
DROP TRIGGER universe_snapshot_used_immutable ON universe_snapshots;
DROP FUNCTION reject_used_universe_snapshot_update();
ALTER TABLE collection_runs DROP COLUMN universe_snapshot_id;
ALTER TABLE universe_snapshots DROP COLUMN evidence_object_key;
