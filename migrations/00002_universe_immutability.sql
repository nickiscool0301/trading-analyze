-- +goose Up
ALTER TABLE universe_snapshots ADD COLUMN evidence_object_key text NOT NULL DEFAULT '';
ALTER TABLE collection_runs ADD COLUMN universe_snapshot_id uuid REFERENCES universe_snapshots(id);

CREATE OR REPLACE FUNCTION reject_used_universe_snapshot_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM collection_runs WHERE universe_snapshot_id = OLD.id) THEN
    RAISE EXCEPTION 'universe snapshot % is immutable after collection use', OLD.id USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER universe_snapshot_used_immutable BEFORE UPDATE OR DELETE ON universe_snapshots FOR EACH ROW EXECUTE FUNCTION reject_used_universe_snapshot_update();

-- +goose Down
DROP TRIGGER universe_snapshot_used_immutable ON universe_snapshots;
DROP FUNCTION reject_used_universe_snapshot_update();
ALTER TABLE collection_runs DROP COLUMN universe_snapshot_id;
ALTER TABLE universe_snapshots DROP COLUMN evidence_object_key;
