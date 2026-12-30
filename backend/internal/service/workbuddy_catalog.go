package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/tidwall/gjson"
)

// Keep both attempts within the admin client's 30s budget. Never switch domains,
// bypass the account proxy or replay auth failures.
func (s *AccountTestService) readWorkBuddyCatalog(req *http.Request, account *Account) ([]byte, error) {
	if account.ProxyID != nil && (account.Proxy == nil || account.Proxy.ID != *account.ProxyID || upstreamModelsProxyURL(account) == "") {
		return nil, newUpstreamModelSyncConfigError("WorkBuddy：账号代理不可用，请检查代理配置", nil)
	}
	ctx := req.Context()
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, newUpstreamModelSyncUpstreamError("WorkBuddy：同步请求已取消或超时", err)
		}
		call, stop := context.WithTimeout(ctx, 9*time.Second)
		body, err := s.readUpstreamModelsResponse(req.Clone(call), account)
		stop()
		if err == nil {
			if gjson.ValidBytes(body) {
				if code := gjson.GetBytes(body, "code").Int(); code != 0 {
					return nil, newUpstreamModelSyncUpstreamError(fmt.Sprintf("WorkBuddy /v3/config：业务码 %d，请检查账号授权与区域", code), nil)
				}
				catalog, parseErr := workBuddyModelCatalog(body)
				if parseErr != nil {
					return nil, newUpstreamModelSyncUpstreamError("WorkBuddy /v3/config：未找到模型目录，请检查账号权限或上游响应格式", parseErr)
				}
				return catalog, nil
			}
			err = newUpstreamModelSyncUpstreamError("WorkBuddy /v3/config：返回的不是完整 JSON，请检查服务器出口或代理", io.ErrUnexpectedEOF)
		}
		status := upstreamModelSyncStatusCode(err)
		var netErr net.Error
		network := errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
		retry := network || status == 408 || status == 502 || status == 503 || status == 504 || status >= 520 && status <= 524
		if attempt == 0 && retry && ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(300 * time.Millisecond):
			}
			continue
		}
		var failure *UpstreamModelSyncError
		if !errors.As(err, &failure) {
			return nil, err
		}
		prefix := "WorkBuddy " + req.URL.Hostname() + "/v3/config"
		switch {
		case status == 401 || status == 403:
			failure.Message = fmt.Sprintf("%s：HTTP %d，请检查授权、区域和账号权限", prefix, status)
		case status == 429:
			failure.Message = prefix + "：HTTP 429，上游限流，请稍后重试"
		case status != 0:
			failure.Message = fmt.Sprintf("%s：上游返回 HTTP %d，请检查服务器出口、代理或上游状态", prefix, status)
		case errors.Is(err, context.DeadlineExceeded) || netErr != nil && netErr.Timeout():
			failure.Message = prefix + "：请求超时，请检查服务器出口或代理"
		case network && !errors.Is(err, io.ErrUnexpectedEOF):
			failure.Message = prefix + "：连接失败，请检查服务器 DNS、TLS 和代理"
		}
		return nil, failure
	}
}
