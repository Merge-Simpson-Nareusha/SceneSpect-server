package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
)

type reorderRepository struct {
	Repository
	calls   int
	userID  string
	teamIDs []string
}

func (r *reorderRepository) Reorder(_ context.Context, userID string, teamIDs []string) error {
	r.calls++
	r.userID = userID
	r.teamIDs = teamIDs
	return nil
}

func TestReorderNormalizesTeamIDsBeforeSaving(t *testing.T) {
	const first = "8c6c1c4a-80af-4c1e-9433-f939b88b3c00"
	const second = "8c6c1c4a-80af-4c1e-9433-f939b88b3c01"

	for _, test := range []struct {
		name string
		ids  []string
		want []string
	}{
		{name: "입력 순서 유지", ids: []string{second, strings.ToUpper(first)}, want: []string{second, first}},
		{name: "잘못된 UUID", ids: []string{first, "invalid"}},
		{name: "하이픈 없는 UUID", ids: []string{strings.ReplaceAll(first, "-", "")}},
		{name: "대소문자만 다른 중복", ids: []string{first, strings.ToUpper(first)}},
		{name: "빈 목록"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &reorderRepository{}
			teams := NewTeamService(repo, nil, nil)
			err := teams.Reorder(context.Background(), "owner", test.ids)
			if test.want == nil {
				if !errors.Is(err, model.ErrInvalid) || repo.calls != 0 {
					t.Fatalf("오류=%v 저장 호출=%d", err, repo.calls)
				}
				return
			}
			if err != nil || repo.calls != 1 || repo.userID != "owner" || !slices.Equal(repo.teamIDs, test.want) {
				t.Fatalf("오류=%v 저장 호출=%d 사용자=%q 순서=%v", err, repo.calls, repo.userID, repo.teamIDs)
			}
		})
	}
}
