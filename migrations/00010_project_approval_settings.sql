-- +goose Up
ALTER TABLE projects
    ADD COLUMN version_approval_required BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE projects
    DROP COLUMN version_approval_required;
