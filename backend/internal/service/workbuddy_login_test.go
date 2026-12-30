//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type wbAuthMock struct {
	GeminiTokenCache
	HTTPUpstream
	t                       *testing.T
	cache                   map[string]string
	host, platform, authURL string
	polls, profiles         int
}

func (m *wbAuthMock) AcquireRefreshLock(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}
func (m *wbAuthMock) ReleaseRefreshLock(context.Context, string) error { return nil }
func (m *wbAuthMock) GetAccessToken(_ context.Context, k string) (string, error) {
	return m.cache[k], nil
}
func (m *wbAuthMock) DeleteAccessToken(_ context.Context, k string) error {
	delete(m.cache, k)
	return nil
}
func (m *wbAuthMock) SetAccessToken(_ context.Context, k, v string, ttl time.Duration) error {
	require.Positive(m.t, ttl)
	require.LessOrEqual(m.t, ttl, 15*time.Minute)
	m.cache[k] = v
	return nil
}

func (m *wbAuthMock) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	t := m.t
	require.Equal(t, m.host, r.URL.Host)
	body := ""
	status := 200
	switch r.URL.Path {
	case wbStartPath:
		require.Equal(t, "POST", r.Method)
		require.Equal(t, m.platform, r.URL.Query().Get("platform"))
		require.Empty(t, r.Header.Get("Authorization"))
		body = fmt.Sprintf(`{"code":0,"data":{"state":"a&b+","authUrl":%q}}`, m.authURL)
	case wbPollPath:
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "a&b+", r.URL.Query().Get("state"))
		require.Empty(t, r.Header.Get("Authorization"))
		m.polls++
		if m.polls == 1 {
			status = 400
			body = `{"code":11217}`
		} else {
			body = `{"code":0,"data":{"accessToken":"test-access","refreshToken":"test-renew"}}`
		}
	default:
		if m.platform == "workbuddy-ai" {
			require.Equal(t, wbGlobalProfilePath, r.URL.Path)
			require.Equal(t, "a&b+", r.URL.Query().Get("state"))
		} else {
			require.Equal(t, "/v2/plugin/account", r.URL.Path)
			require.Empty(t, r.URL.RawQuery)
		}
		require.Equal(t, "Bearer test-access", r.Header.Get("Authorization"))
		m.profiles++
		body = `{"code":0,"data":{"uid":"42","nickname":"Alex","enterpriseId":"org"}}`
		if m.profiles == 1 {
			body = `{"code":12151}`
		}
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestWorkBuddyWebLogin(t *testing.T) {
	ctx := context.Background()
	for _, region := range []string{"cn", "global"} {
		t.Run(region, func(t *testing.T) {
			m := &wbAuthMock{t: t, cache: map[string]string{}, host: "www.workbuddy.cn", platform: "workbuddy"}
			if region == "global" {
				m.host = "www.workbuddy.ai"
				m.platform = "workbuddy-ai"
			}
			s := &CNProviderQuotaService{httpUpstream: m, workBuddyLocks: m}
			in := WorkBuddyLoginInput{Region: region}
			m.authURL = "https://" + m.host + ".invalid/login"
			_, err := s.WorkBuddyLogin(ctx, 7, "start", in)
			require.Error(t, err)
			m.authURL = "https://" + m.host + "/login"
			out, err := s.WorkBuddyLogin(ctx, 7, "start", in)
			require.NoError(t, err)
			require.Equal(t, m.authURL, out.URL)
			in.ID = out.ID
			_, err = s.WorkBuddyLogin(ctx, 8, "poll", in)
			require.Error(t, err)
			creds := map[string]any{"account_mode": region, "workbuddy_login_ticket": in.ID, "workbuddy_auto_checkin": true}
			require.Error(t, s.BindWorkBuddyLogin(ctx, 7, 0, in.ID, creds))
			for i := 0; i < 4; i++ {
				out, err = s.WorkBuddyLogin(ctx, 7, "poll", in)
				require.NoError(t, err)
				if i < 2 {
					require.Empty(t, out.UID)
				} else {
					require.Equal(t, "42", out.UID)
				}
				raw, _ := json.Marshal(out)
				require.NotContains(t, string(raw), "test-")
			}
			require.Equal(t, 2, m.polls)
			require.Equal(t, 2, m.profiles)
			preview := &Account{Platform: PlatformWorkBuddy, Type: AccountTypeAPIKey, Credentials: map[string]any{"account_mode": region}}
			require.Error(t, s.PrepareWorkBuddyPreview(ctx, 8, in.ID, preview))
			require.NoError(t, s.PrepareWorkBuddyPreview(ctx, 7, in.ID, preview))
			require.Equal(t, "test-access", preview.GetCredential("api_key"))
			require.Equal(t, "42", preview.GetCredential("workbuddy_uid"))
			require.Empty(t, preview.GetCredential("refresh_token"))
			require.Error(t, s.BindWorkBuddyLogin(ctx, 7, 99, in.ID, creds))
			require.Error(t, s.BindWorkBuddyLogin(ctx, 7, 0, in.ID, map[string]any{"account_mode": "other"}))
			require.NoError(t, s.BindWorkBuddyLogin(ctx, 7, 0, in.ID, creds))
			require.NotContains(t, creds, "workbuddy_login_ticket")
			require.Equal(t, "test-access", creds["api_key"])
			require.Equal(t, "test-renew", creds["refresh_token"])
			require.Equal(t, "org", creds["workbuddy_enterprise_id"])
			require.Equal(t, false, creds["workbuddy_auto_checkin"])
			require.Error(t, s.BindWorkBuddyLogin(ctx, 7, 0, in.ID, creds))
			out, err = s.WorkBuddyLogin(ctx, 7, "start", in)
			require.NoError(t, err)
			in.ID = out.ID
			_, err = s.WorkBuddyLogin(ctx, 7, "cancel", in)
			require.NoError(t, err)
			require.Empty(t, m.cache)
		})
	}
}
