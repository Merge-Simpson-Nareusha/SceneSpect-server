-- +goose Up
ALTER TABLE project_issues
    ADD COLUMN position_x DOUBLE PRECISION,
    ADD COLUMN position_y DOUBLE PRECISION,
    ADD CONSTRAINT project_issues_position_check CHECK (
        (position_x IS NULL AND position_y IS NULL)
        OR (position_x IS NOT NULL AND position_y IS NOT NULL
            AND position_x BETWEEN 0 AND 1 AND position_y BETWEEN 0 AND 1)
    );

-- +goose Down
ALTER TABLE project_issues
    DROP CONSTRAINT project_issues_position_check,
    DROP COLUMN position_y,
    DROP COLUMN position_x;
