package repository

import (
	"context"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func (r *PostgresRepository) ApprovalSettings(ctx context.Context, userID, projectID string) (model.ApprovalSettings, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return model.ApprovalSettings{}, err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return model.ApprovalSettings{}, err
	}
	var settings model.ApprovalSettings
	err = tx.QueryRow(ctx, `SELECT id,version_approval_required,updated_at FROM projects WHERE id=$1`, projectID).
		Scan(&settings.ProjectID, &settings.VersionApprovalRequired, &settings.UpdatedAt)
	if err != nil {
		return model.ApprovalSettings{}, normalizeError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return model.ApprovalSettings{}, err
	}
	return settings, nil
}

func (r *PostgresRepository) UpdateApprovalSettings(ctx context.Context, userID, projectID string, required bool) (model.ApprovalSettings, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return model.ApprovalSettings{}, err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return model.ApprovalSettings{}, err
	}
	var settings model.ApprovalSettings
	err = tx.QueryRow(ctx, `UPDATE projects SET version_approval_required=$1,updated_at=now()
		WHERE id=$2 RETURNING id,version_approval_required,updated_at`, required, projectID).
		Scan(&settings.ProjectID, &settings.VersionApprovalRequired, &settings.UpdatedAt)
	if err != nil {
		return model.ApprovalSettings{}, normalizeError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return model.ApprovalSettings{}, normalizeError(err)
	}
	return settings, nil
}
