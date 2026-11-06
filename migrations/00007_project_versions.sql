-- +goose Up
CREATE TABLE project_versions (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_number INTEGER NOT NULL CHECK (version_number > 0),
    file_name TEXT NOT NULL,
    video_url TEXT NOT NULL,
    is_current BOOLEAN NOT NULL DEFAULT false,
    analysis_status VARCHAR(20) NOT NULL DEFAULT 'NOT_CONFIGURED'
        CHECK (analysis_status IN ('NOT_CONFIGURED', 'QUEUED', 'RUNNING', 'COMPLETED', 'FAILED')),
    created_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, version_number)
);
CREATE UNIQUE INDEX project_versions_one_current_idx
    ON project_versions(project_id) WHERE is_current;
CREATE INDEX project_versions_project_created_idx
    ON project_versions(project_id, version_number DESC);

INSERT INTO project_versions (
    id, project_id, version_number, file_name, video_url, is_current, created_by, created_at, updated_at
)
SELECT
    gen_random_uuid(),
    id,
    1,
    COALESCE(NULLIF(regexp_replace(video_url, '^.*/', ''), ''), 'video.mp4'),
    video_url,
    true,
    created_by,
    created_at,
    updated_at
FROM projects
WHERE video_url IS NOT NULL AND video_url <> '';

-- +goose Down
DROP TABLE project_versions;
