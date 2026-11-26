package repository

import (
	"context"
	"log"
	"time"
)

const (
	refreshHistoryRetention = 7 * 24 * time.Hour
	refreshCleanupInterval  = time.Minute
	refreshCleanupBatch     = 1000
)

func (r *PostgresAuthRepository) deleteExpiredRefreshTokens(ctx context.Context, before time.Time, limit int) (int64, error) {
	tag, err := r.Pool.Exec(ctx, `WITH expired AS (
		SELECT id FROM refresh_tokens WHERE expires_at<=$1
		ORDER BY expires_at,id LIMIT $2 FOR UPDATE SKIP LOCKED
	)
	DELETE FROM refresh_tokens USING expired WHERE refresh_tokens.id=expired.id`, before, limit)
	return tag.RowsAffected(), err
}

func (r *PostgresAuthRepository) RunRefreshCleanup(ctx context.Context) {
	ticker := time.NewTicker(refreshCleanupInterval)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, err := r.deleteExpiredRefreshTokens(cleanup, time.Now().Add(-refreshHistoryRetention), refreshCleanupBatch)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("auth: refresh token cleanup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
