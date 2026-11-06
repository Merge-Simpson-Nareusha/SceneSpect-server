package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func (r *PostgresRepository) Analysis(ctx context.Context, projectID, versionID string) (json.RawMessage, error) {
	var raw []byte
	err := r.Pool.QueryRow(ctx, `SELECT analysis_result FROM project_versions WHERE project_id=$1 AND id=$2`, projectID, versionID).Scan(&raw)
	if err != nil {
		return nil, normalizeError(err)
	}
	if len(raw) == 0 {
		return nil, model.ErrNotFound
	}
	return json.RawMessage(raw), nil
}

func (r *PostgresRepository) SaveAnalysis(ctx context.Context, userID, projectID, versionID string, analysis json.RawMessage) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE project_versions SET analysis_result=$1::jsonb,analysis_status='COMPLETED',updated_at=now()
		WHERE project_id=$2 AND id=$3`, string(analysis), projectID, versionID)
	if err != nil {
		return normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return normalizeError(tx.Commit(ctx))
}

func (r *PostgresRepository) ReviewAnalysisEvent(ctx context.Context, userID, projectID, versionID, eventID, status string) (json.RawMessage, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return nil, err
	}
	var raw []byte
	err = tx.QueryRow(ctx, `WITH target AS (
			SELECT event.ordinality-1 AS event_index
			FROM project_versions pv
			CROSS JOIN LATERAL jsonb_array_elements(pv.analysis_result->'events') WITH ORDINALITY AS event(value, ordinality)
			WHERE pv.project_id=$1 AND pv.id=$2 AND event.value->>'event_id'=$3
		)
		UPDATE project_versions pv
		SET analysis_result=jsonb_set(pv.analysis_result,
			ARRAY['events',(SELECT event_index::text FROM target),'review_status'],to_jsonb($4::text),true),
			updated_at=now()
		WHERE pv.project_id=$1 AND pv.id=$2 AND EXISTS (SELECT 1 FROM target)
		RETURNING pv.analysis_result`, projectID, versionID, eventID, status).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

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
