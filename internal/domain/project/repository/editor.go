package repository

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func requireProjectEditor(ctx context.Context, tx pgx.Tx, userID, projectID string) error {
	var role, accessLevel string
	err := tx.QueryRow(ctx, `SELECT tm.role,COALESCE(pp.access_level,'')
		FROM projects p JOIN team_members tm ON tm.team_id=p.team_id AND tm.user_id=$2
		LEFT JOIN project_permissions pp ON pp.project_id=p.id AND pp.user_id=$2
		WHERE p.id=$1 FOR UPDATE OF p,tm`, projectID, userID).Scan(&role, &accessLevel)
	if err != nil {
		return normalizeError(err)
	}
	if role != "LEADER" && role != "DEPUTY" && accessLevel != string(model.EditorAccess) {
		return model.ErrForbidden
	}
	return nil
}
