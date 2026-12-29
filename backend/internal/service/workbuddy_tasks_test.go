//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type workBuddyMock struct {
	AccountRepository
	GeminiTokenCache
	HTTPUpstream
	t        *testing.T
	account  *Account
	locked   bool
	failSave bool
	paths    []string
	replies  map[string]string
}

func (m *workBuddyMock) GetByID(context.Context, int64) (*Account, error) {
	a := *m.account
	a.Credentials = shallowCopyMap(a.Credentials)
	return &a, nil
}

func (m *workBuddyMock) SetTempUnschedulable(_ context.Context, _ int64, until time.Time, reason string) error {
	m.account.TempUnschedulableUntil, m.account.TempUnschedulableReason = &until, reason
	return nil
}

func (m *workBuddyMock) ClearTempUnschedulable(context.Context, int64) error {
	m.account.TempUnschedulableUntil = nil
	return nil
}

func (m *workBuddyMock) SaveWorkBuddyState(_ context.Context, account *Account, state *WorkBuddySnapshot, tokens map[string]any) error {
	require.True(m.t, m.locked)
	require.Equal(m.t, m.account.GetCredential("api_key"), account.GetCredential("api_key"))
	if m.failSave {
		return errors.New("write failed")
	}
	for k, v := range tokens {
		m.account.Credentials[k] = v
	}
	raw, err := json.Marshal(state)
	require.NoError(m.t, err)
	m.account.Extra[workBuddySnapshotKey] = json.RawMessage(raw)
	return nil
}

func (m *workBuddyMock) AcquireRefreshLock(_ context.Context, key string, ttl time.Duration) (bool, error) {
	require.Equal(m.t, "workbuddy:81", key)
	if m.locked {
		return false, nil
	}
	m.locked = true
	return true, nil
}

func (m *workBuddyMock) ReleaseRefreshLock(context.Context, string) error {
	m.locked = false
	return nil
}

func (m *workBuddyMock) Do(r *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	t := m.t
	path := r.URL.Path
	m.paths = append(m.paths, path)
	require.True(t, m.locked)
	require.Equal(t, m.account.ID, id)
	require.Equal(t, "Bearer "+m.account.GetCredential("api_key"), r.Header.Get("Authorization"))
	require.Equal(t, strings.TrimSuffix(m.account.workBuddyBaseURL(), "/v2")+path, r.URL.String())
	if path == workBuddyRefreshPath {
		require.NotEmpty(t, m.account.workBuddySnapshot().RefreshError)
		require.Equal(t, "old-rt", r.Header.Get("X-Refresh-Token"))
		require.Equal(t, "plugin", r.Header.Get("X-Auth-Refresh-Source"))
	} else {
		require.Empty(t, r.Header.Get("X-Refresh-Token"))
	}
	if strings.HasPrefix(path, "/v2/plugin/account") {
		require.Equal(t, http.MethodGet, r.Method)
	} else {
		require.Equal(t, http.MethodPost, r.Method)
		if path != workBuddyRefreshPath {
			require.Equal(t, "test-user", r.Header.Get("X-User-Id"))
		}
	}
	reply, ok := m.replies[path]
	require.True(t, ok, path)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func newWorkBuddyMock(t *testing.T) (*CNProviderQuotaService, *workBuddyMock) {
	a := workBuddyTestAccount()
	a.Status, a.Schedulable = StatusActive, true
	a.Extra = map[string]any{}
	delete(a.Credentials, "workbuddy_enterprise_id")
	m := &workBuddyMock{t: t, account: a, replies: map[string]string{
		"/v2/plugin/account":  `{"code":0,"data":{"uid":"test-user","nickname":"Alex"}}`,
		"/v2/plugin/accounts": `{"code":0,"data":{"accounts":[{"uid":"test-user","enterpriseId":"org"},{"uid":"test-user","nickname":"Alex"}]}}`,
		workBuddyStatusPath:   `{"code":0,"data":{"active":true,"today_checked_in":false}}`,
		workBuddyClaimPath:    `{"code":0,"data":{"daily_credit":10,"bonus_credit":5,"streak_days":3}}`,
		workBuddySummaryPath:  `{"code":0,"data":{"SubscriptionPackageCode":"plan","Packages":[{"CycleTotalCapacity":"100","CycleRemainCapacity":"20.25"},{"CycleTotalCapacity":5,"CycleRemainCapacity":3}]}}`,
	}}
	return &CNProviderQuotaService{accountRepo: m, workBuddyLocks: m, httpUpstream: m}, m
}

func TestWorkBuddyDailyCheckin(t *testing.T) {
	for region, profile := range map[string]string{"cn": "/v2/plugin/account", "global": "/v2/plugin/accounts"} {
		t.Run(region, func(t *testing.T) {
			s, m := newWorkBuddyMock(t)
			a := m.account
			require.False(t, a.workBuddyDue())
			delete(a.Credentials, "workbuddy_uid")
			a.Credentials["account_mode"] = region
			a.Credentials["workbuddy_auto_checkin"] = true
			state, err := s.runWorkBuddy(context.Background(), a.ID, "scheduled")
			require.NoError(t, err)
			require.Equal(t, []string{profile, workBuddyStatusPath, workBuddyClaimPath, workBuddySummaryPath}, m.paths)
			require.Equal(t, "Alex", state.Nickname)
			require.Equal(t, "claimed", state.Checkin.Status)
			require.Equal(t, 15.0, state.Checkin.Reward)
			require.Equal(t, 23.25, state.Credits.Remaining)
			require.Equal(t, 81.75, state.Credits.Used)
			require.Equal(t, 2, state.Credits.Packages)
			require.False(t, a.workBuddyDue())
			_, err = s.WorkBuddyAction(context.Background(), a.ID, "checkin")
			require.NoError(t, err)
			require.NotContains(t, m.paths[4:], workBuddyClaimPath)
			require.False(t, m.locked)
		})
	}
}

func TestWorkBuddyCheckinGuards(t *testing.T) {
	for _, status := range []string{`{"active":false}`, `{"active":true}`, `{"today_checked_in":true}`} {
		s, m := newWorkBuddyMock(t)
		m.replies[workBuddyStatusPath] = `{"code":0,"data":` + status + "}"
		_, err := s.WorkBuddyAction(context.Background(), 81, "checkin")
		require.NoError(t, err)
		require.NotContains(t, m.paths, workBuddyClaimPath)
	}
	s, m := newWorkBuddyMock(t)
	state, err := s.WorkBuddyAction(context.Background(), 81, "usage")
	require.NoError(t, err)
	require.Equal(t, "available", state.Checkin.Status)
	require.NotContains(t, m.paths, workBuddyClaimPath)
	m.account.Credentials["workbuddy_uid"] = "wrong"
	state, err = s.WorkBuddyAction(context.Background(), 81, "checkin")
	require.NoError(t, err)
	require.NotEmpty(t, state.ProfileError)
	require.NotContains(t, m.paths, workBuddyClaimPath)
}

func TestWorkBuddyEnterprise(t *testing.T) {
	s, m := newWorkBuddyMock(t)
	m.account.Credentials["account_mode"] = "global"
	m.account.Credentials["workbuddy_enterprise_id"] = "org"
	m.replies[workBuddyEnterprisePath] = `{"code":0,"data":{"limitNum":-1,"credit":19}}`
	_, err := s.WorkBuddyAction(context.Background(), 81, "checkin")
	require.Error(t, err)
	state, err := s.WorkBuddyAction(context.Background(), 81, "usage")
	require.NoError(t, err)
	require.Equal(t, []string{"/v2/plugin/accounts", workBuddyEnterprisePath}, m.paths)
	require.True(t, state.Credits.Unlimited)
	require.Equal(t, 19.0, state.Credits.Used)
}

func TestWorkBuddyRotate(t *testing.T) {
	s, m := newWorkBuddyMock(t)
	a := m.account
	a.Credentials["refresh_token"] = "old-rt"
	a.Credentials["workbuddy_auto_refresh"] = true
	a.Credentials["workbuddy_auto_balance"] = true
	m.replies[workBuddyRefreshPath] = `{"code":0,"data":{"accessToken":"new-at","refreshToken":"new-rt","expiresIn":3600}}`
	m.locked = true
	_, err := s.WorkBuddyAction(context.Background(), 81, "refresh")
	require.Error(t, err)
	m.locked = false
	m.failSave = true
	_, err = s.WorkBuddyAction(context.Background(), 81, "refresh")
	require.Error(t, err)
	require.Empty(t, m.paths)
	m.failSave = false
	state, err := s.runWorkBuddy(context.Background(), 81, "scheduled")
	require.NoError(t, err)
	require.Equal(t, []string{workBuddyRefreshPath, "/v2/plugin/account", workBuddySummaryPath}, m.paths)
	require.Equal(t, "new-at", a.GetCredential("api_key"))
	require.Equal(t, "new-rt", a.GetCredential("refresh_token"))
	require.Equal(t, int64(3600), state.TokenExpiresAt-state.RefreshedAt)
	require.False(t, a.workBuddyShouldRefresh(state))
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "new-")
}

func TestWorkBuddyFailedRefreshStopsReplays(t *testing.T) {
	s, m := newWorkBuddyMock(t)
	m.account.Credentials["refresh_token"] = "old-rt"
	m.account.Credentials["workbuddy_auto_refresh"] = true
	m.replies[workBuddyRefreshPath] = `{"code":12153,"msg":"secret value"}`
	state, err := s.runWorkBuddy(context.Background(), 81, "scheduled")
	require.NoError(t, err)
	require.NotEmpty(t, state.RefreshError)
	require.NotContains(t, state.RefreshError, "secret")
	require.False(t, m.account.workBuddyDue())
}

func TestWorkBuddyCreditScheduling(t *testing.T) {
	s, m := newWorkBuddyMock(t)
	m.account.Credentials["workbuddy_auto_balance"] = true
	checker := &CNProviderBalanceCheckService{workBuddy: s, accountRepo: m}
	good := m.replies[workBuddySummaryPath]
	m.replies[workBuddySummaryPath] = `{"code":0,"data":{"Packages":[{"CycleTotalCapacity":15,"CycleRemainCapacity":0}]}}`
	require.Equal(t, cnBalancePaused, checker.checkWorkBuddy(context.Background(), m.account, 0))
	m.replies[workBuddySummaryPath] = `{"code":0,"data":{"Packages":[]}}`
	require.Equal(t, cnBalanceNoChange, checker.checkWorkBuddy(context.Background(), m.account, 0))
	m.replies[workBuddySummaryPath] = good
	require.Equal(t, cnBalanceCleared, checker.checkWorkBuddy(context.Background(), m.account, 0))
}

func TestWorkBuddyUnpriced(t *testing.T) {
	up := &httpUpstreamRecorder{err: errors.New("unexpected upstream call")}
	s := newPricingPreflightTestService(up, 0, nil)
	body := []byte(`{"model":"totally-unpriced-model","messages":[{"role":"user","content":"hi"}]}`)
	c, rec, ctx := pricingPreflightContext("/v1/chat/completions", body, nil)
	_, err := s.ForwardAsChatCompletions(ctx, c, workBuddyTestAccount(), body, "", "")
	require.Error(t, err)
	require.Equal(t, 400, rec.Code)
	require.Contains(t, rec.Body.String(), "totally-unpriced-model")
	require.Nil(t, up.lastReq)
}

func TestWorkBuddyChannelPricing(t *testing.T) {
	up := &httpUpstreamRecorder{err: errors.New("stop after capture")}
	s := newPricingPreflightTestService(up, 27, []ChannelModelPricing{tokenPricingForModels([]string{"wb-priced"}, 2.0)})
	group := pricingPreflightGroup(27)
	group.Platform = PlatformWorkBuddy
	body := []byte(`{"model":"wb-priced","messages":[{"role":"user","content":"hi"}]}`)
	c, _, ctx := pricingPreflightContext("/v1/chat/completions", body, group)
	_, _ = s.ForwardAsChatCompletions(ctx, c, workBuddyTestAccount(), body, "", "")
	require.NotNil(t, up.lastReq)
}

func TestWorkBuddyAdminCredentials(t *testing.T) {
	ctx := context.Background()
	repo := &upstreamBillingProbeAccountRepo{accounts: make(map[int64]*Account)}
	s := &adminServiceImpl{accountRepo: repo}
	created, err := s.CreateAccount(ctx, &CreateAccountInput{
		Name: "wb", Platform: PlatformWorkBuddy, Type: AccountTypeAPIKey, SkipDefaultGroupBind: true,
		Credentials: map[string]any{"api_key": "original", "refresh_token": "rt", "account_mode": "cn", "workbuddy_auto_refresh": true},
		Extra:       map[string]any{workBuddySnapshotKey: "stale"},
	})
	require.NoError(t, err)
	require.NotContains(t, created.Extra, workBuddySnapshotKey)
	_, err = s.UpdateAccount(ctx, created.ID, &UpdateAccountInput{Credentials: map[string]any{"account_mode": "global"}})
	require.Error(t, err)
	updated, err := s.UpdateAccount(ctx, created.ID, &UpdateAccountInput{Credentials: map[string]any{"account_mode": "global", "api_key": "other"}})
	require.NoError(t, err)
	require.Empty(t, updated.GetCredential("refresh_token"))
	require.False(t, updated.workBuddyEnabled("auto_refresh"))
}
