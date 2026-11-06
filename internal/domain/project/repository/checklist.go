package repository

import (
	"context"
	"encoding/json"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func (r *PostgresRepository) Checklist(ctx context.Context, projectID, versionID string) ([]model.ChecklistItem, error) {
	var raw []byte
	err := r.Pool.QueryRow(ctx, `SELECT checklist FROM project_versions WHERE project_id=$1 AND id=$2`, projectID, versionID).Scan(&raw)
	if err != nil {
		return nil, normalizeError(err)
	}
	items := make([]model.ChecklistItem, 0)
	if err = json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *PostgresRepository) SaveChecklist(ctx context.Context, userID, projectID, versionID string, items []model.ChecklistItem) error {
	raw, err := json.Marshal(items)
	if err != nil {
		return err
	}
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE project_versions SET checklist=$1::jsonb,updated_at=now()
		WHERE project_id=$2 AND id=$3`, string(raw), projectID, versionID)
	if err != nil {
		return normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return normalizeError(tx.Commit(ctx))
}
