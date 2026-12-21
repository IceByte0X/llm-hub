package router

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"llm-hub/internal/store"
)

// SelectRequest describes routing constraints for an incoming LLM call.
type SelectRequest struct {
	RequestedModel       string
	HasTools             bool
	EstimatedInputTokens int
	PreferredFormat      string // optional hint ("openai" | "anthropic")
	ExcludeProviderIDs   map[string]bool
	ExcludeVendors       map[string]bool
}

// Selection is a leased provider slot ready to execute an upstream request.
type Selection struct {
	Provider     *store.Provider
	ResolvedTier string
	Release      func()
}

// ExhaustedError is returned when no healthy/eligible provider can serve the request.
type ExhaustedError struct {
	StrictZeroCost  bool
	RequestedModel  string
	EarliestResetAt *time.Time
	Reason          string
}

func (e *ExhaustedError) Error() string {
	if e.EarliestResetAt != nil {
		return fmt.Sprintf("%s (earliest reset: %s)", e.Reason, e.EarliestResetAt.Format(time.RFC3339))
	}
	return e.Reason
}

// RuntimeSnapshot exposes live limiter & health state for UI dashboards.
type RuntimeSnapshot struct {
	ActiveConcurrency int    `json:"active_concurrency"`
	CurrentRPM        int    `json:"current_rpm"`
	HealthStatus      string `json:"health_status"` // "healthy" | "busy" | "cooldown" | "exhausted" | "budget_capped" | "expired" | "disabled"
	NextResetAt       string `json:"next_reset_at"`
	NextResetInSec    int64  `json:"next_reset_in_sec"`
	ExpiresInSec      int64  `json:"expires_in_sec,omitempty"`
	ExpiringSoon      bool   `json:"expiring_soon,omitempty"`
	BudgetUsedPct     int    `json:"budget_used_pct,omitempty"`
}

// Router manages tier resolution, least-pressure selection, RPM windows, and concurrency leases.
type Router struct {
	store *store.Store

	mu         sync.Mutex
	active     map[string]int
	rpmWindows map[string][]time.Time
}

// New creates a Router backed by s.
func New(s *store.Store) *Router {
	return &Router{
		store:      s,
		active:     make(map[string]int),
		rpmWindows: make(map[string][]time.Time),
	}
}

// ResolveTierChain maps a requested model name to ordered tiers to search.
// Returns (tierChain, directModelMatch, directProviderID).
func ResolveTierChain(requestedModel string, hasTools bool) (tiers []string, directModel string, directProviderID string) {
	m := strings.TrimSpace(requestedModel)
	lower := strings.ToLower(m)
	if strings.HasPrefix(lower, "provider:") {
		return nil, "", strings.TrimSpace(m[len("provider:"):])
	}
	switch lower {
	case "", "tier-auto", "auto":
		if hasTools {
			return []string{store.TierT2, store.TierT1, store.TierT3}, "", ""
		}
		return []string{store.TierT3, store.TierT2, store.TierT1}, "", ""
	case "tier-t1", "t1":
		return []string{store.TierT1, store.TierT2, store.TierT3}, "", ""
	case "tier-t2", "t2":
		return []string{store.TierT2, store.TierT3, store.TierT1}, "", ""
	case "tier-t3", "t3":
		return []string{store.TierT3, store.TierT2}, "", ""
	default:
		// Direct model name lookup first; if not found, caller may still fall back if desired.
		return nil, m, ""
	}
}

func (r *Router) pruneRPMLocked(providerID string, now time.Time) int {
	win := r.rpmWindows[providerID]
	if len(win) == 0 {
		return 0
	}
	cutoff := now.Add(-time.Minute)
	idx := 0
	for idx < len(win) && !win[idx].After(cutoff) {
		idx++
	}
	if idx > 0 {
		win = append([]time.Time(nil), win[idx:]...)
		r.rpmWindows[providerID] = win
	}
	return len(win)
}

// RuntimeStatus returns live concurrency, RPM, and derived health status for a provider.
func (r *Router) RuntimeStatus(p *store.Provider) RuntimeSnapshot {
	now := r.store.Now()
	nextMid := store.NextMidnightInTZ(now, p.ResetTZ)
	snap := RuntimeSnapshot{
		NextResetAt:    nextMid.Format(time.RFC3339),
		NextResetInSec: int64(math.Max(0, nextMid.Sub(now).Seconds())),
	}
	if p.ExpiresAt != nil {
		rem := int64(p.ExpiresAt.Sub(now).Seconds())
		if rem > 0 {
			snap.ExpiresInSec = rem
			snap.ExpiringSoon = rem <= int64((72 * time.Hour).Seconds())
		}
	}
	if p.TotalTokenLimit > 0 {
		pct := int(math.Round(float64(p.TotalTokens) * 100.0 / float64(p.TotalTokenLimit)))
		if pct > 100 {
			pct = 100
		}
		snap.BudgetUsedPct = pct
	} else if p.TotalReqLimit > 0 {
		pct := int(math.Round(float64(p.TotalRequests) * 100.0 / float64(p.TotalReqLimit)))
		if pct > 100 {
			pct = 100
		}
		snap.BudgetUsedPct = pct
	}

	r.mu.Lock()
	snap.ActiveConcurrency = r.active[p.ID]
	snap.CurrentRPM = r.pruneRPMLocked(p.ID, now)
	r.mu.Unlock()

	if !p.Enabled {
		snap.HealthStatus = "disabled"
		return snap
	}
	if p.ExpiresAt != nil && !now.Before(*p.ExpiresAt) {
		snap.HealthStatus = "expired"
		return snap
	}
	if (p.TotalTokenLimit > 0 && p.TotalTokens >= p.TotalTokenLimit) ||
		(p.TotalReqLimit > 0 && p.TotalRequests >= p.TotalReqLimit) {
		snap.HealthStatus = "budget_capped"
		return snap
	}
	if (p.RPDLimit > 0 && p.DailyRequests >= p.RPDLimit) || (p.TPDLimit > 0 && p.DailyTokens >= p.TPDLimit) {
		snap.HealthStatus = "exhausted"
		return snap
	}
	if p.CooldownUntil != nil && now.Before(*p.CooldownUntil) {
		snap.HealthStatus = "cooldown"
		return snap
	}
	if (p.MaxConcurrency > 0 && snap.ActiveConcurrency >= p.MaxConcurrency) ||
		(p.RPMLimit > 0 && snap.CurrentRPM >= p.RPMLimit) {
		snap.HealthStatus = "busy"
		return snap
	}
	snap.HealthStatus = "healthy"
	return snap
}

// Select acquires the best available provider slot for req.
// Caller MUST invoke Selection.Release() when the upstream call completes.
func (r *Router) Select(req SelectRequest) (*Selection, error) {
	settings := r.store.GetSettings()
	providers := r.store.ListProviders()
	now := r.store.Now()

	tierChain, directModel, directProviderID := ResolveTierChain(req.RequestedModel, req.HasTools)

	r.mu.Lock()
	defer r.mu.Unlock()

	// 1. Direct provider:<id> selection
	if directProviderID != "" {
		for _, p := range providers {
			if p.ID == directProviderID {
				if err := r.checkEligibleLocked(p, req, settings.StrictZeroCost, now, false); err != nil {
					return nil, r.buildExhaustedErrorLocked(req, providers, settings.StrictZeroCost, now, err.Error())
				}
				return r.leaseLocked(p, p.Tier, now), nil
			}
		}
		return nil, &ExhaustedError{
			StrictZeroCost: settings.StrictZeroCost,
			RequestedModel: req.RequestedModel,
			Reason:         fmt.Sprintf("未找到指定模型节点 %q", directProviderID),
		}
	}

	// 2. Direct upstream model name selection (e.g. "gemini-2.5-flash" or "qwen/qwen3-coder:free")
	if directModel != "" {
		var matches []*store.Provider
		for _, p := range providers {
			if strings.EqualFold(p.Model, directModel) || strings.EqualFold(p.ID, directModel) || strings.EqualFold(p.Name, directModel) {
				if r.checkEligibleLocked(p, req, settings.StrictZeroCost, now, false) == nil {
					matches = append(matches, p)
				}
			}
		}
		if len(matches) > 0 {
			best := r.pickLeastPressuredLocked(matches, req.PreferredFormat, now)
			return r.leaseLocked(best, best.Tier, now), nil
		}
		// If direct model isn't found in pool or is unavailable, report cleanly.
		return nil, r.buildExhaustedErrorLocked(req, providers, settings.StrictZeroCost, now, fmt.Sprintf("模型 %q 当前无可用节点", directModel))
	}

	// 3. Virtual tier routing with ordered fallback chain.
	// In strict_zero_cost=true, paid providers are strictly forbidden.
	for _, tier := range tierChain {
		candidates := r.filterCandidatesLocked(providers, tier, req, settings.StrictZeroCost, now, true)
		if len(candidates) > 0 {
			best := r.pickLeastPressuredLocked(candidates, req.PreferredFormat, now)
			return r.leaseLocked(best, tier, now), nil
		}
	}

	// If request had tools and zero tool_capable providers were healthy, do NOT silently send tools to broken models
	// unless no tool_capable providers exist at all AND user is not in strict mode.
	if req.HasTools {
		hasAnyToolCapable := false
		for _, p := range providers {
			if p.Enabled && p.ToolCapable && (!settings.StrictZeroCost || !p.IsPaid) {
				hasAnyToolCapable = true
				break
			}
		}
		if !hasAnyToolCapable {
			for _, tier := range tierChain {
				candidates := r.filterCandidatesLocked(providers, tier, req, settings.StrictZeroCost, now, false)
				if len(candidates) > 0 {
					best := r.pickLeastPressuredLocked(candidates, req.PreferredFormat, now)
					return r.leaseLocked(best, tier, now), nil
				}
			}
		}
	}

	return nil, r.buildExhaustedErrorLocked(req, providers, settings.StrictZeroCost, now, "")
}

func (r *Router) filterCandidatesLocked(providers []*store.Provider, tier string, req SelectRequest, strictZeroCost bool, now time.Time, enforceTools bool) []*store.Provider {
	var out []*store.Provider
	for _, p := range providers {
		if p.Tier != tier {
			continue
		}
		if r.checkEligibleLocked(p, req, strictZeroCost, now, enforceTools) == nil {
			out = append(out, p)
		}
	}
	return out
}

func (r *Router) checkEligibleLocked(p *store.Provider, req SelectRequest, strictZeroCost bool, now time.Time, enforceTools bool) error {
	if !p.Enabled {
		return fmt.Errorf("provider %s disabled", p.ID)
	}
	if strictZeroCost && p.IsPaid {
		return fmt.Errorf("provider %s is paid and strict_zero_cost is active", p.ID)
	}
	if req.ExcludeProviderIDs != nil && req.ExcludeProviderIDs[p.ID] {
		return fmt.Errorf("provider %s excluded", p.ID)
	}
	if req.ExcludeVendors != nil && req.ExcludeVendors[strings.ToLower(p.Vendor)] {
		return fmt.Errorf("vendor %s excluded", p.Vendor)
	}
	if enforceTools && req.HasTools && !p.ToolCapable {
		return fmt.Errorf("provider %s is not tool_capable", p.ID)
	}
	if req.EstimatedInputTokens > 0 && p.ContextWindowK > 0 {
		// Keep 10% headroom for system/output
		maxInput := int(float64(p.ContextWindowK*1000) * 0.92)
		if req.EstimatedInputTokens > maxInput {
			return fmt.Errorf("input tokens %d exceed context window %dk", req.EstimatedInputTokens, p.ContextWindowK)
		}
	}
	if p.ExpiresAt != nil && !now.Before(*p.ExpiresAt) {
		return fmt.Errorf("provider %s expired at %s", p.ID, p.ExpiresAt.Format(time.RFC3339))
	}
	if p.TotalTokenLimit > 0 && p.TotalTokens >= p.TotalTokenLimit {
		return fmt.Errorf("provider %s lifetime token budget capped (%d/%d)", p.ID, p.TotalTokens, p.TotalTokenLimit)
	}
	if p.TotalReqLimit > 0 && p.TotalRequests >= p.TotalReqLimit {
		return fmt.Errorf("provider %s lifetime request budget capped (%d/%d)", p.ID, p.TotalRequests, p.TotalReqLimit)
	}
	if p.CooldownUntil != nil && now.Before(*p.CooldownUntil) {
		return fmt.Errorf("provider %s in cooldown until %s", p.ID, p.CooldownUntil.Format(time.RFC3339))
	}
	if p.RPDLimit > 0 && p.DailyRequests >= p.RPDLimit {
		return fmt.Errorf("provider %s RPD exhausted", p.ID)
	}
	if p.TPDLimit > 0 && p.DailyTokens >= p.TPDLimit {
		return fmt.Errorf("provider %s TPD exhausted", p.ID)
	}
	if p.MaxConcurrency > 0 && r.active[p.ID] >= p.MaxConcurrency {
		return fmt.Errorf("provider %s concurrency full (%d/%d)", p.ID, r.active[p.ID], p.MaxConcurrency)
	}
	if p.RPMLimit > 0 && r.pruneRPMLocked(p.ID, now) >= p.RPMLimit {
		return fmt.Errorf("provider %s RPM full", p.ID)
	}
	return nil
}

// pickLeastPressuredLocked ranks candidates by free-first, utilization pressure, and priority so free quotas spread evenly.
func (r *Router) pickLeastPressuredLocked(candidates []*store.Provider, preferredFormat string, now time.Time) *store.Provider {
	type scored struct {
		p     *store.Provider
		score float64
	}
	items := make([]scored, 0, len(candidates))
	for _, p := range candidates {
		rpm := r.pruneRPMLocked(p.ID, now)
		conc := r.active[p.ID]

		// Compute normalized pressure [0.0 .. 1.0]
		var pressure float64
		var count float64
		if p.RPMLimit > 0 {
			pressure += float64(rpm) / float64(p.RPMLimit)
			count++
		}
		if p.RPDLimit > 0 {
			pressure += float64(p.DailyRequests) / float64(p.RPDLimit)
			count++
		}
		if p.TPDLimit > 0 {
			pressure += float64(p.DailyTokens) / float64(p.TPDLimit)
			count++
		}
		if p.MaxConcurrency > 0 {
			pressure += float64(conc) / float64(p.MaxConcurrency)
			count++
		} else if conc > 0 {
			pressure += math.Min(0.8, float64(conc)*0.15)
			count++
		}
		avgPressure := 0.0
		if count > 0 {
			avgPressure = pressure / count
		}

		// Lower score is better.
		score := avgPressure * 100.0
		// Strongly prefer free providers over paid providers even when strict_zero_cost=false.
		if p.IsPaid {
			score += 500.0
		}
		// Priority bonus (typical priority 0..100, gentle weight so load still spreads as quota fills).
		score -= float64(p.Priority) * 0.25
		// Expiry-First Boost: prioritize burning free promo credits expiring within 72h so they never go to waste.
		if !p.IsPaid && p.ExpiresAt != nil && p.ExpiryBoost {
			rem := p.ExpiresAt.Sub(now)
			if rem > 0 && rem <= 24*time.Hour {
				score -= 45.0
			} else if rem > 0 && rem <= 72*time.Hour {
				score -= 25.0
			}
		}
		// Mildly deprioritize models that failed the anti-quantization/IQ quality check.
		if p.LastProbe != nil && p.LastProbe.QualityCheck != nil && !p.LastProbe.QualityCheck.Passed {
			score += 30.0
		}
		// Small bonus for native format match (avoids Anthropic<->OpenAI translation overhead when both exist).
		if preferredFormat != "" && strings.EqualFold(p.Format, preferredFormat) {
			score -= 3.0
		}
		// Slight penalty for recent soft failure (1 failure before soft breaker trips).
		score += float64(p.ConsecutiveFailures) * 15.0
		// Spread ties slightly by daily requests so fresh vendors get picked evenly.
		score += float64(p.DailyRequests) * 0.05

		items = append(items, scored{p: p, score: score})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].score != items[j].score {
			return items[i].score < items[j].score
		}
		return items[i].p.ID < items[j].p.ID
	})
	return items[0].p
}

func (r *Router) leaseLocked(p *store.Provider, resolvedTier string, now time.Time) *Selection {
	r.active[p.ID]++
	r.rpmWindows[p.ID] = append(r.rpmWindows[p.ID], now)
	var once sync.Once
	providerID := p.ID
	return &Selection{
		Provider:     p,
		ResolvedTier: resolvedTier,
		Release: func() {
			once.Do(func() {
				r.mu.Lock()
				if r.active[providerID] > 0 {
					r.active[providerID]--
				}
				r.mu.Unlock()
			})
		},
	}
}

func (r *Router) buildExhaustedErrorLocked(req SelectRequest, providers []*store.Provider, strictZeroCost bool, now time.Time, customReason string) *ExhaustedError {
	var earliest *time.Time
	freeCount := 0
	enabledCount := 0

	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		enabledCount++
		if strictZeroCost && p.IsPaid {
			continue
		}
		if !p.IsPaid {
			freeCount++
		}
		// Candidate reset time: cooldown_until if set in future, else next midnight in reset_tz
		var resetAt time.Time
		if p.CooldownUntil != nil && now.Before(*p.CooldownUntil) {
			resetAt = *p.CooldownUntil
		} else {
			resetAt = store.NextMidnightInTZ(now, p.ResetTZ)
		}
		if earliest == nil || resetAt.Before(*earliest) {
			t := resetAt
			earliest = &t
		}
	}

	reason := customReason
	if reason == "" {
		if enabledCount == 0 {
			reason = "当前模型池中没有任何已启用的节点，请先在「免费额度雷达」或「模型池管理」中添加节点"
		} else if strictZeroCost {
			if freeCount == 0 {
				reason = "已开启「严格零成本」模式，但当前没有已启用的免费节点"
			} else if earliest != nil {
				reason = fmt.Sprintf("严格零成本模式：当前档位所有免费节点额度已用尽或处于冷却，最早重置时间 %s", earliest.In(store.LoadLocation(store.TZShanghai)).Format("2006-01-02 15:04:05 MST"))
			} else {
				reason = "严格零成本模式：当前没有可用的免费节点"
			}
		} else {
			reason = "当前请求档位及降级链路均无可用节点（可能处于冷却、并发满载或不支持工具调用）"
		}
	}

	return &ExhaustedError{
		StrictZeroCost:  strictZeroCost,
		RequestedModel:  req.RequestedModel,
		EarliestResetAt: earliest,
		Reason:          reason,
	}
}
