-- +goose Up
CREATE TABLE media_video_uploads (
    id UUID PRIMARY KEY,
    owner_id UUID NOT NULL,
    bytes BIGINT NOT NULL CHECK (bytes > 0),
    completed BOOLEAN NOT NULL DEFAULT false,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_media_video_uploads_owner ON media_video_uploads(owner_id);
CREATE INDEX idx_media_video_uploads_pending ON media_video_uploads(id) INCLUDE (bytes) WHERE NOT completed;
CREATE INDEX idx_media_video_uploads_expiry ON media_video_uploads(expires_at);
CREATE INDEX idx_projects_video_url ON projects(video_url) WHERE video_url IS NOT NULL;
CREATE INDEX idx_project_versions_video_url ON project_versions(video_url);

-- +goose Down
DROP INDEX idx_project_versions_video_url;
DROP INDEX idx_projects_video_url;
DROP TABLE media_video_uploads;
