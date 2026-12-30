package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *contentModerationRepository) RiskRules(ctx context.Context, update *service.RiskRules) (service.RiskRules, error) {
	var rules service.RiskRules
	query := "SELECT enabled, days, max_kb, list_limit, description FROM risk_record_rules WHERE singleton"
	var args []any
	if update != nil {
		query = `UPDATE risk_record_rules SET enabled=$1, days=$2, max_kb=$3, list_limit=$4, description=$5
			WHERE singleton RETURNING enabled, days, max_kb, list_limit, description`
		args = []any{update.Enabled, update.Days, update.MaxKB, update.ListLimit, update.Description}
	}
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&rules.Enabled, &rules.Days, &rules.MaxKB, &rules.ListLimit, &rules.Description)
	return rules, err
}

func (r *contentModerationRepository) RiskCaptureLimit(ctx context.Context, id int64) (int, error) {
	var limit int
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT max_kb * 1024 FROM risk_record_rules
		WHERE enabled AND EXISTS (SELECT 1 FROM user_risk_flags WHERE user_id=$1)), 0)`, id).Scan(&limit)
	return limit, err
}

func (r *contentModerationRepository) RiskMarked(ctx context.Context, id int64) (bool, error) {
	var marked bool
	err := r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM user_risk_flags WHERE user_id=$1)", id).Scan(&marked)
	return marked, err
}

func (r *contentModerationRepository) SaveRiskRequest(ctx context.Context, id int64, model, prompt string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO user_risk_requests(user_id, model, prompt)
		SELECT user_id, left($2, 200), $3 FROM user_risk_flags CROSS JOIN risk_record_rules
		WHERE user_id=$1 AND enabled AND octet_length($3::text) <= max_kb * 1024`, id, model, prompt)
	return err
}

func (r *contentModerationRepository) ReviewUser(ctx context.Context, id int64, mark *bool) (*service.RiskReview, error) {
	if mark != nil {
		query := "DELETE FROM user_risk_flags WHERE user_id=$1"
		if *mark {
			query = "INSERT INTO user_risk_flags(user_id) VALUES($1) ON CONFLICT DO NOTHING"
		}
		if _, err := r.db.ExecContext(ctx, query, id); err != nil {
			return nil, err
		}
	}
	marked, err := r.RiskMarked(ctx, id)
	if err != nil {
		return nil, err
	}
	rules, err := r.RiskRules(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := &service.RiskReview{Rules: rules, Marked: marked, Requests: []service.RiskRequest{}}
	rows, err := r.db.QueryContext(ctx, `SELECT model, prompt, created_at FROM user_risk_requests
		WHERE user_id=$1 AND created_at > NOW()-$2::int * INTERVAL '24 hours' ORDER BY id DESC LIMIT $3`, id, rules.Days, rules.ListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row service.RiskRequest
		if err := rows.Scan(&row.Model, &row.Prompt, &row.CreatedAt); err != nil {
			return nil, err
		}
		out.Requests = append(out.Requests, row)
	}
	return out, rows.Err()
}

func (r *contentModerationRepository) ExpireRiskRequests(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_risk_requests USING risk_record_rules
		WHERE created_at <= NOW()-days * INTERVAL '24 hours'`)
	return err
}
