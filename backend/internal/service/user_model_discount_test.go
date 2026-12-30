//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

type discountTestStore struct {
	UserRepository
	APIKeyAuthCacheInvalidator
	policies    map[int64]*UserModelDiscount
	invalidated int64
}

func (r *discountTestStore) InvalidateAuthCacheByUserID(_ context.Context, id int64) {
	r.invalidated = id
}
func (r *discountTestStore) GetModelDiscount(_ context.Context, id int64) (*UserModelDiscount, error) {
	return r.policies[id], nil
}
func (r *discountTestStore) SetModelDiscount(_ context.Context, id int64, d *UserModelDiscount) error {
	r.policies[id] = d
	return nil
}

func TestUserModelDiscountIsolation(t *testing.T) {
	ctx := context.Background()
	repo := &discountTestStore{policies: map[int64]*UserModelDiscount{}}
	s := &UserService{userRepo: repo, authCacheInvalidator: repo}
	d := DefaultModelDiscount()
	d.Enabled = true
	d.Windows = []DiscountWindow{{"08:00", "10:00"}}
	d.Models = []string{"my-model"}
	require.NoError(t, s.SaveModelDiscount(ctx, 42, d))
	require.Equal(t, int64(42), repo.invalidated)
	other, err := s.ModelDiscount(ctx, 43, false)
	require.NoError(t, err)
	require.False(t, other.Enabled)
	require.Empty(t, other.Models)
	view, err := s.ModelDiscount(ctx, 42, false)
	require.NoError(t, err)
	require.True(t, view.Enabled)
	require.Equal(t, .5, view.Multiplier)
	cost := &CostBreakdown{TotalCost: 2, ActualCost: 6}
	log := &UsageLog{RequestedModel: "my-model", RateMultiplier: 3}
	user := &User{ID: 42, ModelDiscount: repo.policies[42]}
	key := &APIKey{ID: 1, User: user}
	applyModelDiscount(key, log, cost, time.Date(2026, 1, 1, 8, 0, 0, 0, timezone.Location()))
	cmd := buildUsageBillingCommand("discount", log, &postUsageBillingParams{User: user, APIKey: key, Account: &Account{ID: 5}, Cost: cost, IsSubscriptionBill: true, Subscription: &UserSubscription{ID: 6}})
	require.Equal(t, 3.0, cmd.SubscriptionCost)
	require.Zero(t, cmd.BalanceCost)
	require.Equal(t, 2.0, cost.TotalCost)
	d.Enabled = false
	require.NoError(t, s.SaveModelDiscount(ctx, 42, d))
	view, err = s.ModelDiscount(ctx, 42, false)
	require.NoError(t, err)
	require.Empty(t, view.Models)
	view, err = s.ModelDiscount(ctx, 42, true)
	require.NoError(t, err)
	require.Equal(t, d.Models, view.Models)
}

func TestUserModelDiscountWindows(t *testing.T) {
	d := DefaultModelDiscount()
	d.Enabled = true
	d.Windows = []DiscountWindow{{"23:00", "03:00"}, {"01:00", "02:00"}, {"08:00", "09:00"}}
	d.Models = []string{" model ", "model"}
	require.NoError(t, d.normalize())
	require.Equal(t, []string{"model"}, d.Models)
	for _, tc := range []struct {
		hour int
		want float64
	}{{22, 1}, {23, .5}, {0, .5}, {1, .5}, {3, 1}, {8, .5}, {9, 1}} {
		at := time.Date(2026, 1, 1, tc.hour, 0, 0, 0, timezone.Location()).UTC()
		require.Equal(t, tc.want, d.factor("model", at))
		require.Equal(t, 1.0, d.factor("model-pro", at))
	}
	for _, window := range []DiscountWindow{{"24:00", "01:00"}, {"12:00", "12:00"}, {"00:60", "23:01"}} {
		d.Windows = []DiscountWindow{window}
		require.Error(t, d.normalize())
	}
	d.Windows = []DiscountWindow{{"11:00", "13:00"}}
	for _, rate := range []float64{0, -1, 1.1} {
		d.Multiplier = rate
		require.Error(t, d.normalize())
	}
	d.Multiplier = .25
	d.Models = []string{"*"}
	require.Error(t, d.normalize())
}

func TestUserModelDiscountSettlement(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 12, 30, 0, 0, timezone.Location())
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			d := &UserModelDiscount{Enabled: true, Multiplier: .25, Windows: []DiscountWindow{{"12:00", "13:00"}}, Models: []string{"alias"}}
			key := &APIKey{ID: 101, UserID: 1, User: &User{ID: 1, ModelDiscount: d}, GroupID: i64p(14), Group: &Group{ID: 14, Platform: platform, RateMultiplier: 2, SubscriptionType: SubscriptionTypeSubscription, PeakRateEnabled: true, PeakStart: "12:00", PeakEnd: "13:00", PeakRateMultiplier: 3}}
			auth := &APIKeyService{}
			key = auth.snapshotToAPIKey("test", auth.snapshotFromAPIKey(ctx, key))
			require.Equal(t, d, key.User.ModelDiscount)
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			users := &openAIRecordUsageUserRepoStub{}
			subs := &openAIRecordUsageSubRepoStub{}
			account := &Account{ID: 222, Platform: platform}
			fields := ChannelUsageFields{OriginalModel: "alias"}
			if platform == PlatformOpenAI {
				s := newOpenAIRecordUsageServiceForTest(logs, users, subs, nil)
				s.resolver = newOpenAITokenImageChannelPricingResolverForTest(t, 14, "gpt-5.1")
				err := s.RecordUsage(ctx, &OpenAIRecordUsageInput{APIKey: key, User: key.User, Account: account, PricingAt: at, ChannelUsageFields: fields, Result: &OpenAIForwardResult{RequestID: "discount-openai", Model: "gpt-5.1", Usage: OpenAIUsage{InputTokens: 1000, OutputTokens: 500}}})
				require.NoError(t, err)
			} else {
				s := newGatewayRecordUsageServiceForTest(logs, users, subs)
				s.resolver = newOpenAITokenImageChannelPricingResolverForTest(t, 14, "gemini-image")
				err := s.RecordUsage(ctx, &RecordUsageInput{APIKey: key, User: key.User, Account: account, PricingAt: at, ChannelUsageFields: fields, Result: &ForwardResult{RequestID: "discount-generic", Model: "gemini-image", ImageCount: 1, Usage: ClaudeUsage{InputTokens: 1000, OutputTokens: 500, ImageOutputTokens: 100}}})
				require.NoError(t, err)
			}
			log := logs.lastLog
			require.NotNil(t, log)
			require.Equal(t, 1.5, log.RateMultiplier)
			require.Positive(t, log.TotalCost)
			require.InDelta(t, log.TotalCost*1.5, log.ActualCost, 1e-9)
			require.InDelta(t, log.ActualCost, users.lastAmount, 1e-9)
		})
	}
}
