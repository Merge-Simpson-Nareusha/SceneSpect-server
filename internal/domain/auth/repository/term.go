package repository

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
)

// # 약관 목록 조회 기능
func (r *PostgresAuthRepository) Terms(ctx context.Context) ([]model.Term, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id,code,version,title,content,required FROM terms WHERE active ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var terms []model.Term
	for rows.Next() {
		var term model.Term
		if err := rows.Scan(&term.ID, &term.Code, &term.Version, &term.Title, &term.Content, &term.Required); err != nil {
			return nil, err
		}
		terms = append(terms, term)
	}
	return terms, rows.Err()
}

// termRequirements는 동의 검증에 필요한 id·required만 조회합니다.
// 약관 본문(content)은 길 수 있으므로 가입 처리마다 전송·할당하지 않습니다.
func (r *PostgresAuthRepository) termRequirements(ctx context.Context) ([]model.Term, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id,required FROM terms WHERE active ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var terms []model.Term
	for rows.Next() {
		var term model.Term
		if err := rows.Scan(&term.ID, &term.Required); err != nil {
			return nil, err
		}
		terms = append(terms, term)
	}
	return terms, rows.Err()
}

// insertUserTerms는 약관 수만큼 INSERT를 반복하지 않고 배열로 한 번에 저장합니다.
func insertUserTerms(ctx context.Context, tx pgx.Tx, userID string, terms []model.Term, accepted map[string]bool) error {
	if len(terms) == 0 {
		return nil
	}
	termIDs := make([]string, len(terms))
	acceptedValues := make([]bool, len(terms))
	for index, term := range terms {
		termIDs[index] = term.ID
		acceptedValues[index] = accepted[term.ID]
	}
	_, err := tx.Exec(ctx, `INSERT INTO user_terms(user_id,term_id,accepted)
		SELECT $1,t.term_id,t.accepted FROM unnest($2::uuid[],$3::bool[]) AS t(term_id,accepted)`, userID, termIDs, acceptedValues)
	return err
}
