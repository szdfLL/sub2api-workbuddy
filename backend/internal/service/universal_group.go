package service

import (
	"context"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type UniversalModel struct {
	Public    string  `json:"public_model"`
	Platform  string  `json:"platform"`
	Model     string  `json:"model"`
	Estimated bool    `json:"estimated"`
	Accounts  []int64 `json:"-"`
}
type UniversalSelection struct {
	ID     int64    `json:"group_id"`
	Models []string `json:"models"`
}
type UniversalCatalog struct {
	UniversalSelection
	Candidates []UniversalModel `json:"candidates"`
	Unknown    int              `json:"unknown_accounts"`
}
type UniversalGroupStore interface {
	UniversalSelection(context.Context) (UniversalSelection, error)
	ReplaceUniversal(context.Context, int64, []UniversalModel) (int64, error)
}

var universalPrefixes = map[string]string{
	"anthropic": "ANT", "openai": "OAI", "gemini": "GEM", "antigravity": "AG", "grok": "XAI",
	"kimi": "KM", "zhipu": "GLM", "deepseek": "DS", "minimax": "MM", "opencode_go": "OC",
	"typesafe": "TS", "command_code": "CC", "cline": "CL", "ollama_cloud": "OL", "workbuddy": "WB",
}

func universalDefaults(platform string) []string {
	switch platform {
	case "deepseek":
		return deepseekServableModels
	case "kimi":
		return strings.Fields("kimi-k3.1-pro kimi-k3.1-pro-highspeed kimi-k3 kimi-k2.7-code kimi-k2.7-code-highspeed kimi-k2.6")
	case "zhipu":
		return strings.Fields("glm-5.4 glm-5.3-flashx glm-5.3-flash glm-5.3 glm-5.2")
	case "minimax":
		return strings.Fields("minimax-m4 minimax-m4-highspeed minimax-m3 minimax-m2.7 minimax-m2.7-highspeed")
	case "command_code", "cline":
		return nil
	default:
		return defaultModelsListCandidateIDs(platform)
	}
}

func workBuddyRegionSuffix(a *Account) string {
	switch a.GetCredential("account_mode") {
	case "", "cn":
		return "_cn"
	case "global":
		return "_gl"
	default:
		return ""
	}
}

// Route aliases are resolved before scheduling. Check the original public
// name against the resolved mapping key, not the vendor's model ID.
func matchesWorkBuddyRegion(ctx context.Context, a *Account) bool {
	if a == nil || a.Platform != PlatformWorkBuddy {
		return true
	}
	public, ok := RequestedPublicModelFromContext(ctx)
	if !ok || !strings.HasPrefix(public, "WB_") {
		return true
	}
	model, ok := ResolvedUpstreamModelFromContext(ctx)
	if !ok {
		return true
	}
	base := "WB_" + model
	if public != base+"_cn" && public != base+"_gl" {
		return true
	}
	return public == base+workBuddyRegionSuffix(a)
}

func universalCandidates(accounts []Account) ([]UniversalModel, int) {
	rows := map[string]*UniversalModel{}
	unknown := 0
	for i := range accounts {
		a := &accounts[i]
		prefix := universalPrefixes[a.Platform]
		if prefix == "" || !domain.IsConcretePlatform(a.Platform) || !a.IsSchedulable() || a.IsCredentialShadow() || a.IsSyntheticUITest() {
			continue
		}
		suffix := ""
		if a.Platform == PlatformWorkBuddy {
			suffix = workBuddyRegionSuffix(a)
			if suffix == "" {
				unknown++
				continue
			}
		}
		ids := map[string]bool{}
		wildcard := false
		for k := range a.GetModelMapping() {
			if strings.Contains(k, "*") {
				wildcard = true
				continue
			}
			ids[k] = true
		}
		for _, k := range a.GetConfiguredAllowedModels() {
			ids[k] = true
		}
		if len(ids) == 0 || wildcard {
			if snapshot := a.GetUpstreamModelMetadataSnapshot(); snapshot != nil {
				for k := range snapshot.Models {
					ids[k] = true
				}
			}
		}
		estimated := len(ids) == 0
		if estimated {
			for _, k := range universalDefaults(a.Platform) {
				ids[k] = true
			}
		}
		found := false
		for k := range ids {
			k = strings.TrimSpace(k)
			alias := prefix + "_" + k + suffix
			if k == "" || len(alias) > 200 || strings.ContainsAny(k, "*\r\n\x00") || !a.IsModelSupported(k) {
				continue
			}
			found = true
			key := strings.ToLower(alias)
			row := rows[key]
			if row == nil {
				row = &UniversalModel{Public: alias, Model: k, Platform: a.Platform, Estimated: estimated}
				rows[key] = row
			}
			if alias < row.Public {
				row.Public = alias
				row.Model = k
			}
			row.Estimated = row.Estimated && estimated
			row.Accounts = append(row.Accounts, a.ID)
		}
		if !found {
			unknown++
		}
	}
	result := make([]UniversalModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, *row)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Public < result[j].Public })
	return result, unknown
}

func (s *adminServiceImpl) UniversalGroup(ctx context.Context, input *UniversalSelection) (*UniversalCatalog, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, infraerrors.New(403, "ADMIN_REQUIRED", "Full administrator required")
	}
	if err := s.ValidateSimpleModeGroupOperation(AdminGroupOperationCompositeRoute); err != nil {
		return nil, err
	}
	store, ok := s.groupRepo.(UniversalGroupStore)
	if !ok {
		return nil, infraerrors.New(503, "STORE_UNAVAILABLE", "Universal groups unavailable")
	}
	current, err := store.UniversalSelection(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := s.accountRepo.ListSchedulable(ctx)
	if err != nil {
		return nil, err
	}
	candidates, unknown := universalCandidates(accounts)
	out := &UniversalCatalog{current, candidates, unknown}
	if input == nil {
		return out, nil
	}
	wanted := map[string]bool{}
	for _, name := range input.Models {
		wanted[name] = true
	}
	var selected []UniversalModel
	for _, m := range candidates {
		if wanted[m.Public] {
			selected = append(selected, m)
		}
	}
	if len(selected) == 0 || len(selected) != len(wanted) || input.ID != current.ID {
		return nil, infraerrors.New(400, "INVALID_UNIVERSAL_SELECTION", "Select available models and refresh the catalog")
	}
	id, err := store.ReplaceUniversal(ctx, input.ID, selected)
	if err != nil {
		return nil, err
	}
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByGroupID(ctx, id)
	}
	out.UniversalSelection = UniversalSelection{id, input.Models}
	return out, nil
}
