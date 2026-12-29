package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/tidwall/gjson"
)

const workBuddySnapshotKey = "workbuddy_usage"

// WorkBuddySnapshot 仅保存可在管理端展示的字段，不持久化上游原始响应或令牌。
type WorkBuddySnapshot struct {
	UID            string            `json:"uid,omitempty"`
	Nickname       string            `json:"nickname,omitempty"`
	Credits        *WorkBuddyCredits `json:"credits,omitempty"`
	Checkin        *WorkBuddyCheckin `json:"checkin,omitempty"`
	TokenExpiresAt int64             `json:"token_expires_at,omitempty"`
	RefreshedAt    int64             `json:"refreshed_at,omitempty"`
	RefreshError   string            `json:"refresh_error,omitempty"`
	CheckinError   string            `json:"checkin_error,omitempty"`
	BalanceError   string            `json:"balance_error,omitempty"`
	ProfileError   string            `json:"profile_error,omitempty"`
}

func (a *Account) workBuddySnapshot() *WorkBuddySnapshot {
	var snapshot WorkBuddySnapshot
	if v := a.Extra[workBuddySnapshotKey]; v != nil {
		buf, _ := json.Marshal(v)
		_ = json.Unmarshal(buf, &snapshot)
	}
	return &snapshot
}

func (a *Account) workBuddyEnabled(option string) bool {
	on, _ := a.Credentials["workbuddy_"+option].(bool)
	return on
}

func (a *Account) workBuddyShouldRefresh(state *WorkBuddySnapshot) bool {
	return a.workBuddyEnabled("auto_refresh") && state.RefreshError == "" &&
		state.TokenExpiresAt <= time.Now().Add(30*time.Minute).Unix() &&
		state.RefreshedAt < time.Now().Add(-5*time.Minute).Unix()
}

func (a *Account) workBuddyShouldCheckin(state *WorkBuddySnapshot) bool {
	if !a.workBuddyEnabled("auto_checkin") || strings.TrimSpace(a.GetCredential("workbuddy_enterprise_id")) != "" {
		return false
	}
	c := state.Checkin
	return c == nil || c.Day != workBuddyDay() || c.Status == "available"
}

func (a *Account) workBuddyDue() bool {
	if a.Platform != PlatformWorkBuddy || a.Type != AccountTypeAPIKey || !a.IsActive() || (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) {
		return false
	}
	state := a.workBuddySnapshot()
	return a.workBuddyEnabled("auto_balance") || a.workBuddyShouldRefresh(state) || a.workBuddyShouldCheckin(state)
}

// 工作流不在网络 I/O 期间持有数据库事务。提交时校验原凭证，避免覆盖并发的人工编辑。
type workBuddyStateStore interface {
	SaveWorkBuddyState(ctx context.Context, account *Account, state *WorkBuddySnapshot, tokens map[string]any) error
}

func (s *CNProviderQuotaService) WorkBuddyAction(ctx context.Context, id int64, action string) (*WorkBuddySnapshot, error) {
	switch action {
	case "usage", "checkin", "refresh":
		return s.runWorkBuddy(ctx, id, action)
	default:
		return nil, infraerrors.BadRequest("WORKBUDDY_ACTION", "Invalid WorkBuddy action")
	}
}

func (s *CNProviderQuotaService) runWorkBuddy(ctx context.Context, id int64, action string) (*WorkBuddySnapshot, error) {
	store, ok := s.accountRepo.(workBuddyStateStore)
	if !ok || s.workBuddyLocks == nil || s.httpUpstream == nil {
		return nil, infraerrors.InternalServer("WORKBUDDY_SERVICE", "WorkBuddy maintenance unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 80*time.Second)
	defer cancel()
	key := fmt.Sprintf("workbuddy:%d", id)
	locked, err := s.workBuddyLocks.AcquireRefreshLock(ctx, key, 2*time.Minute)
	if err != nil || !locked {
		return nil, infraerrors.Conflict("WORKBUDDY_BUSY", "WorkBuddy maintenance busy or unavailable")
	}
	defer func() {
		unlock, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = s.workBuddyLocks.ReleaseRefreshLock(unlock, key)
	}()
	a, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil || a.Platform != PlatformWorkBuddy || a.validateWorkBuddy() != nil {
		return nil, infraerrors.BadRequest("WORKBUDDY_ACCOUNT", "Invalid WorkBuddy credentials or account")
	}
	auto := action == "scheduled"
	state := a.workBuddySnapshot()
	if auto && !a.workBuddyDue() {
		return nil, nil
	}
	b := workBuddyClient{svc: s, account: a, proxy: s.resolveProxyURL(ctx, a)}
	if a.ProxyID != nil && (b.proxy == "" || a.Proxy == nil || a.Proxy.ID != *a.ProxyID) {
		return nil, infraerrors.BadRequest("WORKBUDDY_PROXY", "Configured proxy unavailable")
	}
	if action == "checkin" && b.enterprise() {
		return nil, infraerrors.BadRequest("WORKBUDDY_ENTERPRISE", "Enterprise accounts cannot check in")
	}
	save := func(tokens map[string]any) error {
		saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer stop()
		if err := store.SaveWorkBuddyState(saveCtx, a, state, tokens); err != nil {
			return infraerrors.Conflict("WORKBUDDY_SAVE", "Could not save WorkBuddy state; verify account credentials before retrying")
		}
		return nil
	}
	renew := action == "refresh" || (auto && a.workBuddyShouldRefresh(state))
	if renew {
		if strings.TrimSpace(a.GetCredential("refresh_token")) == "" {
			return nil, infraerrors.BadRequest("WORKBUDDY_TOKEN", "Refresh token required")
		}
		// 先落暂停标记。若进程在上游轮换后、保存新令牌前退出，不得自动重放旧令牌。
		state.RefreshError = "Refresh interrupted or in progress; verify credentials before retrying"
		if err := save(nil); err != nil {
			return nil, err
		}
		tokens, err := b.rotate(ctx, state)
		if err != nil {
			state.RefreshError = err.Error()
		}
		// 刷新令牌可能是一次性的，拿到新令牌后先落库，不等待积分或资料查询。
		if err := save(tokens); err != nil {
			return nil, err
		}
		if state.RefreshError != "" {
			return state, nil
		}
		rotated := *a
		rotated.Credentials = shallowCopyMap(a.Credentials)
		a = &rotated
		b.account = a
		for k, v := range tokens {
			a.Credentials[k] = v
		}
	}
	claim := action == "checkin" || (auto && a.workBuddyShouldCheckin(state))
	b.uid = strings.TrimSpace(a.GetCredential("workbuddy_uid"))
	if renew || action == "usage" || claim || b.uid == "" || state.UID != b.uid || state.ProfileError != "" {
		uid, name, err := b.profile(ctx)
		state.ProfileError = ""
		if err == nil && state.UID != "" && state.UID != uid {
			err = errors.New("WorkBuddy identity changed; verify credentials")
		}
		if err != nil {
			state.ProfileError = err.Error()
		} else {
			state.UID, state.Nickname = uid, name
			b.uid = uid
		}
	}
	if state.ProfileError != "" || action == "refresh" || (auto && !claim && !a.workBuddyEnabled("auto_balance")) {
		if err := save(nil); err != nil {
			return nil, err
		}
		return state, nil
	}
	if !b.enterprise() && (claim || action == "usage") {
		state.CheckinError = ""
		if checked, err := b.checkin(ctx, claim, state.Checkin); err != nil {
			state.CheckinError = err.Error()
		} else {
			state.Checkin = checked
		}
	}
	state.BalanceError = ""
	if credits, err := b.credits(ctx); err != nil {
		state.BalanceError = err.Error()
	} else {
		state.Credits = credits
	}
	if err := save(nil); err != nil {
		return nil, err
	}
	return state, nil
}

func (b workBuddyClient) rotate(ctx context.Context, state *WorkBuddySnapshot) (map[string]any, error) {
	data, err := b.request(ctx, workBuddyRefreshPath)
	if err != nil {
		return nil, err
	}
	access := strings.TrimSpace(data.Get("accessToken").String())
	refresh := strings.TrimSpace(data.Get("refreshToken").String())
	if data.Get("accessToken").Type != gjson.String || access == "" || strings.ContainsAny(access+refresh, "\r\n") {
		return nil, errors.New("invalid WorkBuddy token response")
	}
	tokens := map[string]any{"api_key": access, "refresh_token": refresh}
	state.RefreshedAt = time.Now().Unix()
	state.TokenExpiresAt = 0
	state.RefreshError = ""
	if ttl := data.Get("expiresIn").Int(); ttl > 0 && ttl <= 366*86400 {
		state.TokenExpiresAt = state.RefreshedAt + ttl
	} else {
		state.RefreshError = "Token rotated but expiry is unknown; automatic refresh paused"
	}
	if data.Get("refreshToken").Type != gjson.String || refresh == "" || refresh == b.account.GetCredential("refresh_token") {
		tokens["refresh_token"] = ""
		tokens["workbuddy_auto_refresh"] = false
		state.RefreshError = "New refresh token unavailable; automatic refresh disabled"
	}
	return tokens, nil
}

func (s *CNProviderBalanceCheckService) checkWorkBuddy(ctx context.Context, a *Account, _ float64) cnBalanceCheckOutcome {
	if s.workBuddy == nil {
		return cnBalanceNoChange
	}
	state, err := s.workBuddy.runWorkBuddy(ctx, a.ID, "scheduled")
	if err != nil {
		slog.Warn("workbuddy_maintenance_failed", "account_id", a.ID, "error", err)
		return cnBalanceNoChange
	}
	if state == nil || !a.workBuddyEnabled("auto_balance") || state.BalanceError != "" || state.ProfileError != "" || state.RefreshError != "" || state.Credits == nil {
		return cnBalanceNoChange
	}
	c := state.Credits
	if c.Unlimited {
		return s.applyBalanceResult(ctx, a, &CNProviderBalanceResult{Available: true}, 0)
	}
	return s.applyBalanceResult(ctx, a, &CNProviderBalanceResult{Balance: c.Remaining, Available: c.Remaining > 0, Currency: "credits"}, 0)
}
