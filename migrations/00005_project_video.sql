-- +goose Up
ALTER TABLE projects ADD COLUMN video_url TEXT;

-- +goose Down
ALTER TABLE projects DROP COLUMN video_url;
