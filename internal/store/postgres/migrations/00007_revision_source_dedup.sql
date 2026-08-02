-- +goose Up
CREATE UNIQUE INDEX report_revision_original_identity ON report_revisions (financial_report_id) WHERE revision_kind = 'original';
CREATE UNIQUE INDEX report_revision_correction_identity ON report_revisions (financial_report_id, supersedes_revision_id) WHERE revision_kind = 'correction' AND supersedes_revision_id IS NOT NULL;

-- +goose Down
DROP INDEX report_revision_correction_identity;
DROP INDEX report_revision_original_identity;
