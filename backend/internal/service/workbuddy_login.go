package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

const (
	wbStartPath         = "/v2/plugin/auth/state"
	wbPollPath          = "/v2/plugin/auth/token"
	wbGlobalProfilePath = "/v2/plugin/login/account"
)

var errWBWaiting = errors.New("waiting for WorkBuddy authorization")
var errWBSession = infraerrors.BadRequest("WORKBUDDY_LOGIN_INVALID", "WorkBuddy authorization expired or invalid; start again")

type WorkBuddyLoginInput struct {
	ID        string `json:"session_id"`
	Region    string `json:"region"`
	AccountID int64  `json:"account_id"`
	ProxyID   *int64 `json:"proxy_id"`
}

type WorkBuddyLoginResult struct {
	ID         string `json:"session_id"`
	URL        string `json:"auth_url,omitempty"`
	UID        string `json:"uid,omitempty"`
	Enterprise string `json:"enterprise_id,omitempty"`
	Name       string `json:"nickname,omitempty"`
	CanRefresh bool   `json:"can_refresh"`
}

// Only the server-side Redis entry contains the provider state and token pair.
type wbLoginSession struct {
	Contribution                                  bool
	Input                                         WorkBuddyLoginInput
	Deadline                                      time.Time
	State, Access, Refresh, UID, Enterprise, Name string
}

func (b workBuddyClient) loginHeaders(r *http.Request) {
	q := url.Values{}
	if r.URL.Path == wbStartPath {
		platform := "workbuddy"
		if b.account.workBuddyBaseURL() == workBuddyGlobalBase {
			platform = "workbuddy-ai"
		}
		q.Set("platform", platform)
		r.Header.Set("X-Custom-Channel-Id", "unknown")
	} else {
		q.Set("state", b.loginState)
	}
	r.URL.RawQuery = q.Encode()
	if r.URL.Path != wbGlobalProfilePath {
		r.Header.Del("Authorization")
		r.Header.Set("X-No-Authorization", "true")
	}
	if r.URL.Path == wbPollPath {
		r.Header.Del("X-Domain")
	}
	for _, h := range []string{"User-Id", "Enterprise-Id", "Department-Info"} {
		r.Header.Set("X-No-"+h, "true")
	}
}

func wbLoginKey(owner int64, id string) string {
	return fmt.Sprintf("workbuddy:login:%d:%s", owner, id)
}

func (s *CNProviderQuotaService) wbLoginSession(ctx context.Context, owner int64, id string, fn func(*wbLoginSession) error) error {
	if s == nil || s.workBuddyLocks == nil || owner <= 0 || uuid.Validate(id) != nil {
		return errWBSession
	}
	key := wbLoginKey(owner, id)
	cache := s.workBuddyLocks
	ok, err := cache.AcquireRefreshLock(ctx, key, time.Minute)
	if err != nil || !ok {
		return infraerrors.Conflict("WORKBUDDY_LOGIN_BUSY", "WorkBuddy authorization busy")
	}
	defer func() {
		unlock, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = cache.ReleaseRefreshLock(unlock, key)
	}()
	raw, err := cache.GetAccessToken(ctx, key)
	var session wbLoginSession
	if err != nil || json.Unmarshal([]byte(raw), &session) != nil || session.Input.ID != id || !session.Deadline.After(time.Now()) {
		return errWBSession
	}
	return fn(&session)
}

func (s *CNProviderQuotaService) saveWBLogin(ctx context.Context, owner int64, session *wbLoginSession) error {
	ttl := time.Until(session.Deadline)
	raw, err := json.Marshal(session)
	if err != nil || ttl <= 0 || s.workBuddyLocks.SetAccessToken(ctx, wbLoginKey(owner, session.Input.ID), string(raw), ttl) != nil {
		return errWBSession
	}
	return nil
}

func (s *CNProviderQuotaService) wbLoginClient(ctx context.Context, in WorkBuddyLoginInput) (workBuddyClient, error) {
	a := &Account{Platform: PlatformWorkBuddy, Type: AccountTypeAPIKey, ProxyID: in.ProxyID, Credentials: map[string]any{"account_mode": in.Region}}
	b := workBuddyClient{svc: s, account: a}
	if in.Region != "cn" && in.Region != "global" || in.AccountID < 0 {
		return b, errWBSession
	}
	if in.AccountID > 0 {
		target, err := s.accountRepo.GetByID(ctx, in.AccountID)
		if err != nil || target == nil || target.Platform != PlatformWorkBuddy || target.Type != AccountTypeAPIKey {
			return b, errWBSession
		}
	}
	if in.ProxyID != nil {
		b.proxy = s.resolveProxyURL(ctx, a)
		if b.proxy == "" || a.Proxy == nil || a.Proxy.ID != *in.ProxyID {
			return b, errWBSession
		}
	}
	return b, nil
}

func (s *CNProviderQuotaService) WorkBuddyLogin(ctx context.Context, owner int64, action string, in WorkBuddyLoginInput) (*WorkBuddyLoginResult, error) {
	return s.workBuddyLogin(ctx, owner, action, in, false)
}

func (s *CNProviderQuotaService) workBuddyLogin(ctx context.Context, owner int64, action string, in WorkBuddyLoginInput, contribution bool) (*WorkBuddyLoginResult, error) {
	if s == nil || owner <= 0 || s.workBuddyLocks == nil || s.httpUpstream == nil {
		return nil, errWBSession
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	if action == "start" {
		b, err := s.wbLoginClient(ctx, in)
		if err != nil {
			return nil, err
		}
		data, err := b.request(ctx, wbStartPath)
		if err != nil {
			return nil, infraerrors.BadRequest("WORKBUDDY_LOGIN_START", err.Error())
		}
		state := data.Get("state")
		u, err := url.Parse(data.Get("authUrl").String())
		domain := "workbuddy.cn"
		if in.Region == "global" {
			domain = "workbuddy.ai"
		}
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || (u.Hostname() != domain && !strings.HasSuffix(u.Hostname(), "."+domain)) || state.Type != gjson.String || state.String() == "" {
			return nil, errWBSession
		}
		in.ID = uuid.NewString()
		session := &wbLoginSession{Input: in, State: state.String(), Deadline: time.Now().Add(15 * time.Minute), Contribution: contribution}
		if err = s.saveWBLogin(ctx, owner, session); err != nil {
			return nil, err
		}
		return &WorkBuddyLoginResult{ID: in.ID, URL: u.String()}, nil
	}
	out := &WorkBuddyLoginResult{ID: in.ID}
	err := s.wbLoginSession(ctx, owner, in.ID, func(session *wbLoginSession) error {
		if session.Contribution != contribution {
			return errWBSession
		}
		if action == "cancel" {
			return s.workBuddyLocks.DeleteAccessToken(ctx, wbLoginKey(owner, in.ID))
		}
		if action != "poll" {
			return errWBSession
		}
		if session.UID == "" {
			b, err := s.wbLoginClient(ctx, session.Input)
			if err != nil {
				return err
			}
			b.loginState = session.State
			if session.Access == "" {
				data, err := b.request(ctx, wbPollPath)
				if errors.Is(err, errWBWaiting) {
					return nil
				}
				if err != nil {
					return infraerrors.BadRequest("WORKBUDDY_LOGIN_POLL", err.Error())
				}
				if data.Get("accessToken").Type != gjson.String {
					return errWBSession
				}
				session.Access = strings.TrimSpace(data.Get("accessToken").String())
				if data.Get("refreshToken").Type == gjson.String {
					session.Refresh = strings.TrimSpace(data.Get("refreshToken").String())
				}
				if session.Access == "" || strings.ContainsAny(session.Access+session.Refresh, "\r\n") {
					return errWBSession
				}
				if err = s.saveWBLogin(ctx, owner, session); err != nil {
					return err
				}
			}
			b.account.Credentials["api_key"] = session.Access
			path := "/v2/plugin/account"
			if session.Input.Region == "global" {
				path = wbGlobalProfilePath
			}
			data, err := b.request(ctx, path)
			if errors.Is(err, errWBWaiting) {
				return nil
			}
			if err != nil {
				return infraerrors.BadRequest("WORKBUDDY_LOGIN_PROFILE", err.Error())
			}
			session.UID = strings.TrimSpace(data.Get("uid").String())
			session.Enterprise = strings.TrimSpace(data.Get("enterpriseId").String())
			session.Name = data.Get("nickname").String()
			if session.UID == "" || strings.ContainsAny(session.UID+session.Enterprise, "\r\n") {
				return errWBSession
			}
			session.State = ""
			if err = s.saveWBLogin(ctx, owner, session); err != nil {
				return err
			}
		}
		out.UID, out.Enterprise, out.Name, out.CanRefresh = session.UID, session.Enterprise, session.Name, session.Refresh != ""
		return nil
	})
	return out, err
}

// Preview a new admin account without consuming its single-use save ticket.
// The destination, identity and proxy come from the verified session only.
func (s *CNProviderQuotaService) PrepareWorkBuddyPreview(ctx context.Context, owner int64, id string, account *Account) error {
	if account == nil || account.Platform != PlatformWorkBuddy || account.Type != AccountTypeAPIKey || account.Credentials == nil {
		return errWBSession
	}
	return s.wbLoginSession(ctx, owner, id, func(session *wbLoginSession) error {
		if session.Contribution || session.Input.AccountID != 0 || session.UID == "" || session.Input.Region != account.GetCredential("account_mode") {
			return errWBSession
		}
		client, err := s.wbLoginClient(ctx, session.Input)
		if err != nil {
			return err
		}
		account.ProxyID, account.Proxy = client.account.ProxyID, client.account.Proxy
		account.Credentials["api_key"] = session.Access
		account.Credentials["workbuddy_uid"] = session.UID
		account.Credentials["workbuddy_enterprise_id"] = session.Enterprise
		return nil
	})
}

func (s *CNProviderQuotaService) BindWorkBuddyLogin(ctx context.Context, owner, accountID int64, id string, credentials map[string]any) error {
	return s.wbLoginSession(ctx, owner, id, func(session *wbLoginSession) error {
		if session.Contribution || session.UID == "" || session.Input.AccountID != accountID || session.Input.Region != credentials["account_mode"] {
			return errWBSession
		}
		if err := s.workBuddyLocks.DeleteAccessToken(ctx, wbLoginKey(owner, id)); err != nil {
			return errWBSession
		}
		delete(credentials, "workbuddy_login_ticket")
		credentials["api_key"], credentials["refresh_token"] = session.Access, session.Refresh
		credentials["workbuddy_uid"], credentials["workbuddy_enterprise_id"] = session.UID, session.Enterprise
		if session.Refresh == "" {
			credentials["workbuddy_auto_refresh"] = false
		}
		if session.Enterprise != "" {
			credentials["workbuddy_auto_checkin"] = false
		}
		return nil
	})
}
