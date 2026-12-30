package repository

import (
	"context"
	"encoding/json"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *groupRepository) UniversalSelection(ctx context.Context) (service.UniversalSelection, error) {
	return readUniversal(ctx, r.sql, "")
}

func readUniversal(ctx context.Context, q sqlExecutor, lock string) (service.UniversalSelection, error) {
	var result service.UniversalSelection
	rows, err := q.QueryContext(ctx, `SELECT g.id,g.platform,g.model_allowlist FROM universal_group_settings s
 JOIN groups g ON g.id=s.group_id WHERE g.deleted_at IS NULL`+lock)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	if rows.Next() {
		var platform string
		var raw []byte
		if err = rows.Scan(&result.ID, &platform, &raw); err != nil {
			return result, err
		}
		if platform != service.PlatformComposite {
			return result, infraerrors.New(409, "GROUP_CHANGED", "Universal group must remain composite")
		}
		var allow service.GroupModelAllowlist
		if err = json.Unmarshal(raw, &allow); err != nil {
			return result, err
		}
		result.Models = allow.Models
	}
	return result, rows.Err()
}

func (r *groupRepository) ReplaceUniversal(ctx context.Context, id int64, models []service.UniversalModel) (int64, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	c := tx.Client()
	if _, err = c.ExecContext(ctx, "LOCK TABLE universal_group_settings IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return 0, err
	}
	old, err := readUniversal(ctx, c, " FOR UPDATE OF g")
	if err != nil {
		return 0, err
	}
	if old.ID != id || len(models) == 0 {
		return 0, infraerrors.New(409, "GROUP_CHANGED", "Refresh universal group")
	}
	allow := service.GroupModelAllowlist{Enabled: true, Universal: true}
	var ids []int64
	seen := make(map[int64]bool)
	for _, m := range models {
		allow.Models = append(allow.Models, m.Public)
		for _, accountID := range m.Accounts {
			if !seen[accountID] {
				seen[accountID] = true
				ids = append(ids, accountID)
			}
		}
	}
	if id == 0 {
		g := &service.Group{Name: "通用分组", Platform: service.PlatformComposite, Status: service.StatusActive, IsExclusive: true,
			SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 1, ImageRateMultiplier: 1, VideoRateMultiplier: 1,
			PeakRateMultiplier: 1, BatchImageDiscountMultiplier: 0.5, BatchImageHoldMultiplier: 1, DefaultValidityDays: 30,
			SupportedModelScopes: []string{}, MaxReasoningEffortOverLimit: "downgrade",
			AllowMessagesDispatch: true, ModelAllowlist: allow}
		if err = createGroupRecord(ctx, c, g); err != nil {
			return 0, err
		}
		id = g.ID
		if _, err = c.ExecContext(ctx, `INSERT INTO universal_group_settings(group_id) VALUES($1)
   ON CONFLICT(singleton) DO UPDATE SET group_id=EXCLUDED.group_id`, id); err != nil {
			return 0, err
		}
	} else {
		if err = c.Group.UpdateOneID(id).SetModelAllowlist(service.DomainGroupModelAllowlist(allow)).Exec(ctx); err != nil {
			return 0, err
		}
	}
	data, err := json.Marshal(models)
	if err != nil {
		return 0, err
	}
	if _, err = c.ExecContext(ctx, `DELETE FROM composite_model_routes WHERE group_id=$1 AND notes='sub2api:universal'`, id); err != nil {
		return 0, err
	}
	if _, err = c.ExecContext(ctx, `INSERT INTO composite_model_routes(group_id,public_model,target_platform,upstream_model,notes)
 SELECT $1,x.public_model,x.platform,x.model,'sub2api:universal'
 FROM jsonb_to_recordset($2::jsonb) AS x(public_model text,platform text,model text)`, id, string(data)); err != nil {
		return 0, err
	}
	if _, err = c.ExecContext(ctx, `DELETE FROM account_groups WHERE group_id=$1 AND NOT(account_id=ANY($2::bigint[]))`, id, pq.Array(ids)); err != nil {
		return 0, err
	}
	if _, err = c.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority,created_at)
 SELECT id,$1,1,NOW() FROM accounts WHERE deleted_at IS NULL AND id=ANY($2::bigint[])
 ON CONFLICT(account_id,group_id) DO NOTHING`, id, pq.Array(ids)); err != nil {
		return 0, err
	}
	if err = enqueueSchedulerOutbox(ctx, c, service.SchedulerOutboxEventGroupChanged, nil, &id, nil); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
