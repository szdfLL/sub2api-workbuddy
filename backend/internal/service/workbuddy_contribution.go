package service

import (
	"context"
	"fmt"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrWorkBuddyDuplicate      = infraerrors.Conflict("WORKBUDDY_DUPLICATE", "WorkBuddy account already in pool or previously rewarded")
	ErrWorkBuddyUnverifiedPool = infraerrors.Conflict("WORKBUDDY_UNVERIFIED_POOL", "Pool identity verification required")
	errWBContribution          = infraerrors.InternalServer("WORKBUDDY_CONTRIBUTION", "Could not record WorkBuddy contribution")
)

type workBuddyContributionStore interface {
	WorkBuddyPoints(context.Context, int64) (int64, error)
	RecordWorkBuddyContribution(context.Context, int64, *Account) error
}

func (s *CNProviderQuotaService) WorkBuddyPoints(ctx context.Context, owner int64) (int64, error) {
	store, ok := s.accountRepo.(workBuddyContributionStore)
	if !ok || owner <= 0 {
		return 0, errWBContribution
	}
	points, err := store.WorkBuddyPoints(ctx, owner)
	if err != nil {
		return 0, errWBContribution
	}
	return points, nil
}

// Contributions cannot select an internal proxy, edit a pool account or reuse an admin login.
func (s *CNProviderQuotaService) ContributionLogin(ctx context.Context, owner int64, action, region, id string) (*WorkBuddyLoginResult, error) {
	return s.workBuddyLogin(ctx, owner, action, WorkBuddyLoginInput{Region: region, ID: id}, true)
}

func (s *CNProviderQuotaService) ContributeWorkBuddy(ctx context.Context, owner int64, id string) error {
	store, ok := s.accountRepo.(workBuddyContributionStore)
	if !ok {
		return errWBContribution
	}
	return s.wbLoginSession(ctx, owner, id, func(session *wbLoginSession) error {
		if !session.Contribution || session.UID == "" || session.Input.AccountID != 0 || session.Input.ProxyID != nil {
			return errWBSession
		}
		region := session.Input.Region
		creds := map[string]any{
			"account_mode": region, "api_protocol": "chat_completions", "api_key": session.Access,
			"workbuddy_uid": session.UID, "workbuddy_enterprise_id": session.Enterprise,
		}
		if session.Refresh != "" {
			creds["refresh_token"] = session.Refresh
		}
		a := &Account{
			Platform: PlatformWorkBuddy, Type: AccountTypeAPIKey, Credentials: creds,
			Name: fmt.Sprintf("WB-%s · %s", region, session.UID), Concurrency: 1, Priority: 1,
			Status: StatusActive, Schedulable: false,
			Extra: map[string]any{"workbuddy_contributor_id": owner},
		}
		if a.validateWorkBuddy() != nil {
			return errWBSession
		}
		creds["base_url"] = a.workBuddyBaseURL()
		err := store.RecordWorkBuddyContribution(ctx, owner, a)
		if err != nil && err != ErrWorkBuddyDuplicate && err != ErrWorkBuddyUnverifiedPool {
			return errWBContribution
		}
		// The unique ledger key protects against replay even if Redis cleanup fails.
		_ = s.workBuddyLocks.DeleteAccessToken(ctx, wbLoginKey(owner, id))
		return err
	})
}
