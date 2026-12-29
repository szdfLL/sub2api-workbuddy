package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// SaveWorkBuddyState 只合并本次轮换的密钥及专用快照；编辑过身份的账号拒绝旧任务写回。
func (r *accountRepository) SaveWorkBuddyState(ctx context.Context, account *service.Account, state *service.WorkBuddySnapshot, tokens map[string]any) error {
	if len(tokens) == 0 {
		tokens = map[string]any{}
	}
	payload, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	snapshot, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	result, err := client.ExecContext(ctx, `
		UPDATE accounts SET credentials = credentials || $1::jsonb,
			extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('workbuddy_usage',$2::jsonb),
			updated_at = NOW()
		WHERE id=$3 AND deleted_at IS NULL AND platform='workbuddy' AND type='apikey'
			AND credentials->>'api_key'=$4
			AND COALESCE(credentials->>'refresh_token','')=$5
			AND COALESCE(credentials->>'account_mode','')=$6
			AND COALESCE(credentials->>'workbuddy_uid','')=$7
			AND COALESCE(credentials->>'workbuddy_enterprise_id','')=$8`,
		string(payload), string(snapshot), account.ID, account.GetCredential("api_key"), account.GetCredential("refresh_token"),
		account.GetCredential("account_mode"), account.GetCredential("workbuddy_uid"), account.GetCredential("workbuddy_enterprise_id"))
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return errors.New("WorkBuddy account identity changed")
	}
	if len(tokens) > 0 {
		if err := enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventAccountChanged, &account.ID, nil, nil); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(tokens) > 0 {
		r.syncSchedulerAccountSnapshotDetached(ctx, account.ID)
	}
	return nil
}
