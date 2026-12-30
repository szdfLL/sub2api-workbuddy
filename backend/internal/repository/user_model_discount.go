package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *userRepository) GetModelDiscount(ctx context.Context, id int64) (*service.UserModelDiscount, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT policy FROM user_model_discounts WHERE user_id=$1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var raw []byte
	if err = rows.Scan(&raw); err != nil {
		return nil, err
	}
	var policy service.UserModelDiscount
	if err = json.Unmarshal(raw, &policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func (r *userRepository) SetModelDiscount(ctx context.Context, id int64, d *service.UserModelDiscount) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	result, err := r.sql.ExecContext(ctx, `INSERT INTO user_model_discounts(user_id,policy)
		SELECT id,$2::jsonb FROM users WHERE id=$1 AND deleted_at IS NULL
		ON CONFLICT(user_id) DO UPDATE SET policy=EXCLUDED.policy,updated_at=now()`, id, string(raw))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return service.ErrUserNotFound
	}
	return err
}
