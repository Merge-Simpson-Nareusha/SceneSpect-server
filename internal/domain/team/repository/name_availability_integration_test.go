package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/service"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/migrations"
)

func TestNameAvailabilityWithOptionalTeamID(t *testing.T) {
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

	leader := uuid.NewString()
	nickname := leader[:8]
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,username,nickname) VALUES($1,$2,$3,$3)`,
		leader, leader+"@example.test", nickname); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, leader); err != nil {
			t.Error(err)
		}
	})
	repo := NewPostgresRepository(pool)
	team, err := repo.Create(ctx, leader, nickname, nickname, model.CreateTeam{Name: "Available " + nickname})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Delete(ctx, leader, team.ID); err != nil {
			t.Error(err)
		}
	})

	teams := service.NewTeamService(repo, nil, nil)
	for _, test := range []struct {
		label     string
		name      string
		exclude   string
		available bool
		wantErr   error
	}{
		{label: "새 이름", name: team.Name + " 2", available: true},
		{label: "대소문자 중복", name: strings.ToUpper(team.Name)},
		{label: "현재 팀 제외", name: team.Name, exclude: strings.ToUpper(team.ID), available: true},
		{label: "다른 팀 제외", name: team.Name, exclude: uuid.NewString()},
		{label: "잘못된 팀 ID", name: team.Name, exclude: "invalid", wantErr: model.ErrInvalid},
	} {
		t.Run(test.label, func(t *testing.T) {
			available, err := teams.NameAvailable(ctx, test.name, test.exclude)
			if available != test.available || !errors.Is(err, test.wantErr) {
				t.Fatalf("사용 가능=%v, 오류=%v, 기대값=%v/%v", available, err, test.available, test.wantErr)
			}
		})
	}
}
