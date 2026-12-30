package service

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

type DiscountWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type UserModelDiscount struct {
	Enabled    bool             `json:"enabled"`
	Multiplier float64          `json:"multiplier"`
	Windows    []DiscountWindow `json:"windows"`
	Models     []string         `json:"models"`
}

type DiscountView struct {
	UserModelDiscount
	Timezone string `json:"timezone"`
	Active   bool   `json:"active"`
}

type userDiscountStore interface {
	GetModelDiscount(context.Context, int64) (*UserModelDiscount, error)
	SetModelDiscount(context.Context, int64, *UserModelDiscount) error
}

func DefaultModelDiscount() UserModelDiscount {
	return UserModelDiscount{Multiplier: 0.5, Windows: []DiscountWindow{}, Models: []string{}}
}

func (d *UserModelDiscount) normalize() error {
	invalid := infraerrors.BadRequest("INVALID_MODEL_DISCOUNT", "Invalid daily windows, model IDs or discount multiplier")
	if math.IsNaN(d.Multiplier) || d.Multiplier <= 0 || d.Multiplier > 1 || len(d.Windows) > 24 || len(d.Models) > 200 {
		return invalid
	}
	if d.Enabled && (len(d.Windows) == 0 || len(d.Models) == 0) {
		return invalid
	}
	for _, w := range d.Windows {
		start, ok := parseMinutes(w.Start)
		end, valid := parseMinutes(w.End)
		if !ok || !valid || len(w.Start) != 5 || len(w.End) != 5 || start == end {
			return invalid
		}
	}
	seen := map[string]bool{}
	models := make([]string, 0, len(d.Models))
	for _, raw := range d.Models {
		model := strings.TrimSpace(raw)
		if model == "" || len(model) > 256 || strings.ContainsAny(model, "*\r\n\x00") {
			return invalid
		}
		if !seen[model] {
			models = append(models, model)
			seen[model] = true
		}
	}
	d.Models = models
	if d.Windows == nil {
		d.Windows = []DiscountWindow{}
	}
	return nil
}

func (d *UserModelDiscount) active(at time.Time) bool {
	if d == nil || !d.Enabled {
		return false
	}
	local := at.In(timezone.Location())
	minute := local.Hour()*60 + local.Minute()
	for _, w := range d.Windows {
		start, ok := parseMinutes(w.Start)
		end, valid := parseMinutes(w.End)
		if !ok || !valid {
			continue
		}
		if (start < end && minute >= start && minute < end) || (start > end && (minute >= start || minute < end)) {
			return true
		}
	}
	return false
}

// Match only the public model before any channel/account mapping. Overlaps never stack.
func (d *UserModelDiscount) factor(model string, at time.Time) float64 {
	if !d.active(at) || !(d.Multiplier > 0 && d.Multiplier <= 1) {
		return 1
	}
	model = strings.TrimSpace(model)
	for _, id := range d.Models {
		if model != "" && id == model {
			return d.Multiplier
		}
	}
	return 1
}

func modelDiscountFactor(key *APIKey, original, fallback string, at time.Time) float64 {
	if key == nil || key.User == nil {
		return 1
	}
	if original == "" {
		original = fallback
	}
	return key.User.ModelDiscount.factor(original, at)
}

// Only affect what the user pays. Keep the list price and upstream account cost intact.
func applyModelDiscount(key *APIKey, log *UsageLog, cost *CostBreakdown, at time.Time) {
	if cost == nil || log == nil {
		return
	}
	factor := modelDiscountFactor(key, log.RequestedModel, log.Model, at)
	if factor == 1 {
		return
	}
	cost.ActualCost *= factor
	log.ActualCost = cost.ActualCost
	log.RateMultiplier *= factor
}

type discountContextKey struct{}

func WithModelDiscount(ctx context.Context, policy *UserModelDiscount) context.Context {
	if policy == nil || !policy.Enabled {
		return ctx
	}
	return context.WithValue(ctx, discountContextKey{}, policy)
}

func profitDiscountFactor(ctx context.Context, at time.Time) float64 {
	policy, _ := ctx.Value(discountContextKey{}).(*UserModelDiscount)
	model, _ := ctx.Value(ctxkey.RequestedPublicModel).(string)
	if model == "" {
		model, _ = ctx.Value(ctxkey.Model).(string)
	}
	return policy.factor(model, at)
}

func (s *UserService) ModelDiscount(ctx context.Context, id int64, admin bool) (*DiscountView, error) {
	store, ok := s.userRepo.(userDiscountStore)
	if !ok {
		return nil, infraerrors.InternalServer("DISCOUNT_UNAVAILABLE", "Discount service unavailable")
	}
	d, err := store.GetModelDiscount(ctx, id)
	if err != nil {
		return nil, err
	}
	policy := DefaultModelDiscount()
	if d != nil && (admin || d.Enabled) {
		policy = *d
	}
	return &DiscountView{UserModelDiscount: policy, Timezone: timezone.Location().String(), Active: policy.active(timezone.Now())}, nil
}

func (s *UserService) SaveModelDiscount(ctx context.Context, id int64, d UserModelDiscount) error {
	if err := d.normalize(); err != nil {
		return err
	}
	store, ok := s.userRepo.(userDiscountStore)
	if !ok {
		return infraerrors.InternalServer("DISCOUNT_UNAVAILABLE", "Discount service unavailable")
	}
	if err := store.SetModelDiscount(ctx, id, &d); err != nil {
		return err
	}
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, id)
	}
	return nil
}
