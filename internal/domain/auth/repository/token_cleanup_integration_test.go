package repository

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRefreshCleanupOnlyRemovesHistoryPastRetention(t *testing.T) {
	ctx, repo, userID := sessionRepositoryFixture(t)
	now := time.Now()
	expiries := []time.Time{now.Add(-9 * 24 * time.Hour), now.Add(-8 * 24 * time.Hour), now.Add(-time.Hour), now.Add(time.Hour)}
	family := uuid.NewString()
	ids := make([]string, 0, len(expiries))
	for _, expires := range expiries {
		id := uuid.NewString()
		ids = append(ids, id)
		if _, err := repo.Pool.Exec(ctx, `INSERT INTO refresh_tokens(id,user_id,family_id,token_hash,expires_at)
			VALUES($1,$2,$3,$4,$5)`, id, userID, family, id, expires); err != nil {
			t.Fatal(err)
		}
	}
	before := now.Add(-refreshHistoryRetention)
	if n, err := repo.deleteExpiredRefreshTokens(ctx, before, 1); err != nil || n != 1 {
		t.Fatalf("first cleanup batch: n=%d err=%v", n, err)
	}
	if n, err := repo.deleteExpiredRefreshTokens(ctx, before, 20); err != nil || n != 1 {
		t.Fatalf("second cleanup batch: n=%d err=%v", n, err)
	}
	var keep, expired int
	err := repo.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE id=ANY($1::uuid[])),
		count(*) FILTER (WHERE id=ANY($2::uuid[])) FROM refresh_tokens WHERE user_id=$3`, ids[2:], ids[:2], userID).Scan(&keep, &expired)
	if err != nil || keep != 2 || expired != 0 {
		t.Fatalf("unexpected records: keep=%d expired=%d err=%v", keep, expired, err)
	}
}
