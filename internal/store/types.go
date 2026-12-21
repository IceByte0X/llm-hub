package store

import "time"

const (
	TierT1   = "t1"
	TierT2   = "t2"
	TierT3   = "t3"
	TierAuto = "auto"

	FormatOpenAI    = "openai"
	FormatAnthropic = "anthropic"

	TZUTC      = "UTC"
	TZShanghai = "Asia/Shanghai"
)

// Provider describes one configured upstream model endpoint in the pool.
type Provider struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Vendor         string `json:"vendor"`
	Format         string `json:"format"` // "openai" | "anthropic"
	BaseURL        string `json:"base_url"`
	APIKey         string `json:"api_key"`
	Model          string `json:"model"`
	Tier           string `json:"tier"` // "t1" | "t2" | "t3"
	Enabled        bool   `json:"enabled"`
	IsPaid         bool   `json:"is_paid"`
	UseProxy       bool   `json:"use_proxy"`
	ProxyURL       string `json:"proxy_url,omitempty"`
	RPMLimit        int        `json:"rpm_limit"`                  // 0 = unlimited
	RPDLimit        int        `json:"rpd_limit"`                  // 0 = unlimited
	TPDLimit        int64      `json:"tpd_limit"`                  // 0 = unlimited
	TotalTokenLimit int64      `json:"total_token_limit,omitempty"` // 0 = unlimited; lifetime hard cap (never resets daily)
	TotalReqLimit   int64      `json:"total_req_limit,omitempty"`   // 0 = unlimited; lifetime request hard cap
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`        // optional promo/trial expiration timestamp
	ExpiryBoost     bool       `json:"expiry_boost,omitempty"`      // prioritize burning expiring free credits first (<=72h)
	BudgetGuard     bool       `json:"budget_guard,omitempty"`      // hard-lock on budget/credit exhaustion to prevent post-paid billing
	ResetTZ         string     `json:"reset_tz"`                    // "UTC" | "Asia/Shanghai"
	MaxConcurrency int    `json:"max_concurrency"`  // 0 = unlimited
	DialTimeoutMS  int    `json:"dial_timeout_ms"`  // default 5000, 2000 for local LAN
	ContextWindowK int    `json:"context_window_k"` // e.g. 128 for 128k tokens
	ToolCapable    bool   `json:"tool_capable"`
	Priority       int    `json:"priority"` // higher = preferred
	AutoDiscovered bool   `json:"auto_discovered"`
	Notes          string `json:"notes,omitempty"`

	// Runtime & persisted quota/health state
	DailyDate           string       `json:"daily_date,omitempty"`
	DailyRequests       int          `json:"daily_requests"`
	DailyPromptTokens   int64        `json:"daily_prompt_tokens"`
	DailyCompTokens     int64        `json:"daily_completion_tokens"`
	DailyTokens         int64        `json:"daily_tokens"`
	TotalRequests       int64        `json:"total_requests"`
	TotalTokens         int64        `json:"total_tokens"`
	ConsecutiveFailures int          `json:"consecutive_failures"`
	CooldownUntil       *time.Time   `json:"cooldown_until,omitempty"`
	CooldownReason      string       `json:"cooldown_reason,omitempty"`
	LastError           string       `json:"last_error,omitempty"`
	LastUsedAt          *time.Time   `json:"last_used_at,omitempty"`
	LastLatencyMS       int64        `json:"last_latency_ms"`
	LastProbe           *ProbeResult `json:"last_probe,omitempty"`
	CreatedAt           time.Time    `json:"created_at"`
	UpdatedAt           time.Time    `json:"updated_at"`
}

// ProbeStepResult holds one step of the 3-step smoke test.
type ProbeStepResult struct {
	Passed    bool   `json:"passed"`
	LatencyMS int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
}

// ProbeResult holds the full 4-step smoke test report for a provider.
type ProbeResult struct {
	ProbedAt     time.Time        `json:"probed_at"`
	OverallOK    bool             `json:"overall_ok"`
	Connectivity ProbeStepResult  `json:"connectivity"`
	ToolCalling  ProbeStepResult  `json:"tool_calling"`
	SecurityTone ProbeStepResult  `json:"security_tone"`
	QualityCheck *ProbeStepResult `json:"quality_check,omitempty"`
}

// Settings holds global daemon configuration.
type Settings struct {
	StrictZeroCost   bool    `json:"strict_zero_cost"`
	GlobalProxyURL   string  `json:"global_proxy_url"`
	OpenRouterAPIKey string  `json:"openrouter_api_key"`
	FXRateCNY        float64 `json:"fx_rate_cny"`              // USD to CNY for savings counter (default 7.25)
	PromoFeedURL     string  `json:"promo_feed_url,omitempty"` // optional remote JSON feed for daily free-token intel
}

// ClientDailyStats aggregates usage per client app (e.g. Claude Code, Cursor, Aider, Local) for a day.
type ClientDailyStats struct {
	Date             string  `json:"date"`
	Client           string  `json:"client"`
	Requests         int64   `json:"requests"`
	FreeRequests     int64   `json:"free_requests"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CompletionTokens int64   `json:"completion_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	SavedUSD         float64 `json:"saved_usd"`
}

// RouteAttempt records a single provider attempt inside a gateway failover trace.
type RouteAttempt struct {
	ProviderID   string `json:"provider_id,omitempty"`
	ProviderName string `json:"provider_name"`
	Model        string `json:"model"`
	Tier         string `json:"tier,omitempty"`
	StatusCode   int    `json:"status_code"`
	LatencyMS    int64  `json:"latency_ms"`
	Outcome      string `json:"outcome"` // "ok" | "rate_limited" | "auth_error" | "content_policy" | "error"
	Error        string `json:"error,omitempty"`
}

// RequestLog records one recent gateway call for the live activity feed.
type RequestLog struct {
	ID               string         `json:"id"`
	Timestamp        time.Time      `json:"timestamp"`
	Client           string         `json:"client"`
	Endpoint         string         `json:"endpoint"` // "/v1/chat/completions" | "/v1/messages"
	RequestedModel   string         `json:"requested_model"`
	RequestedTier    string         `json:"requested_tier,omitempty"`
	ResolvedTier     string         `json:"resolved_tier"`
	ActualTier       string         `json:"actual_tier,omitempty"`
	Downgraded       bool           `json:"downgraded,omitempty"`
	ProviderID       string         `json:"provider_id"`
	ProviderName     string         `json:"provider_name"`
	Vendor           string         `json:"vendor"`
	UpstreamModel    string         `json:"upstream_model"`
	IsPaid           bool           `json:"is_paid"`
	Stream           bool           `json:"stream"`
	Status           int            `json:"status"`
	LatencyMS        int64          `json:"latency_ms"`
	PromptTokens     int64          `json:"prompt_tokens"`
	CompletionTokens int64          `json:"completion_tokens"`
	TotalTokens      int64          `json:"total_tokens"`
	SavedUSD         float64        `json:"saved_usd"`
	FailoverCount    int            `json:"failover_count"`
	Attempts         []RouteAttempt `json:"attempts,omitempty"`
	Error            string         `json:"error,omitempty"`
}

// ConfigBackup is the portable JSON backup schema for settings & providers.
type ConfigBackup struct {
	SchemaVersion int         `json:"schema_version"`
	ExportedAt    time.Time   `json:"exported_at"`
	IncludeKeys   bool        `json:"include_keys"`
	Settings      *Settings   `json:"settings,omitempty"`
	Providers     []*Provider `json:"providers,omitempty"`
}

// ConfigImportResult summarizes a config import operation.
type ConfigImportResult struct {
	ImportedProviders int  `json:"imported_providers"`
	UpdatedProviders  int  `json:"updated_providers"`
	SkippedProviders  int  `json:"skipped_providers"`
	SettingsUpdated   bool `json:"settings_updated"`
}

// DiscoveredModel represents a free model discovered from OpenRouter radar.
type DiscoveredModel struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ContextLength int      `json:"context_length"`
	ToolCapable   bool     `json:"tool_capable"`
	Parameters    []string `json:"supported_parameters,omitempty"`
	SuggestedTier string   `json:"suggested_tier"`
	Description   string   `json:"description,omitempty"`
	InPool        bool     `json:"in_pool"`
}

// RadarCache stores the latest OpenRouter free model discovery snapshot.
type RadarCache struct {
	UpdatedAt *time.Time        `json:"updated_at,omitempty"`
	Source    string            `json:"source,omitempty"`
	Error     string            `json:"error,omitempty"`
	Models    []DiscoveredModel `json:"models"`
}

// PromoDrop describes a curated, subscribed, or AI-parsed free-token bonus, timed giveaway, trial, or app perk.
type PromoDrop struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Vendor          string `json:"vendor"`
	Category        string `json:"category"` // "headline" | "weekend" | "trial" | "app_free"
	CategoryLabel   string `json:"category_label"`
	QuotaBadge      string `json:"quota_badge"`
	Summary         string `json:"summary"`
	ClaimSteps      string `json:"claim_steps"`
	Caution         string `json:"caution,omitempty"`
	Difficulty      string `json:"difficulty"` // "极易" | "容易" | "较难"
	Stars           int    `json:"stars"`      // 1..5 recommendation rating
	SignupURL       string `json:"signup_url,omitempty"`
	PricingURL      string `json:"pricing_url,omitempty"`
	APIBaseURL      string `json:"api_base_url,omitempty"`
	TemplateKey     string `json:"template_key,omitempty"`
	DefaultModel    string `json:"default_model,omitempty"`
	DefaultTier     string `json:"default_tier,omitempty"`
	TotalTokenLimit int64  `json:"total_token_limit,omitempty"`
	BudgetGuard     bool   `json:"budget_guard,omitempty"`
	ExpiryBoost     bool   `json:"expiry_boost,omitempty"`
	ExpiresAt       string `json:"expires_at,omitempty"` // RFC3339 timestamp if timed
	PublishedAt     string `json:"published_at,omitempty"`
	SourceNote      string `json:"source_note,omitempty"`
	IsCustom        bool   `json:"is_custom,omitempty"`
}

// State is the full persisted JSON document stored at state.json.
type State struct {
	Version      int                          `json:"version"`
	Settings     Settings                     `json:"settings"`
	Providers    []*Provider                  `json:"providers"`
	ClientDay    map[string]*ClientDailyStats `json:"client_day"` // key: "<YYYY-MM-DD>|<client>"
	TotalSaved   float64                      `json:"total_saved_usd"`
	Logs         []RequestLog                 `json:"logs"`
	Radar        RadarCache                   `json:"radar"`
	CustomPromos []PromoDrop                  `json:"custom_promos,omitempty"`
}
