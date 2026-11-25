-- +goose Up
CREATE TABLE media_image_uploads (
    filename TEXT PRIMARY KEY CHECK (filename ~ '^[0-9a-f-]{36}\.(jpg|png)$'),
    owner_id UUID NOT NULL,
    bytes BIGINT NOT NULL CHECK (bytes > 0),
    reservation_expires_at TIMESTAMPTZ
);
CREATE INDEX idx_media_image_uploads_owner ON media_image_uploads(owner_id);
CREATE INDEX idx_media_image_uploads_pending ON media_image_uploads(reservation_expires_at)
    INCLUDE (bytes) WHERE reservation_expires_at IS NOT NULL;

-- +goose Down
DROP TABLE media_image_uploads;
