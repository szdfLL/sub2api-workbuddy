package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const (
	workBuddySummaryPath    = "/billing/meter/get-user-resource-summary"
	workBuddyEnterprisePath = "/v2/billing/meter/get-enterprise-user-usage"
	workBuddyStatusPath     = "/v2/billing/meter/checkin-activity-status"
	workBuddyClaimPath      = "/v2/billing/meter/daily-checkin"
	workBuddyRefreshPath    = "/v2/plugin/auth/token/refresh"
)

type workBuddyClient struct {
	svc        *CNProviderQuotaService
	account    *Account
	proxy      string
	uid        string
	loginState string
}

// 只访问按区域固定的官方路径。刷新凭证不经过自定义请求头，不记录响应原文。
func (b workBuddyClient) request(ctx context.Context, path string) (gjson.Result, error) {
	a := b.account
	target, err := cnValidateProbeURL(b.svc.cfg, strings.TrimSuffix(a.workBuddyBaseURL(), "/v2")+path)
	if err != nil {
		return gjson.Result{}, errors.New("WorkBuddy host rejected by URL policy")
	}
	callCtx, cancel := context.WithTimeout(WithHTTPUpstreamRedirectsDisabled(ctx), cnQuotaUpstreamTimeout)
	defer cancel()
	method := http.MethodPost
	var body io.Reader = strings.NewReader("{}")
	if path == "/v2/plugin/account" || path == "/v2/plugin/accounts" || path == wbPollPath || path == wbGlobalProfilePath {
		method, body = http.MethodGet, nil
	}
	req, err := http.NewRequestWithContext(callCtx, method, target, body)
	if err != nil {
		return gjson.Result{}, errors.New("invalid WorkBuddy request")
	}
	a.applyWorkBuddyIdentity(req)
	if b.uid != "" {
		req.Header.Set("X-User-Id", b.uid)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(a.GetCNAPIKey()))
	if path == wbStartPath || path == wbPollPath || path == wbGlobalProfilePath {
		b.loginHeaders(req)
	}
	req.Header.Set("Content-Type", "application/json")
	lang := "zh"
	if a.workBuddyBaseURL() == workBuddyGlobalBase {
		lang = "en"
	}
	req.Header.Set("Accept-Language", lang)
	if strings.HasPrefix(path, "/v2/plugin/") {
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("X-Product", "SaaS")
	}
	if path == workBuddyRefreshPath {
		req.Header.Set("X-Refresh-Token", strings.TrimSpace(a.GetCredential("refresh_token")))
		req.Header.Set("X-Auth-Refresh-Source", "plugin")
	}
	resp, err := b.svc.httpUpstream.Do(req, b.proxy, a.ID, maxInt(1, a.Concurrency))
	if err != nil {
		return gjson.Result{}, errors.New("WorkBuddy request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && !((path == workBuddyClaimPath || path == wbPollPath || b.loginState != "") && resp.StatusCode == http.StatusBadRequest) {
		return gjson.Result{}, fmt.Errorf("WorkBuddy HTTP %d", resp.StatusCode)
	}
	raw, err := readUpstreamResponseBodyLimited(resp.Body, cnQuotaMaxBodyBytes)
	if err != nil || !gjson.ValidBytes(raw) {
		return gjson.Result{}, errors.New("invalid WorkBuddy response")
	}
	result := gjson.ParseBytes(raw)
	code := result.Get("code")
	if (path == wbPollPath && code.Int() == 11217) || (b.loginState != "" && (path == wbGlobalProfilePath || path == "/v2/plugin/account") && code.Int() == 12151) {
		return gjson.Result{}, errWBWaiting
	}
	if resp.StatusCode != http.StatusOK && path != workBuddyClaimPath {
		return gjson.Result{}, fmt.Errorf("WorkBuddy HTTP %d", resp.StatusCode)
	}
	if path == workBuddyClaimPath {
		switch code.Int() {
		case 1001:
			return gjson.Result{}, errWorkBuddyChecked
		case 10001:
			if strings.HasPrefix(result.Get("msg").String(), "今天已签到") {
				return gjson.Result{}, errWorkBuddyChecked
			}
		case 1002, 1003:
			return gjson.Result{}, errWorkBuddyInactive
		}
		if resp.StatusCode != http.StatusOK {
			return gjson.Result{}, fmt.Errorf("WorkBuddy HTTP %d", resp.StatusCode)
		}
	}
	if !code.Exists() || (code.Raw != "0" && code.Raw != `"0"`) {
		return gjson.Result{}, fmt.Errorf("WorkBuddy API error (code %d)", code.Int())
	}
	data := result.Get("data")
	if !data.IsObject() {
		return gjson.Result{}, errors.New("missing WorkBuddy data")
	}
	return data, nil
}

type WorkBuddyCredits struct {
	Total     float64 `json:"total"`
	Remaining float64 `json:"remaining"`
	Used      float64 `json:"used"`
	Unlimited bool    `json:"unlimited,omitempty"`
	Plan      string  `json:"plan,omitempty"`
	Reset     string  `json:"reset,omitempty"`
	Packages  int     `json:"packages,omitempty"`
	FetchedAt int64   `json:"fetched_at"`
}

func workBuddyNumber(v gjson.Result) (float64, bool) {
	f, err := strconv.ParseFloat(v.String(), 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// 汇总才是个人账户当前可用额度；没有有效数据时不能按余额为零停调。
func (b workBuddyClient) credits(ctx context.Context) (*WorkBuddyCredits, error) {
	path := workBuddySummaryPath
	if b.enterprise() {
		path = workBuddyEnterprisePath
	}
	data, err := b.request(ctx, path)
	if err != nil {
		return nil, err
	}
	invalid := errors.New("incomplete WorkBuddy credit data")
	c := &WorkBuddyCredits{FetchedAt: time.Now().Unix()}
	if b.enterprise() {
		limit, ok := workBuddyNumber(data.Get("limitNum"))
		if !ok {
			limit, ok = workBuddyNumber(data.Get("limit_num"))
		}
		if !ok {
			return nil, invalid
		}
		c.Unlimited = limit < 0
		used, ok := workBuddyNumber(data.Get("credit"))
		if alt, valid := workBuddyNumber(data.Get("used_num")); valid && (!ok || used == 0) {
			used, ok = alt, true
		}
		if !ok && !c.Unlimited {
			return nil, invalid
		}
		c.Total, c.Used, c.Remaining = math.Max(0, limit), used, math.Max(0, limit-used)
		c.Reset = data.Get("cycleEndTime").String()
		if c.Reset == "" {
			c.Reset = data.Get("cycleResetTime").String()
		}
		return c, nil
	}
	packs := data.Get("Packages")
	if !packs.IsArray() || len(packs.Array()) == 0 {
		return nil, invalid
	}
	c.Plan = data.Get("SubscriptionPackageCode").String()
	for _, p := range packs.Array() {
		total, tok := workBuddyNumber(p.Get("CycleTotalCapacity"))
		left, lok := workBuddyNumber(p.Get("CycleRemainCapacity"))
		if !tok || !lok || total < 0 {
			return nil, invalid
		}
		c.Total += total
		c.Remaining += left
		c.Packages++
	}
	c.Used = math.Max(0, c.Total-c.Remaining)
	return c, nil
}

func (b workBuddyClient) enterprise() bool {
	return strings.TrimSpace(b.account.GetCredential("workbuddy_enterprise_id")) != ""
}

func (b workBuddyClient) profile(ctx context.Context) (string, string, error) {
	path := "/v2/plugin/account"
	if b.account.workBuddyBaseURL() == workBuddyGlobalBase {
		path = "/v2/plugin/accounts"
	}
	data, err := b.request(ctx, path)
	if err != nil {
		return "", "", err
	}
	accounts := []gjson.Result{data}
	if path == "/v2/plugin/accounts" {
		accounts = data.Get("accounts").Array()
	}
	uid := strings.TrimSpace(b.account.GetCredential("workbuddy_uid"))
	org := strings.TrimSpace(b.account.GetCredential("workbuddy_enterprise_id"))
	var match gjson.Result
	for _, a := range accounts {
		if a.Get("uid").String() == "" || (uid != "" && uid != a.Get("uid").String()) || org != a.Get("enterpriseId").String() {
			continue
		}
		if match.Exists() {
			return "", "", errors.New("multiple WorkBuddy identities; specify UID")
		}
		match = a
	}
	if !match.Exists() {
		return "", "", errors.New("WorkBuddy identity mismatch; check UID and enterprise ID")
	}
	matchedUID := match.Get("uid").String()
	if strings.ContainsAny(matchedUID, "\r\n") {
		return "", "", errors.New("invalid WorkBuddy UID")
	}
	return matchedUID, match.Get("nickname").String(), nil
}

var (
	errWorkBuddyChecked  = errors.New("already checked in")
	errWorkBuddyInactive = errors.New("check-in unavailable")
)

type WorkBuddyCheckin struct {
	Day        string  `json:"day"`
	Status     string  `json:"status"`
	Reward     float64 `json:"reward,omitempty"`
	Streak     int64   `json:"streak,omitempty"`
	Cumulative int64   `json:"cumulative,omitempty"`
}

func workBuddyDay() string {
	return time.Now().In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly)
}

func (b workBuddyClient) checkin(ctx context.Context, claim bool, previous *WorkBuddyCheckin) (*WorkBuddyCheckin, error) {
	if b.enterprise() {
		return nil, errors.New("enterprise accounts do not support check-in")
	}
	status, err := b.request(ctx, workBuddyStatusPath)
	if err != nil {
		return nil, err
	}
	active, done := status.Get("active"), status.Get("today_checked_in")
	out := &WorkBuddyCheckin{Day: workBuddyDay(), Streak: status.Get("streak_days").Int(), Cumulative: status.Get("cumulative_days").Int()}
	switch {
	case done.Type == gjson.True:
		if previous != nil && previous.Day == out.Day && previous.Status == "claimed" {
			return previous, nil
		}
		out.Status = "checked"
	case active.Type == gjson.False:
		out.Status = "inactive"
	case active.Type != gjson.True || done.Type != gjson.False:
		return nil, errors.New("unknown WorkBuddy check-in status")
	case previous != nil && previous.Day == out.Day && previous.Status == "claimed":
		return previous, nil
	case !claim:
		out.Status = "available"
	default:
		result, err := b.request(ctx, workBuddyClaimPath)
		if errors.Is(err, errWorkBuddyChecked) {
			out.Status = "checked"
			return out, nil
		}
		if errors.Is(err, errWorkBuddyInactive) {
			out.Status = "inactive"
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out.Status = "claimed"
		out.Reward = result.Get("credit").Float()
		if out.Reward == 0 {
			out.Reward = result.Get("daily_credit").Float() + result.Get("bonus_credit").Float()
		}
		out.Streak = result.Get("streak_days").Int()
		out.Cumulative = result.Get("cumulative_days").Int()
	}
	return out, nil
}
