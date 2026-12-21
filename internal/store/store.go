package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	currentSchemaVersion = 1
	maxStoredLogs        = 250
	defaultFXRateCNY     = 7.25
)

var (
	ErrNotFound = errors.New("provider not found")
)

// Store manages all persistent LLM Hub configuration, quota counters, and recent logs.
type Store struct {
	mu       sync.RWMutex
	filePath string
	state    State
	nowFunc  func() time.Time
}

// DefaultDataDir returns the OS-appropriate persistent config directory or LLM_HUB_DATA_DIR override.
// macOS: ~/Library/Application Support/LLMHub
// Windows: %APPDATA%\LLMHub
// Linux: ~/.config/llm-hub
func DefaultDataDir() string {
	if env := strings.TrimSpace(os.Getenv("LLM_HUB_DATA_DIR")); env != "" {
		return env
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		if runtime.GOOS == "linux" {
			return filepath.Join(cfgDir, "llm-hub")
		}
		return filepath.Join(cfgDir, "LLMHub")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", ".llm-hub-data")
	}
	return filepath.Join(home, ".llm-hub-data")
}

// New opens or initializes a Store in dataDir.
func New(dataDir string) (*Store, error) {
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := &Store{
		filePath: filepath.Join(dataDir, "state.json"),
		nowFunc:  time.Now,
		state: State{
			Version: currentSchemaVersion,
			Settings: Settings{
				StrictZeroCost: false,
				FXRateCNY:      defaultFXRateCNY,
			},
			Providers: []*Provider{},
			ClientDay: map[string]*ClientDailyStats{},
			Logs:      []RequestLog{},
			Radar:     RadarCache{Models: []DiscoveredModel{}},
		},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetClock overrides the clock (used in tests).
func (s *Store) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn == nil {
		s.nowFunc = time.Now
		return
	}
	s.nowFunc = fn
}

// Now returns the current time from the store's clock.
func (s *Store) Now() time.Time {
	s.mu.RLock()
	fn := s.nowFunc
	s.mu.RUnlock()
	return fn()
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return s.saveLocked()
		}
		return fmt.Errorf("read state file: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return s.saveLocked()
	}
	var loaded State
	if err := json.Unmarshal(data, &loaded); err != nil {
		// Backup corrupted state file rather than losing it silently
		_ = os.WriteFile(s.filePath+".corrupt", data, 0o600)
		return fmt.Errorf("parse state file: %w", err)
	}
	if loaded.Version == 0 {
		loaded.Version = currentSchemaVersion
	}
	if loaded.Settings.FXRateCNY <= 0 {
		loaded.Settings.FXRateCNY = defaultFXRateCNY
	}
	if loaded.Providers == nil {
		loaded.Providers = []*Provider{}
	}
	if loaded.ClientDay == nil {
		loaded.ClientDay = map[string]*ClientDailyStats{}
	}
	if loaded.Logs == nil {
		loaded.Logs = []RequestLog{}
	}
	if loaded.Radar.Models == nil {
		loaded.Radar.Models = []DiscoveredModel{}
	}
	s.state = loaded
	return nil
}

// saveLocked atomically writes state.json using a temp file + rename.
func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	dir := filepath.Dir(s.filePath)
	tmp, err := os.CreateTemp(dir, "state-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp state: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp state: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod temp state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("sync temp state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp state: %w", err)
	}
	if err := os.Rename(tmpName, s.filePath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename state file: %w", err)
	}
	return nil
}

// LoadLocation parses reset_tz ("UTC" or "Asia/Shanghai"), defaulting to UTC.
func LoadLocation(tz string) *time.Location {
	switch strings.TrimSpace(tz) {
	case TZShanghai, "CST", "PRC", "Asia/Beijing":
		loc, err := time.LoadLocation("Asia/Shanghai")
		if err == nil {
			return loc
		}
		return time.FixedZone("Asia/Shanghai", 8*3600)
	default:
		if tz != "" && tz != TZUTC {
			if loc, err := time.LoadLocation(tz); err == nil {
				return loc
			}
		}
		return time.UTC
	}
}

// DateKeyInTZ returns YYYY-MM-DD for t in the provider's timezone.
func DateKeyInTZ(t time.Time, tz string) string {
	return t.In(LoadLocation(tz)).Format("2006-01-02")
}

// NextMidnightInTZ returns the next midnight boundary after t in tz.
func NextMidnightInTZ(t time.Time, tz string) time.Time {
	loc := LoadLocation(tz)
	local := t.In(loc)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, loc)
	return next
}

// EstimateSavedUSD estimates commercial equivalent cost saved for free calls.
// Uses realistic commercial reference pricing per 1M tokens by tier:
//   - t1: $3.00 / 1M input, $15.00 / 1M output (Sonnet/flagship reasoning tier)
//   - t2: $1.25 / 1M input, $5.00 / 1M output (reliable tool-calling worker tier)
//   - t3: $0.30 / 1M input, $1.20 / 1M output (fast recon/summary tier)
func EstimateSavedUSD(tier string, isPaid bool, promptTokens, compTokens int64) float64 {
	if isPaid {
		return 0
	}
	var inPerM, outPerM float64
	switch strings.ToLower(tier) {
	case TierT1:
		inPerM, outPerM = 3.00, 15.00
	case TierT2:
		inPerM, outPerM = 1.25, 5.00
	default:
		inPerM, outPerM = 0.30, 1.20
	}
	return (float64(promptTokens)*inPerM + float64(compTokens)*outPerM) / 1_000_000.0
}

func cloneProvider(p *Provider) *Provider {
	if p == nil {
		return nil
	}
	cp := *p
	if p.CooldownUntil != nil {
		t := *p.CooldownUntil
		cp.CooldownUntil = &t
	}
	if p.ExpiresAt != nil {
		t := *p.ExpiresAt
		cp.ExpiresAt = &t
	}
	if p.LastUsedAt != nil {
		t := *p.LastUsedAt
		cp.LastUsedAt = &t
	}
	if p.LastProbe != nil {
		pr := *p.LastProbe
		if p.LastProbe.QualityCheck != nil {
			qc := *p.LastProbe.QualityCheck
			pr.QualityCheck = &qc
		}
		cp.LastProbe = &pr
	}
	return &cp
}

func normalizeProviderLocked(p *Provider, now time.Time) bool {
	changed := false
	if p.Format == "" {
		p.Format = FormatOpenAI
	}
	if p.Tier == "" {
		p.Tier = TierT2
	}
	p.Tier = strings.ToLower(p.Tier)
	if p.ResetTZ == "" {
		p.ResetTZ = TZUTC
	}
	if p.DialTimeoutMS <= 0 {
		p.DialTimeoutMS = 5000
	}
	if p.ContextWindowK <= 0 {
		p.ContextWindowK = 128
	}
	today := DateKeyInTZ(now, p.ResetTZ)
	if p.DailyDate != today {
		p.DailyDate = today
		p.DailyRequests = 0
		p.DailyPromptTokens = 0
		p.DailyCompTokens = 0
		p.DailyTokens = 0
		// Clear daily-quota cooldown if day rolled over
		if p.CooldownUntil != nil && !now.Before(*p.CooldownUntil) {
			p.CooldownUntil = nil
			p.CooldownReason = ""
		}
		changed = true
	}
	if p.CooldownUntil != nil && !now.Before(*p.CooldownUntil) {
		p.CooldownUntil = nil
		p.CooldownReason = ""
		changed = true
	}
	return changed
}

// NewID generates a compact random identifier with prefix.
func NewID(prefix string) string {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	if prefix == "" {
		return hex.EncodeToString(buf)
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

// GetSettings returns a copy of global settings.
func (s *Store) GetSettings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Settings
}

// UpdateSettings updates global settings and persists atomically.
func (s *Store) UpdateSettings(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.state.Settings)
	if s.state.Settings.FXRateCNY <= 0 {
		s.state.Settings.FXRateCNY = defaultFXRateCNY
	}
	if err := s.saveLocked(); err != nil {
		return s.state.Settings, err
	}
	return s.state.Settings, nil
}

// ListProviders returns deep copies of all providers, rolling daily counters if needed.
func (s *Store) ListProviders() []*Provider {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	dirty := false
	out := make([]*Provider, 0, len(s.state.Providers))
	for _, p := range s.state.Providers {
		if normalizeProviderLocked(p, now) {
			dirty = true
		}
		out = append(out, cloneProvider(p))
	}
	if dirty {
		_ = s.saveLocked()
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Tier != out[j].Tier {
			return out[i].Tier < out[j].Tier
		}
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// GetProvider returns a deep copy of one provider.
func (s *Store) GetProvider(id string) (*Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	for _, p := range s.state.Providers {
		if p.ID == id {
			if normalizeProviderLocked(p, now) {
				_ = s.saveLocked()
			}
			return cloneProvider(p), nil
		}
	}
	return nil, ErrNotFound
}

// CreateProvider adds a new provider to the pool.
func (s *Store) CreateProvider(p *Provider) (*Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	cp := cloneProvider(p)
	if cp.ID == "" {
		cp.ID = NewID("prv")
	}
	cp.BaseURL = strings.TrimRight(strings.TrimSpace(cp.BaseURL), "/")
	cp.Model = strings.TrimSpace(cp.Model)
	cp.Name = strings.TrimSpace(cp.Name)
	if cp.Name == "" {
		cp.Name = cp.Vendor + " / " + cp.Model
	}
	cp.CreatedAt = now
	cp.UpdatedAt = now
	normalizeProviderLocked(cp, now)
	s.state.Providers = append(s.state.Providers, cp)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return cloneProvider(cp), nil
}

// UpdateProvider mutates an existing provider by ID.
func (s *Store) UpdateProvider(id string, fn func(*Provider)) (*Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	for _, p := range s.state.Providers {
		if p.ID == id {
			fn(p)
			p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
			p.Model = strings.TrimSpace(p.Model)
			p.UpdatedAt = now
			normalizeProviderLocked(p, now)
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			return cloneProvider(p), nil
		}
	}
	return nil, ErrNotFound
}

// DeleteProvider removes a provider by ID.
func (s *Store) DeleteProvider(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.state.Providers {
		if p.ID == id {
			s.state.Providers = append(s.state.Providers[:i], s.state.Providers[i+1:]...)
			return s.saveLocked()
		}
	}
	return ErrNotFound
}

// ResetProvider clears circuit breaker, cooldown, and error state for a provider.
// Pass resetDaily=true to zero daily counters; pass optional resetTotal=true to also zero lifetime counters.
func (s *Store) ResetProvider(id string, resetDaily bool, resetTotal ...bool) (*Provider, error) {
	zeroTotal := len(resetTotal) > 0 && resetTotal[0]
	return s.UpdateProvider(id, func(p *Provider) {
		p.ConsecutiveFailures = 0
		p.CooldownUntil = nil
		p.CooldownReason = ""
		p.LastError = ""
		if resetDaily {
			p.DailyRequests = 0
			p.DailyPromptTokens = 0
			p.DailyCompTokens = 0
			p.DailyTokens = 0
		}
		if zeroTotal {
			p.TotalRequests = 0
			p.TotalTokens = 0
		}
	})
}

// RecordSuccess updates provider daily quota, latency, and clears consecutive failures.
func (s *Store) RecordSuccess(providerID string, latencyMS int64, promptTokens, compTokens int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	for _, p := range s.state.Providers {
		if p.ID == providerID {
			normalizeProviderLocked(p, now)
			total := promptTokens + compTokens
			p.DailyRequests++
			p.DailyPromptTokens += promptTokens
			p.DailyCompTokens += compTokens
			p.DailyTokens += total
			p.TotalRequests++
			p.TotalTokens += total
			p.ConsecutiveFailures = 0
			p.LastError = ""
			p.LastLatencyMS = latencyMS
			t := now
			p.LastUsedAt = &t

			// If lifetime budget cap is reached, hard-lock immediately (never resets at midnight).
			if (p.TotalTokenLimit > 0 && p.TotalTokens >= p.TotalTokenLimit) ||
				(p.TotalReqLimit > 0 && p.TotalRequests >= p.TotalReqLimit) {
				if p.TotalTokenLimit > 0 && p.TotalTokens >= p.TotalTokenLimit {
					p.CooldownReason = fmt.Sprintf("总预算防扣费锁触发：累计 Token 已达上限 (%d/%d)，已停用转发以防归零扣费", p.TotalTokens, p.TotalTokenLimit)
				} else {
					p.CooldownReason = fmt.Sprintf("总预算防扣费锁触发：累计请求已达上限 (%d/%d)，已停用转发以防归零扣费", p.TotalRequests, p.TotalReqLimit)
				}
				return s.saveLocked()
			}

			// If RPD or TPD limit is now reached, automatically cooldown until next midnight in reset_tz.
			if (p.RPDLimit > 0 && p.DailyRequests >= p.RPDLimit) ||
				(p.TPDLimit > 0 && p.DailyTokens >= p.TPDLimit) {
				nextMid := NextMidnightInTZ(now, p.ResetTZ)
				p.CooldownUntil = &nextMid
				if p.RPDLimit > 0 && p.DailyRequests >= p.RPDLimit {
					p.CooldownReason = fmt.Sprintf("今日 RPD 额度已用尽 (%d/%d)，等待 %s 零点重置", p.DailyRequests, p.RPDLimit, p.ResetTZ)
				} else {
					p.CooldownReason = fmt.Sprintf("今日 TPD 额度已用尽 (%d/%d)，等待 %s 零点重置", p.DailyTokens, p.TPDLimit, p.ResetTZ)
				}
			}
			return s.saveLocked()
		}
	}
	return ErrNotFound
}

// FailureClass categorizes upstream errors for circuit breaker decisions.
type FailureClass int

const (
	FailureSoft            FailureClass = iota // 429 transient, 5xx, timeout -> trip after 2 failures
	FailureImmediate                           // conn refused, 401, 402, 403, 404 -> trip on 1st failure
	FailureDailyQuota                          // daily quota / credit exhaustion -> cooldown until next midnight in reset_tz
	FailureContentPolicy                       // content filter -> do NOT trip breaker
	FailureBudgetExhausted                     // prepaid credits/balance exhausted -> hard lock when BudgetGuard is active
)

// RecordFailure records an upstream failure according to the breaker policy.
func (s *Store) RecordFailure(providerID string, class FailureClass, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	for _, p := range s.state.Providers {
		if p.ID == providerID {
			normalizeProviderLocked(p, now)
			p.LastError = errMsg
			t := now
			p.LastUsedAt = &t

			switch class {
			case FailureContentPolicy:
				// Do not trip the circuit breaker on content policy rejections.
			case FailureBudgetExhausted:
				p.ConsecutiveFailures++
				if p.BudgetGuard {
					lockUntil := now.Add(365 * 24 * time.Hour)
					p.CooldownUntil = &lockUntil
					p.CooldownReason = "防扣费硬锁已触发：上游提示积分/余额耗尽，已锁定转发防止倒扣费（更换 Key 后点重置熔断解锁）"
				} else {
					cd := now.Add(2 * time.Hour)
					p.CooldownUntil = &cd
					p.CooldownReason = "上游余额/积分耗尽，已冷却 2 小时: " + truncateStr(errMsg, 72)
				}
			case FailureDailyQuota:
				p.ConsecutiveFailures++
				nextMid := NextMidnightInTZ(now, p.ResetTZ)
				p.CooldownUntil = &nextMid
				p.CooldownReason = fmt.Sprintf("上游日额度耗尽，已自动冷却至 %s 零点 (%s)", p.ResetTZ, nextMid.Format("15:04"))
			case FailureImmediate:
				p.ConsecutiveFailures++
				cd := now.Add(10 * time.Minute)
				if strings.Contains(strings.ToLower(errMsg), "connection refused") || strings.Contains(strings.ToLower(errMsg), "dial") {
					cd = now.Add(3 * time.Minute)
				}
				p.CooldownUntil = &cd
				p.CooldownReason = "快速熔断: " + truncateStr(errMsg, 90)
			case FailureSoft:
				p.ConsecutiveFailures++
				if p.ConsecutiveFailures >= 2 {
					var dur time.Duration
					switch p.ConsecutiveFailures {
					case 2:
						dur = 60 * time.Second
					case 3:
						dur = 5 * time.Minute
					default:
						dur = 15 * time.Minute
					}
					cd := now.Add(dur)
					p.CooldownUntil = &cd
					p.CooldownReason = fmt.Sprintf("连续失败 %d 次，软熔断 %s", p.ConsecutiveFailures, dur)
				}
			}
			return s.saveLocked()
		}
	}
	return ErrNotFound
}

// RecordProbe stores a provider's 3-step probe result and updates tool_capable.
func (s *Store) RecordProbe(providerID string, res ProbeResult) (*Provider, error) {
	return s.UpdateProvider(providerID, func(p *Provider) {
		r := res
		p.LastProbe = &r
		p.ToolCapable = res.ToolCalling.Passed
		if res.Connectivity.Passed {
			p.LastLatencyMS = res.Connectivity.LatencyMS
			p.ConsecutiveFailures = 0
			p.CooldownUntil = nil
			p.CooldownReason = ""
			p.LastError = ""
		}
	})
}

// AppendLog records a request log and updates per-client daily statistics & savings.
func (s *Store) AppendLog(entry RequestLog) error {
	_, err := s.RecordLog(entry)
	return err
}

// RecordLog records a request log, populates computed fields (ID, Timestamp, SavedUSD), and returns the stored entry.
func (s *Store) RecordLog(entry RequestLog) (RequestLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	if entry.ID == "" {
		entry.ID = NewID("req")
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = now
	}
	if entry.Client == "" {
		entry.Client = "Local"
	}
	if entry.ActualTier == "" && entry.ResolvedTier != "" {
		entry.ActualTier = entry.ResolvedTier
	}
	if entry.TotalTokens == 0 {
		entry.TotalTokens = entry.PromptTokens + entry.CompletionTokens
	}
	if len(entry.Attempts) > 0 {
		cpAttempts := make([]RouteAttempt, len(entry.Attempts))
		copy(cpAttempts, entry.Attempts)
		entry.Attempts = cpAttempts
	}
	if entry.Status >= 200 && entry.Status < 300 {
		entry.SavedUSD = EstimateSavedUSD(entry.ResolvedTier, entry.IsPaid, entry.PromptTokens, entry.CompletionTokens)
		day := DateKeyInTZ(entry.Timestamp, TZShanghai)
		key := day + "|" + entry.Client
		cs, ok := s.state.ClientDay[key]
		if !ok {
			cs = &ClientDailyStats{Date: day, Client: entry.Client}
			s.state.ClientDay[key] = cs
		}
		cs.Requests++
		if !entry.IsPaid {
			cs.FreeRequests++
		}
		cs.PromptTokens += entry.PromptTokens
		cs.CompletionTokens += entry.CompletionTokens
		cs.TotalTokens += entry.TotalTokens
		cs.SavedUSD += entry.SavedUSD
		s.state.TotalSaved += entry.SavedUSD
	}
	// Prepend newest first
	s.state.Logs = append([]RequestLog{entry}, s.state.Logs...)
	if len(s.state.Logs) > maxStoredLogs {
		s.state.Logs = s.state.Logs[:maxStoredLogs]
	}
	return entry, s.saveLocked()
}

// ListLogs returns up to limit most recent request logs.
func (s *Store) ListLogs(limit int) []RequestLog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > len(s.state.Logs) {
		limit = len(s.state.Logs)
	}
	out := make([]RequestLog, limit)
	copy(out, s.state.Logs[:limit])
	return out
}

// TodayClientStats returns today's (Asia/Shanghai) stats grouped by client app, plus total saved USD.
func (s *Store) TodayClientStats() ([]ClientDailyStats, float64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	today := DateKeyInTZ(s.nowFunc(), TZShanghai)
	var out []ClientDailyStats
	for _, cs := range s.state.ClientDay {
		if cs.Date == today {
			out = append(out, *cs)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Requests > out[j].Requests
	})
	return out, s.state.TotalSaved
}

// GetRadarCache returns a copy of the latest OpenRouter free model discovery cache.
func (s *Store) GetRadarCache() RadarCache {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rc := s.state.Radar
	models := make([]DiscoveredModel, len(rc.Models))
	copy(models, rc.Models)
	// Mark InPool status
	poolModels := make(map[string]bool)
	for _, p := range s.state.Providers {
		if strings.EqualFold(p.Vendor, "openrouter") {
			poolModels[p.Model] = true
		}
	}
	for i := range models {
		models[i].InPool = poolModels[models[i].ID]
	}
	rc.Models = models
	return rc
}

// SaveRadarCache persists refreshed OpenRouter free models.
func (s *Store) SaveRadarCache(rc RadarCache) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Radar = rc
	return s.saveLocked()
}

// SyncOpenRouterProviders upserts top free OpenRouter models into the pool without duplicates
// and disables previously auto-discovered OpenRouter models that disappeared from the live list.
func (s *Store) SyncOpenRouterProviders(apiKey string, models []DiscoveredModel, maxImport int) (added int, updated int, disabled int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	if maxImport <= 0 {
		maxImport = 8
	}

	// Keep active key in settings too if provided
	if strings.TrimSpace(apiKey) != "" {
		s.state.Settings.OpenRouterAPIKey = strings.TrimSpace(apiKey)
	}
	key := strings.TrimSpace(apiKey)
	if key == "" {
		key = strings.TrimSpace(s.state.Settings.OpenRouterAPIKey)
	}
	if key == "" {
		for _, p := range s.state.Providers {
			if strings.EqualFold(p.Vendor, "openrouter") && strings.TrimSpace(p.APIKey) != "" {
				key = strings.TrimSpace(p.APIKey)
				break
			}
		}
	}
	if key == "" {
		return 0, 0, 0, errors.New("请先填写 OpenRouter API Key 再执行一键同步")
	}

	// Rank models: tool-capable first, larger context window next
	ranked := make([]DiscoveredModel, len(models))
	copy(ranked, models)
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].ToolCapable != ranked[j].ToolCapable {
			return ranked[i].ToolCapable
		}
		return ranked[i].ContextLength > ranked[j].ContextLength
	})
	if len(ranked) > maxImport {
		ranked = ranked[:maxImport]
	}

	liveSet := make(map[string]DiscoveredModel, len(ranked))
	for _, m := range ranked {
		liveSet[m.ID] = m
	}

	existingByModel := make(map[string]*Provider)
	for _, p := range s.state.Providers {
		if strings.EqualFold(p.Vendor, "openrouter") {
			existingByModel[p.Model] = p
		}
	}

	for idx, m := range ranked {
		ctxK := m.ContextLength / 1000
		if ctxK <= 0 {
			ctxK = 64
		}
		tier := m.SuggestedTier
		if tier == "" {
			if m.ToolCapable {
				tier = TierT2
			} else {
				tier = TierT3
			}
		}
		if existing, ok := existingByModel[m.ID]; ok {
			existing.APIKey = key
			existing.ContextWindowK = ctxK
			existing.ToolCapable = m.ToolCapable
			existing.Enabled = true
			existing.UpdatedAt = now
			updated++
			continue
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		p := &Provider{
			ID:             NewID("or"),
			Name:           "OpenRouter · " + name,
			Vendor:         "openrouter",
			Format:         FormatOpenAI,
			BaseURL:        "https://openrouter.ai/api/v1",
			APIKey:         key,
			Model:          m.ID,
			Tier:           tier,
			Enabled:        true,
			IsPaid:         false,
			UseProxy:       true,
			RPMLimit:       20,
			RPDLimit:       50,
			ResetTZ:        TZUTC,
			MaxConcurrency: 2,
			DialTimeoutMS:  8000,
			ContextWindowK: ctxK,
			ToolCapable:    m.ToolCapable,
			Priority:       80 - idx,
			AutoDiscovered: true,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		normalizeProviderLocked(p, now)
		s.state.Providers = append(s.state.Providers, p)
		added++
	}

	// Disable previously auto-discovered OpenRouter models that are no longer in live :free list
	allLive := make(map[string]bool, len(models))
	for _, m := range models {
		allLive[m.ID] = true
	}
	for _, p := range s.state.Providers {
		if strings.EqualFold(p.Vendor, "openrouter") && p.AutoDiscovered && p.Enabled && !allLive[p.Model] {
			p.Enabled = false
			p.UpdatedAt = now
			disabled++
		}
	}

	if err := s.saveLocked(); err != nil {
		return added, updated, disabled, err
	}
	return added, updated, disabled, nil
}

// ExportConfig creates a clean backup of settings and providers.
// When includeKeys is false, all API keys are stripped for safe sharing.
func (s *Store) ExportConfig(includeKeys bool) ConfigBackup {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stCopy := s.state.Settings
	if !includeKeys {
		stCopy.OpenRouterAPIKey = ""
	}
	provs := make([]*Provider, 0, len(s.state.Providers))
	for _, p := range s.state.Providers {
		cp := cloneProvider(p)
		if !includeKeys {
			cp.APIKey = ""
		}
		// Reset transient runtime fields in backup so imports start clean
		cp.ConsecutiveFailures = 0
		cp.CooldownUntil = nil
		cp.CooldownReason = ""
		cp.LastError = ""
		provs = append(provs, cp)
	}
	return ConfigBackup{
		SchemaVersion: 1,
		ExportedAt:    s.nowFunc(),
		IncludeKeys:   includeKeys,
		Settings:      &stCopy,
		Providers:     provs,
	}
}

// ImportConfig merges or replaces settings and providers from a ConfigBackup.
// mode may be "merge" (default) or "replace".
func (s *Store) ImportConfig(backup ConfigBackup, mode string) (ConfigImportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	var res ConfigImportResult

	if backup.Settings != nil {
		s.state.Settings.StrictZeroCost = backup.Settings.StrictZeroCost
		if strings.TrimSpace(backup.Settings.GlobalProxyURL) != "" {
			s.state.Settings.GlobalProxyURL = strings.TrimSpace(backup.Settings.GlobalProxyURL)
		}
		if strings.TrimSpace(backup.Settings.OpenRouterAPIKey) != "" {
			s.state.Settings.OpenRouterAPIKey = strings.TrimSpace(backup.Settings.OpenRouterAPIKey)
		}
		if backup.Settings.FXRateCNY > 0 {
			s.state.Settings.FXRateCNY = backup.Settings.FXRateCNY
		}
		if strings.TrimSpace(backup.Settings.PromoFeedURL) != "" {
			s.state.Settings.PromoFeedURL = strings.TrimSpace(backup.Settings.PromoFeedURL)
		}
		res.SettingsUpdated = true
	}

	if strings.EqualFold(strings.TrimSpace(mode), "replace") && backup.Providers != nil {
		existingByID := make(map[string]*Provider, len(s.state.Providers))
		for _, p := range s.state.Providers {
			existingByID[p.ID] = p
		}
		next := make([]*Provider, 0, len(backup.Providers))
		for _, in := range backup.Providers {
			if in == nil || strings.TrimSpace(in.BaseURL) == "" || strings.TrimSpace(in.Model) == "" {
				res.SkippedProviders++
				continue
			}
			cp := cloneProvider(in)
			if cp.ID == "" {
				cp.ID = NewID("prv")
			}
			if strings.TrimSpace(cp.APIKey) == "" {
				if prev, ok := existingByID[cp.ID]; ok {
					cp.APIKey = prev.APIKey
				}
			}
			cp.BaseURL = strings.TrimRight(strings.TrimSpace(cp.BaseURL), "/")
			cp.Model = strings.TrimSpace(cp.Model)
			cp.Name = strings.TrimSpace(cp.Name)
			if cp.Name == "" {
				cp.Name = cp.Vendor + " / " + cp.Model
			}
			if cp.CreatedAt.IsZero() {
				cp.CreatedAt = now
			}
			cp.UpdatedAt = now
			normalizeProviderLocked(cp, now)
			next = append(next, cp)
			res.ImportedProviders++
		}
		s.state.Providers = next
		return res, s.saveLocked()
	}

	// Default: merge mode
	byID := make(map[string]*Provider, len(s.state.Providers))
	bySig := make(map[string]*Provider, len(s.state.Providers))
	for _, p := range s.state.Providers {
		byID[p.ID] = p
		sig := strings.ToLower(strings.TrimRight(strings.TrimSpace(p.BaseURL), "/") + "|" + strings.TrimSpace(p.Model) + "|" + strings.TrimSpace(p.Name))
		bySig[sig] = p
	}

	for _, in := range backup.Providers {
		if in == nil || strings.TrimSpace(in.BaseURL) == "" || strings.TrimSpace(in.Model) == "" {
			res.SkippedProviders++
			continue
		}
		normBase := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
		normModel := strings.TrimSpace(in.Model)
		normName := strings.TrimSpace(in.Name)
		if normName == "" {
			normName = in.Vendor + " / " + normModel
		}
		sig := strings.ToLower(normBase + "|" + normModel + "|" + normName)

		var target *Provider
		if in.ID != "" {
			target = byID[in.ID]
		}
		if target == nil {
			target = bySig[sig]
		}

		if target != nil {
			target.Name = normName
			if in.Vendor != "" {
				target.Vendor = in.Vendor
			}
			if in.Format != "" {
				target.Format = in.Format
			}
			target.BaseURL = normBase
			target.Model = normModel
			if strings.TrimSpace(in.APIKey) != "" {
				target.APIKey = strings.TrimSpace(in.APIKey)
			}
			if in.Tier != "" {
				target.Tier = in.Tier
			}
			target.Enabled = in.Enabled
			target.IsPaid = in.IsPaid
			target.UseProxy = in.UseProxy
			target.ProxyURL = in.ProxyURL
			target.RPMLimit = in.RPMLimit
			target.RPDLimit = in.RPDLimit
			target.TPDLimit = in.TPDLimit
			if in.ResetTZ != "" {
				target.ResetTZ = in.ResetTZ
			}
			target.MaxConcurrency = in.MaxConcurrency
			target.DialTimeoutMS = in.DialTimeoutMS
			target.ContextWindowK = in.ContextWindowK
			target.ToolCapable = in.ToolCapable
			target.Priority = in.Priority
			if in.Notes != "" {
				target.Notes = in.Notes
			}
			target.UpdatedAt = now
			normalizeProviderLocked(target, now)
			res.UpdatedProviders++
			continue
		}

		cp := cloneProvider(in)
		if cp.ID == "" {
			cp.ID = NewID("prv")
		}
		cp.BaseURL = normBase
		cp.Model = normModel
		cp.Name = normName
		cp.CreatedAt = now
		cp.UpdatedAt = now
		normalizeProviderLocked(cp, now)
		s.state.Providers = append(s.state.Providers, cp)
		byID[cp.ID] = cp
		bySig[sig] = cp
		res.ImportedProviders++
	}

	return res, s.saveLocked()
}

// ListCustomPromos returns user-saved / AI-parsed promo cards (newest first).
func (s *Store) ListCustomPromos() []PromoDrop {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]PromoDrop, len(s.state.CustomPromos))
	copy(out, s.state.CustomPromos)
	return out
}

// SaveCustomPromos upserts one or more custom promo drops at the front of the board.
func (s *Store) SaveCustomPromos(items []PromoDrop) ([]PromoDrop, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	existingIdx := make(map[string]int, len(s.state.CustomPromos))
	for i, p := range s.state.CustomPromos {
		existingIdx[p.ID] = i
	}
	var added []PromoDrop
	for _, item := range items {
		item.Title = strings.TrimSpace(item.Title)
		if item.Title == "" {
			continue
		}
		item.IsCustom = true
		if strings.TrimSpace(item.ID) == "" {
			item.ID = NewID("promo")
		}
		if strings.TrimSpace(item.PublishedAt) == "" {
			item.PublishedAt = now.In(LoadLocation(TZShanghai)).Format("2006-01-02")
		}
		if idx, ok := existingIdx[item.ID]; ok {
			s.state.CustomPromos[idx] = item
		} else {
			added = append(added, item)
		}
	}
	if len(added) > 0 {
		s.state.CustomPromos = append(added, s.state.CustomPromos...)
		if len(s.state.CustomPromos) > 40 {
			s.state.CustomPromos = s.state.CustomPromos[:40]
		}
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := make([]PromoDrop, len(s.state.CustomPromos))
	copy(out, s.state.CustomPromos)
	return out, nil
}

// DeleteCustomPromo removes a custom promo drop by ID.
func (s *Store) DeleteCustomPromo(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.state.CustomPromos {
		if p.ID == id {
			s.state.CustomPromos = append(s.state.CustomPromos[:i], s.state.CustomPromos[i+1:]...)
			return s.saveLocked()
		}
	}
	return ErrNotFound
}

func truncateStr(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
