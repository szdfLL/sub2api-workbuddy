package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) WorkBuddyPoints(ctx context.Context, owner int64) (int64, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT COALESCE(SUM(points),0) FROM workbuddy_contributions WHERE user_id=$1`, owner)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, sql.ErrNoRows
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

func (r *accountRepository) RecordWorkBuddyContribution(ctx context.Context, owner int64, a *service.Account) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	region, uid := a.GetCredential("account_mode"), a.GetCredential("workbuddy_uid")
	// Include disabled accounts and legacy manual entries. Without any verified or
	// configured UID in this region, do not guess that a rotated token is unique.
	rows, err := client.QueryContext(ctx, `
		SELECT COALESCE(bool_or(
			btrim(credentials->>'workbuddy_uid')=$2 OR btrim(extra#>>'{workbuddy_usage,uid}')=$2
			OR btrim(credentials->>'api_key')=$3
			OR ($4<>'' AND btrim(credentials->>'refresh_token')=$4)
		),false), COALESCE(bool_or(
			COALESCE(btrim(credentials->>'workbuddy_uid'),'')=''
			AND COALESCE(btrim(extra#>>'{workbuddy_usage,uid}'),'')=''
		),false)
		FROM accounts WHERE deleted_at IS NULL AND platform='workbuddy'
		AND COALESCE(NULLIF(credentials->>'account_mode',''),'cn')=$1`,
		region, uid, a.GetCredential("api_key"), a.GetCredential("refresh_token"))
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return sql.ErrNoRows
	}
	var duplicate, unknown bool
	if err := rows.Scan(&duplicate, &unknown); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if duplicate {
		return service.ErrWorkBuddyDuplicate
	}
	if unknown {
		return service.ErrWorkBuddyUnverifiedPool
	}

	if err := createAccountRecord(ctx, client, a); err != nil {
		return err
	}
	// Concurrent submissions may both pass the lookup; only one can commit.
	result, err := client.ExecContext(ctx, `
		INSERT INTO workbuddy_contributions(region,uid,user_id,account_id)
		VALUES ($1,$2,$3,$4) ON CONFLICT (region,uid) DO NOTHING`,
		region, uid, owner, a.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return service.ErrWorkBuddyDuplicate
	}
	if err := enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, nil); err != nil {
		return err
	}
	return tx.Commit()
}
