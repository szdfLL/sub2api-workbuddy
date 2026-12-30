//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type wbContributionMock struct {
	AccountRepository
	err    error
	owner  int64
	record *Account
}

func (r *wbContributionMock) WorkBuddyPoints(_ context.Context, user int64) (int64, error) {
	if r.owner == user && r.record != nil {
		return 1, nil
	}
	return 0, nil
}

func (r *wbContributionMock) RecordWorkBuddyContribution(_ context.Context, user int64, a *Account) error {
	if r.err != nil {
		return r.err
	}
	if r.record != nil {
		return ErrWorkBuddyDuplicate
	}
	r.owner, r.record = user, a
	return nil
}

func TestWorkBuddyContribute(t *testing.T) {
	ctx := context.Background()
	for _, region := range []string{"cn", "global"} {
		t.Run(region, func(t *testing.T) {
			m := &wbAuthMock{t: t, cache: map[string]string{}, host: "www.workbuddy.cn", platform: "workbuddy"}
			if region == "global" {
				m.host = "www.workbuddy.ai"
				m.platform = "workbuddy-ai"
			}
			m.authURL = "https://" + m.host + "/login"
			repo := &wbContributionMock{}
			s := &CNProviderQuotaService{httpUpstream: m, workBuddyLocks: m, accountRepo: repo}
			login, err := s.ContributionLogin(ctx, 7, "start", region, "")
			require.NoError(t, err)
			id := login.ID
			require.Error(t, s.ContributeWorkBuddy(ctx, 7, id))
			for i := 0; i < 3; i++ {
				login, err = s.ContributionLogin(ctx, 7, "poll", "", id)
				require.NoError(t, err)
			}
			require.Equal(t, "42", login.UID)
			require.Error(t, s.BindWorkBuddyLogin(ctx, 7, 0, id, map[string]any{"account_mode": region}))
			require.Error(t, s.ContributeWorkBuddy(ctx, 8, id))
			repo.err = errors.New("storage failure")
			require.ErrorIs(t, s.ContributeWorkBuddy(ctx, 7, id), errWBContribution)
			require.Nil(t, repo.record)
			repo.err = nil
			require.NoError(t, s.ContributeWorkBuddy(ctx, 7, id))
			require.Error(t, s.ContributeWorkBuddy(ctx, 7, id))
			require.Equal(t, int64(7), repo.owner)
			require.Equal(t, region, repo.record.GetCredential("account_mode"))
			require.Equal(t, "42", repo.record.GetCredential("workbuddy_uid"))
			require.False(t, repo.record.Schedulable)
			other, err := s.ContributionLogin(ctx, 8, "start", region, "")
			require.NoError(t, err)
			_, err = s.ContributionLogin(ctx, 8, "poll", "", other.ID)
			require.NoError(t, err)
			require.ErrorIs(t, s.ContributeWorkBuddy(ctx, 8, other.ID), ErrWorkBuddyDuplicate)
			points, err := s.WorkBuddyPoints(ctx, 7)
			require.NoError(t, err)
			require.Equal(t, int64(1), points)
			points, err = s.WorkBuddyPoints(ctx, 8)
			require.NoError(t, err)
			require.Zero(t, points)
		})
	}
}
