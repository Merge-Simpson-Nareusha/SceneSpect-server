-- +goose Up
ALTER TABLE project_versions
    ADD COLUMN analysis_result JSONB;

-- +goose Down
ALTER TABLE project_versions
    DROP COLUMN analysis_result;
