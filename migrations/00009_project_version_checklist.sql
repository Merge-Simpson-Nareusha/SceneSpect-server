-- +goose Up
ALTER TABLE project_versions
    ADD COLUMN checklist JSONB NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(checklist) = 'array');

-- +goose Down
ALTER TABLE project_versions
    DROP COLUMN checklist;
