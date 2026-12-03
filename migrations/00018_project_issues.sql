-- +goose Up
CREATE TABLE project_issues (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_id UUID NOT NULL,
    title VARCHAR(200) NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    description TEXT NOT NULL DEFAULT '' CHECK (char_length(description) <= 8000),
    status VARCHAR(10) NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'RESOLVED')),
    start_ms BIGINT CHECK (start_ms >= 0),
    end_ms BIGINT CHECK (end_ms >= 0),
    created_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    resolved_by UUID REFERENCES users(id) ON DELETE SET NULL,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (version_id) REFERENCES project_versions(id) ON DELETE CASCADE,
    CHECK ((start_ms IS NULL AND end_ms IS NULL) OR (start_ms IS NOT NULL AND (end_ms IS NULL OR end_ms >= start_ms)))
);
CREATE INDEX project_issues_project_version_idx
    ON project_issues(project_id, version_id, created_at DESC);
CREATE INDEX project_issues_version_status_idx
    ON project_issues(version_id, status);

CREATE TABLE project_issue_comments (
    id UUID PRIMARY KEY,
    issue_id UUID NOT NULL REFERENCES project_issues(id) ON DELETE CASCADE,
    body TEXT NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX project_issue_comments_issue_created_idx
    ON project_issue_comments(issue_id, created_at ASC);

-- +goose Down
DROP TABLE project_issue_comments;
DROP TABLE project_issues;
