-- +goose Up
UPDATE collection_runs r
SET universe_snapshot_id = (
  SELECT s.id FROM universe_snapshots s
  WHERE s.effective_from <= r.window_start
    AND (s.effective_to IS NULL OR s.effective_to >= r.window_start)
  ORDER BY s.effective_from DESC, s.id DESC
  LIMIT 1
)
WHERE r.universe_snapshot_id IS NULL;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM collection_runs WHERE universe_snapshot_id IS NULL) THEN
    RAISE EXCEPTION 'migration 00008 blocked: collection runs have no resolvable universe snapshot';
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE collection_runs ALTER COLUMN universe_snapshot_id SET NOT NULL;
ALTER TABLE stored_objects ADD COLUMN metadata jsonb NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE stored_objects DROP COLUMN metadata;
ALTER TABLE collection_runs ALTER COLUMN universe_snapshot_id DROP NOT NULL;
