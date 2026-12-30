package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type universalStoreStub struct {
	GroupRepository
	saved []UniversalModel
}

func (s *universalStoreStub) UniversalSelection(context.Context) (UniversalSelection, error) {
	return UniversalSelection{ID: 7}, nil
}

func (s *universalStoreStub) ReplaceUniversal(_ context.Context, id int64, models []UniversalModel) (int64, error) {
	s.saved = models
	return id, nil
}

type universalAccountsStub struct{ AccountRepository }

func (universalAccountsStub) ListSchedulable(context.Context) ([]Account, error) {
	return []Account{{ID: 3, Platform: PlatformDeepseek, Status: StatusActive, Schedulable: true}}, nil
}

func TestUniversalSelectionValidation(t *testing.T) {
	store := &universalStoreStub{}
	s := &adminServiceImpl{groupRepo: store, accountRepo: universalAccountsStub{}}
	ctx := context.Background()
	for _, input := range []UniversalSelection{{ID: 7}, {ID: 7, Models: []string{"WB_forged"}}, {Models: []string{"DS_deepseek-flash"}}} {
		_, err := s.UniversalGroup(ctx, &input)
		require.Error(t, err)
		require.Empty(t, store.saved)
	}
	out, err := s.UniversalGroup(ctx, &UniversalSelection{ID: 7, Models: []string{"DS_deepseek-flash"}})
	require.NoError(t, err)
	require.Equal(t, int64(7), out.ID)
	require.Len(t, store.saved, 1)
	require.Equal(t, []int64{3}, store.saved[0].Accounts)
	require.Equal(t, "deepseek-flash", store.saved[0].Model)
}

func TestUniversalModels(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range domain.ConcretePlatformIDs() {
		prefix := universalPrefixes[p]
		require.NotEmpty(t, prefix, p)
		require.False(t, seen[prefix])
		seen[prefix] = true
	}
	makeAccount := func(id int64, p string) Account {
		return Account{ID: id, Platform: p, Type: "apikey", Status: StatusActive, Schedulable: true, Credentials: map[string]any{"model_mapping": map[string]any{"DeepSeek": "upstream"}}}
	}
	disabled := makeAccount(4, "openai")
	disabled.Schedulable = false
	synthetic := makeAccount(5, "openai")
	synthetic.Extra = map[string]any{"synthetic_ui_test": true}
	cn := makeAccount(1, "workbuddy")
	global := makeAccount(6, "workbuddy")
	global.Credentials["account_mode"] = "global"
	models, n := universalCandidates([]Account{cn, makeAccount(2, "deepseek"), makeAccount(3, "workbuddy"), disabled, synthetic, global})
	require.Zero(t, n)
	require.Len(t, models, 3)
	require.Equal(t, "DS_DeepSeek", models[0].Public)
	require.Equal(t, "WB_DeepSeek_cn", models[1].Public)
	require.Equal(t, "WB_DeepSeek_gl", models[2].Public)
	require.Equal(t, []int64{6}, models[2].Accounts)
	for _, m := range models[1:] {
		ctx := WithCompositeRouteDecision(context.Background(), CompositeRouteDecision{
			Matched: true, PublicModel: m.Public, UpstreamModel: m.Model, TargetPlatform: m.Platform,
		})
		require.Equal(t, m.Public == "WB_DeepSeek_cn", matchesWorkBuddyRegion(ctx, &cn))
		require.Equal(t, m.Public == "WB_DeepSeek_gl", matchesWorkBuddyRegion(ctx, &global))
	}
	require.Equal(t, "DeepSeek", models[1].Model)
	require.Equal(t, []int64{1, 3}, models[1].Accounts)
	allow := GroupModelAllowlist{Enabled: true, Models: []string{models[1].Public}}
	require.True(t, allow.Allows("WB_DeepSeek_cn"))
	require.False(t, allow.Allows("WB_DeepSeek_gl"))
	require.False(t, allow.Allows("DS_DeepSeek"))
	require.False(t, allow.Allows("DeepSeek"))
}
