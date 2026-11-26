-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE projects
    ADD COLUMN status VARCHAR(11) NOT NULL DEFAULT 'IN_PROGRESS'
    CONSTRAINT projects_status_check CHECK (status IN ('IN_PROGRESS', 'PAUSED', 'COMPLETED'));

-- +goose Down
ALTER TABLE projects DROP COLUMN status;
