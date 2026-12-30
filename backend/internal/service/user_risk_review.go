package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
)

type RiskRequest struct {
	Model     string    `json:"model"`
	Prompt    string    `json:"prompt"`
	CreatedAt time.Time `json:"created_at"`
}

type RiskRules struct {
	Enabled     bool   `json:"enabled"`
	Days        int    `json:"days" binding:"min=1,max=90"`
	MaxKB       int    `json:"max_kb" binding:"min=1,max=64"`
	ListLimit   int    `json:"list_limit" binding:"min=1,max=200"`
	Description string `json:"description" binding:"max=1000"`
}

type RiskReview struct {
	Rules    RiskRules     `json:"rules"`
	Marked   bool          `json:"marked"`
	Requests []RiskRequest `json:"requests"`
}

type riskReviewStore interface {
	RiskCaptureLimit(context.Context, int64) (int, error)
	RiskRules(context.Context, *RiskRules) (RiskRules, error)
	SaveRiskRequest(context.Context, int64, string, string) error
	ReviewUser(context.Context, int64, *bool) (*RiskReview, error)
	ExpireRiskRequests(context.Context) error
}

func (s *ContentModerationService) RiskRules(ctx context.Context, update *RiskRules, cleanup bool) (RiskRules, error) {
	store, ok := s.repo.(riskReviewStore)
	if !ok {
		return RiskRules{}, errors.New("risk review unavailable")
	}
	if cleanup {
		if err := store.ExpireRiskRequests(ctx); err != nil {
			return RiskRules{}, err
		}
	}
	return store.RiskRules(ctx, update)
}

func (s *ContentModerationService) ReviewUser(ctx context.Context, id int64, mark *bool) (*RiskReview, error) {
	store, ok := s.repo.(riskReviewStore)
	if !ok {
		return nil, errors.New("risk review unavailable")
	}
	return store.ReviewUser(ctx, id, mark)
}

func (s *ContentModerationService) recordRiskRequest(ctx context.Context, input ContentModerationCheckInput) {
	store, ok := s.repo.(riskReviewStore)
	if !ok || input.UserID <= 0 || len(input.Body) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	limit, err := store.RiskCaptureLimit(ctx, input.UserID)
	if err != nil || limit <= 0 {
		return
	}
	content, _ := extractContentModerationInputFast(input.Protocol, input.Body, false, false)
	text := strings.TrimSpace(content.Text)
	if text == "" {
		return
	}
	text = logredact.RedactText(strings.ReplaceAll(text, "\x00", ""))
	if len(text) > limit {
		text = strings.ToValidUTF8(text[:limit-3], "") + "…"
	}
	if err := store.SaveRiskRequest(ctx, input.UserID, logredact.RedactText(input.Model), text); err != nil {
		slog.Warn("risk_review.write_failed", "user_id", input.UserID)
	}
}
