//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWorkBuddyContributionAtomic(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	uid := fmt.Sprintf("wb-test-%d", time.Now().UnixNano())
	user := mustCreateUser(t, client, &service.User{Email: uid + "@example.com", PasswordHash: "test", Role: service.RoleUser, Status: service.StatusActive, Concurrency: 1})
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM workbuddy_contributions WHERE uid=$1", uid)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE name=$1", uid)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id=$1", user.ID)
	})
	build := func(region, token string) *service.Account {
		return &service.Account{Name: uid, Platform: service.PlatformWorkBuddy, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Concurrency: 1, Credentials: map[string]any{"api_key": uid + token, "workbuddy_uid": uid, "account_mode": region}}
	}
	results := make(chan error, 2)
	for _, token := range []string{"a", "b"} {
		go func(key string) { results <- repo.RecordWorkBuddyContribution(ctx, user.ID, build("cn", key)) }(token)
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, service.ErrWorkBuddyDuplicate)
	_, err := integrationDB.ExecContext(ctx, "UPDATE accounts SET deleted_at=NOW() WHERE name=$1", uid)
	require.NoError(t, err)
	require.ErrorIs(t, repo.RecordWorkBuddyContribution(ctx, user.ID, build("cn", "c")), service.ErrWorkBuddyDuplicate)
	var count int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM accounts WHERE name=$1", uid).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, repo.RecordWorkBuddyContribution(ctx, user.ID, build("global", "d")))
	points, err := repo.WorkBuddyPoints(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, int64(2), points)
}
