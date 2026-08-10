-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
  duplicate_groups bigint;
  duplicate_reports text;
BEGIN
  SELECT count(*), coalesce(string_agg(format('%s:%s:%s', financial_report_id, revision_kind, coalesce(supersedes_revision_id::text, '')), ', ' ORDER BY financial_report_id), '')
    INTO duplicate_groups, duplicate_reports
  FROM (
    SELECT financial_report_id, revision_kind, supersedes_revision_id
    FROM report_revisions
    WHERE revision_kind = 'original'
    GROUP BY financial_report_id, revision_kind, supersedes_revision_id
    HAVING count(*) > 1
    UNION ALL
    SELECT financial_report_id, revision_kind, supersedes_revision_id
    FROM report_revisions
    WHERE revision_kind = 'correction' AND supersedes_revision_id IS NOT NULL
    GROUP BY financial_report_id, revision_kind, supersedes_revision_id
    HAVING count(*) > 1
  ) duplicate_groups_query;
  IF duplicate_groups > 0 THEN
    RAISE EXCEPTION USING
      MESSAGE = format('migration 00007 blocked: found %s duplicate revision groups', duplicate_groups),
      DETAIL = format('financial_report_id:revision_kind:supersedes_revision_id groups: %s', duplicate_reports),
      HINT = 'Remediate duplicate revisions and preserve publication/document chains, then rerun migrations.';
  END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX report_revision_original_identity ON report_revisions (financial_report_id) WHERE revision_kind = 'original';
CREATE UNIQUE INDEX report_revision_correction_identity ON report_revisions (financial_report_id, supersedes_revision_id) WHERE revision_kind = 'correction' AND supersedes_revision_id IS NOT NULL;

-- +goose Down
DROP INDEX report_revision_correction_identity;
DROP INDEX report_revision_original_identity;
