-- +goose Up
-- 이전 컬럼은 역할로 자동 부여된 권한과 명시 권한을 구분할 수 없어 기록으로 보존합니다.
ALTER TABLE team_members ADD COLUMN project_creation_granted BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE team_members DROP COLUMN project_creation_granted;
