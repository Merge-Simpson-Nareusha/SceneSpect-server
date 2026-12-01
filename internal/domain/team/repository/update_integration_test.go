package repository

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/migrations"
)

func TestUpdateReturnsTeamMetadata(t *testing.T) {
	databaseURL := os.Getenv("SCENESPECT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SCENESPECT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if err := migrations.Up(ctx, databaseURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	leader, deputy := uuid.NewString(), uuid.NewString()
	for _, id := range []string{leader, deputy} {
		if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,username,nickname) VALUES($1,$2,$3,$3)`,
			id, id+"@example.test", id[:8]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, id); err != nil {
				t.Error(err)
			}
		})
	}

	repo := NewPostgresRepository(pool)
	created, err := repo.Create(ctx, leader, "leader", leader[:8], model.CreateTeam{Name: "Metadata " + leader[:8]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Delete(ctx, leader, created.ID); err != nil {
			t.Error(err)
		}
	})
	if _, err := pool.Exec(ctx, `INSERT INTO team_members(team_id,user_id,nickname,role) VALUES($1,$2,'deputy','DEPUTY')`,
		created.ID, deputy); err != nil {
		t.Fatal(err)
	}

	for _, actor := range []struct {
		id   string
		role model.Role
	}{{leader, model.LeaderRole}, {deputy, model.DeputyRole}} {
		t.Run(string(actor.role), func(t *testing.T) {
			updated, err := repo.Update(ctx, actor.id, created.ID, model.UpdateTeam{
				Name: created.Name, Description: string(actor.role),
			})
			if err != nil {
				t.Fatal(err)
			}
			if updated.Role != actor.role || updated.MemberCount != 2 || !updated.CreatedAt.Equal(created.CreatedAt) {
				t.Fatalf("역할=%q 인원=%d 생성일=%v", updated.Role, updated.MemberCount, updated.CreatedAt)
			}
			if updated.Description != string(actor.role) || updated.UpdatedAt.Before(created.UpdatedAt) {
				t.Fatalf("설명=%q 수정일=%v", updated.Description, updated.UpdatedAt)
			}
		})
	}
}
