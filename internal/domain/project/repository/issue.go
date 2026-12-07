package repository

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

const issueColumns = `i.id,i.project_id,i.version_id,i.title,i.description,i.status,i.start_ms,i.end_ms,i.position_x,i.position_y,
	i.created_by,COALESCE(tm.nickname,u.nickname),i.resolved_by,i.resolved_at,
	(SELECT count(*) FROM project_issue_comments c WHERE c.issue_id=i.id),i.created_at,i.updated_at`

const issueFrom = ` FROM project_issues i
	JOIN projects p ON p.id=i.project_id
	JOIN users u ON u.id=i.created_by
	LEFT JOIN team_members tm ON tm.team_id=p.team_id AND tm.user_id=i.created_by`

func scanIssue(row pgx.Row) (model.Issue, error) {
	var x, y *float64
	var issue model.Issue
	err := row.Scan(&issue.ID, &issue.ProjectID, &issue.VersionID, &issue.Title, &issue.Description, &issue.Status,
		&issue.StartMS, &issue.EndMS, &x, &y, &issue.CreatedBy, &issue.AuthorNickname, &issue.ResolvedBy, &issue.ResolvedAt,
		&issue.CommentCount, &issue.CreatedAt, &issue.UpdatedAt)
	if x != nil && y != nil {
		issue.Position = &model.IssuePosition{X: *x, Y: *y}
	}
	return issue, normalizeError(err)
}

func issuePositionValues(position *model.IssuePosition) (x, y *float64) {
	if position == nil {
		return nil, nil
	}
	return &position.X, &position.Y
}

func (r *PostgresRepository) Issues(ctx context.Context, projectID string, query model.IssueQuery) ([]model.Issue, error) {
	var versionID, status *string
	if query.VersionID != "" {
		versionID = &query.VersionID
	}
	if query.Status != "" {
		value := string(query.Status)
		status = &value
	}
	rows, err := r.Pool.Query(ctx, `SELECT `+issueColumns+issueFrom+`
		WHERE i.project_id=$1 AND ($2::uuid IS NULL OR i.version_id=$2::uuid) AND ($3::text IS NULL OR i.status=$3::text)
		ORDER BY i.created_at DESC,i.id DESC`, projectID, versionID, status)
	if err != nil {
		return nil, normalizeError(err)
	}
	defer rows.Close()
	issues := make([]model.Issue, 0)
	for rows.Next() {
		issue, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		issues = append(issues, issue)
	}
	return issues, normalizeError(rows.Err())
}

func (r *PostgresRepository) Issue(ctx context.Context, projectID, issueID string) (model.Issue, error) {
	return scanIssue(r.Pool.QueryRow(ctx, `SELECT `+issueColumns+issueFrom+` WHERE i.project_id=$1 AND i.id=$2`, projectID, issueID))
}

func (r *PostgresRepository) CreateIssue(ctx context.Context, userID, projectID, versionID string, input model.CreateIssue) (model.Issue, error) {
	x, y := issuePositionValues(input.Position)
	var id string
	err := r.Pool.QueryRow(ctx, `INSERT INTO project_issues(id,project_id,version_id,title,description,start_ms,end_ms,created_by,position_x,position_y)
		SELECT gen_random_uuid(),v.project_id,v.id,$3::text,$4::text,$5::bigint,$6::bigint,$7::uuid,$8::double precision,$9::double precision
		FROM project_versions v WHERE v.project_id=$1 AND v.id=$2 RETURNING id`,
		projectID, versionID, input.Title, input.Description, input.StartMS, input.EndMS, userID, x, y).Scan(&id)
	if err != nil {
		return model.Issue{}, normalizeError(err)
	}
	return r.Issue(ctx, projectID, id)
}

func (r *PostgresRepository) UpdateIssue(ctx context.Context, userID, projectID, issueID string, change model.IssueChange) (model.Issue, error) {
	x, y := issuePositionValues(change.Position.Value)
	tag, err := r.Pool.Exec(ctx, `UPDATE project_issues SET
		title=$3,description=$4,status=$5::text,start_ms=$6,end_ms=$7,
			position_x=CASE WHEN $9::boolean THEN $10::double precision ELSE position_x END,
			position_y=CASE WHEN $9::boolean THEN $11::double precision ELSE position_y END,
		resolved_by=CASE WHEN $5::text='RESOLVED' THEN COALESCE(CASE WHEN status='RESOLVED' THEN resolved_by END,$8::uuid) ELSE NULL END,
		resolved_at=CASE WHEN $5::text='RESOLVED' THEN COALESCE(CASE WHEN status='RESOLVED' THEN resolved_at END,now()) ELSE NULL END,
		updated_at=now()
		WHERE project_id=$1 AND id=$2`,
		projectID, issueID, change.Title, change.Description, string(change.Status), change.StartMS, change.EndMS, userID, change.Position.Set, x, y)
	if err != nil {
		return model.Issue{}, normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.Issue{}, model.ErrNotFound
	}
	return r.Issue(ctx, projectID, issueID)
}

func (r *PostgresRepository) DeleteIssue(ctx context.Context, projectID, issueID string) error {
	tag, err := r.Pool.Exec(ctx, `DELETE FROM project_issues WHERE project_id=$1 AND id=$2`, projectID, issueID)
	if err != nil {
		return normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

const commentColumns = `c.id,c.issue_id,c.body,c.created_by,COALESCE(tm.nickname,u.nickname),c.created_at,c.updated_at`

const commentFrom = ` FROM project_issue_comments c
	JOIN project_issues i ON i.id=c.issue_id
	JOIN projects p ON p.id=i.project_id
	JOIN users u ON u.id=c.created_by
	LEFT JOIN team_members tm ON tm.team_id=p.team_id AND tm.user_id=c.created_by`

func scanComment(row pgx.Row) (model.IssueComment, error) {
	var comment model.IssueComment
	err := row.Scan(&comment.ID, &comment.IssueID, &comment.Body, &comment.CreatedBy, &comment.AuthorNickname, &comment.CreatedAt, &comment.UpdatedAt)
	return comment, normalizeError(err)
}

func (r *PostgresRepository) IssueComments(ctx context.Context, projectID, issueID string) ([]model.IssueComment, error) {
	rows, err := r.Pool.Query(ctx, `SELECT `+commentColumns+commentFrom+`
		WHERE i.project_id=$1 AND c.issue_id=$2 ORDER BY c.created_at ASC,c.id ASC`, projectID, issueID)
	if err != nil {
		return nil, normalizeError(err)
	}
	defer rows.Close()
	comments := make([]model.IssueComment, 0)
	for rows.Next() {
		comment, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		comments = append(comments, comment)
	}
	return comments, normalizeError(rows.Err())
}

func (r *PostgresRepository) IssueComment(ctx context.Context, projectID, issueID, commentID string) (model.IssueComment, error) {
	return scanComment(r.Pool.QueryRow(ctx, `SELECT `+commentColumns+commentFrom+`
		WHERE i.project_id=$1 AND c.issue_id=$2 AND c.id=$3`, projectID, issueID, commentID))
}

func (r *PostgresRepository) CreateIssueComment(ctx context.Context, userID, projectID, issueID, body string) (model.IssueComment, error) {
	var id string
	err := r.Pool.QueryRow(ctx, `INSERT INTO project_issue_comments(id,issue_id,body,created_by)
		SELECT gen_random_uuid(),i.id,$3::text,$4::uuid FROM project_issues i WHERE i.project_id=$1 AND i.id=$2 RETURNING id`,
		projectID, issueID, body, userID).Scan(&id)
	if err != nil {
		return model.IssueComment{}, normalizeError(err)
	}
	return r.IssueComment(ctx, projectID, issueID, id)
}

func (r *PostgresRepository) UpdateIssueComment(ctx context.Context, projectID, issueID, commentID, body string) (model.IssueComment, error) {
	tag, err := r.Pool.Exec(ctx, `UPDATE project_issue_comments c SET body=$4,updated_at=now()
		FROM project_issues i WHERE i.id=c.issue_id AND i.project_id=$1 AND c.issue_id=$2 AND c.id=$3`, projectID, issueID, commentID, body)
	if err != nil {
		return model.IssueComment{}, normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.IssueComment{}, model.ErrNotFound
	}
	return r.IssueComment(ctx, projectID, issueID, commentID)
}

func (r *PostgresRepository) DeleteIssueComment(ctx context.Context, projectID, issueID, commentID string) error {
	tag, err := r.Pool.Exec(ctx, `DELETE FROM project_issue_comments c USING project_issues i
		WHERE i.id=c.issue_id AND i.project_id=$1 AND c.issue_id=$2 AND c.id=$3`, projectID, issueID, commentID)
	if err != nil {
		return normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}
