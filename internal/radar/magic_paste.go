package radar

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"llm-hub/internal/store"
)

// MagicCandidate describes a parsed provider ready for 1-click batch onboarding.
type MagicCandidate struct {
	Name           string `json:"name"`
	Vendor         string `json:"vendor"`
	VendorLabel    string `json:"vendor_label"`
	Format         string `json:"format"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	Tier           string `json:"tier"`
	APIKeyPreview  string `json:"api_key_preview"`
	HasAPIKey      bool   `json:"has_api_key"`
	UseProxy       bool   `json:"use_proxy"`
	RPMLimit        int    `json:"rpm_limit"`
	RPDLimit        int    `json:"rpd_limit"`
	TPDLimit        int64  `json:"tpd_limit"`
	TotalTokenLimit int64  `json:"total_token_limit,omitempty"`
	BudgetGuard     bool   `json:"budget_guard,omitempty"`
	ExpiryBoost     bool   `json:"expiry_boost,omitempty"`
	ResetTZ         string `json:"reset_tz"`
	MaxConcurrency int    `json:"max_concurrency"`
	DialTimeoutMS  int    `json:"dial_timeout_ms"`
	ContextWindowK int    `json:"context_window_k"`
	ToolCapable    bool   `json:"tool_capable"`
	Priority       int    `json:"priority"`
	Notes          string `json:"notes,omitempty"`

	APIKey string `json:"-"` // Never serialized into parse preview responses
}

// MagicParseResult holds the parsed result of a pasted key, .env, curl, or JSON snippet.
type MagicParseResult struct {
	DetectedVendors    []string         `json:"detected_vendors"`
	Candidates         []MagicCandidate `json:"candidates"`
	OpenRouterAutoSync bool             `json:"openrouter_auto_sync"`
	OpenRouterKey      string           `json:"-"`
	Summary            string           `json:"summary"`
}

var (
	reOpenRouterKey = regexp.MustCompile("sk-or-" + "v1-" + `[A-Za-z0-9_-]{16,}`)
	reGeminiKey     = regexp.MustCompile("AI" + "za" + `[0-9A-Za-z_-]{25,}`)
	reGroqKey       = regexp.MustCompile(`gsk_[A-Za-z0-9_-]{20,}`)
	reCerebrasKey   = regexp.MustCompile(`csk-[A-Za-z0-9_-]{20,}`)
	reNvidiaKey     = regexp.MustCompile(`nvapi-[A-Za-z0-9_-]{20,}`)
	reGitHubKey     = regexp.MustCompile("(?:github_" + "pat_|gh" + "p_)" + `[A-Za-z0-9_]{20,}`)
	reModelScopeKey = regexp.MustCompile(`\bms-[A-Za-z0-9-]{16,}\b`)

	reEnvLine     = regexp.MustCompile(`(?m)^\s*(?:export\s+)?([A-Za-z0-9_]+)\s*=\s*["']?([^"'\r\n#]+?)["']?\s*$`)
	reCurlURL     = regexp.MustCompile(`https?://[^\s"'\\]+`)
	reBearerToken = regexp.MustCompile(`(?i)(?:Authorization\s*:\s*Bearer|x-api-key\s*:)\s*([A-Za-z0-9_.:-]{8,})`)
	reJSONModel   = regexp.MustCompile(`"model"\s*:\s*"([^"]+)"`)
)

// ParseMagicPaste inspects arbitrary pasted text (raw key, .env, export, curl, or JSON)
// and produces ready-to-import multi-tier provider candidates.
func ParseMagicPaste(raw string) MagicParseResult {
	text := strings.TrimSpace(raw)
	if text == "" {
		return MagicParseResult{Summary: "请输入 API Key、.env、export、curl 或 JSON 配置"}
	}

	var res MagicParseResult
	seenVendor := make(map[string]bool)
	seenCand := make(map[string]bool)
	addVendor := func(label string) {
		if !seenVendor[label] {
			seenVendor[label] = true
			res.DetectedVendors = append(res.DetectedVendors, label)
		}
	}
	addCand := func(c MagicCandidate) {
		sig := strings.ToLower(strings.TrimRight(c.BaseURL, "/") + "|" + c.Model + "|" + maskSecretPreview(c.APIKey))
		if seenCand[sig] {
			return
		}
		seenCand[sig] = true
		c.APIKeyPreview = maskSecretPreview(c.APIKey)
		c.HasAPIKey = strings.TrimSpace(c.APIKey) != ""
		res.Candidates = append(res.Candidates, c)
	}

	matchedPrefixKey := false

	// 1. OpenRouter key -> auto-sync flag + top free fallback seed
	if k := reOpenRouterKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("OpenRouter (:free 聚合池)")
		res.OpenRouterAutoSync = true
		res.OpenRouterKey = k
		addCand(MagicCandidate{
			Name:           "OpenRouter · Qwen3 Coder (:free)",
			Vendor:         "openrouter",
			VendorLabel:    "OpenRouter",
			Format:         store.FormatOpenAI,
			BaseURL:        "https://openrouter.ai/api/v1",
			Model:          "qwen/qwen3-coder:free",
			Tier:           store.TierT2,
			UseProxy:       true,
			RPMLimit:       20,
			RPDLimit:       50,
			ResetTZ:        store.TZUTC,
			MaxConcurrency: 2,
			DialTimeoutMS:  8000,
			ContextWindowK: 128,
			ToolCapable:    true,
			Priority:       78,
			Notes:          "万能粘贴识别 · 保存 Key 后自动同步 Top 免费 ToolCall 模型",
			APIKey:         k,
		})
	}

	// 2. Google AI Studio Gemini key -> 1 Key powers T1 Pro + T2 Flash + T3 Flash-Lite!
	if k := reGeminiKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("Google AI Studio (Gemini Free)")
		bundles := []struct {
			name, model, tier string
			rpm, rpd, prio    int
		}{
			{"Gemini 2.5 Pro Free", "gemini-2.5-pro", store.TierT1, 5, 100, 88},
			{"Gemini 2.5 Flash Free", "gemini-2.5-flash", store.TierT2, 10, 250, 85},
			{"Gemini 2.5 Flash-Lite Free", "gemini-2.5-flash-lite", store.TierT3, 15, 1000, 80},
		}
		for _, b := range bundles {
			addCand(MagicCandidate{
				Name:           b.name,
				Vendor:         "google-gemini",
				VendorLabel:    "Google Gemini",
				Format:         store.FormatOpenAI,
				BaseURL:        "https://generativelanguage.googleapis.com/v1beta/openai",
				Model:          b.model,
				Tier:           b.tier,
				UseProxy:       true,
				RPMLimit:       b.rpm,
				RPDLimit:       b.rpd,
				ResetTZ:        store.TZUTC,
				MaxConcurrency: 2,
				DialTimeoutMS:  8000,
				ContextWindowK: 1000,
				ToolCapable:    true,
				Priority:       b.prio,
				Notes:          "万能粘贴自动 1 Key 三档编组 (T1+T2+T3)",
				APIKey:         k,
			})
		}
	}

	// 3. Groq (gsk_...) -> T2 70B + T3 8B Instant
	if k := reGroqKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("Groq Free (LPU 极速)")
		bundles := []struct {
			name, model, tier string
			rpd, prio         int
		}{
			{"Groq · Llama 3.3 70B", "llama-3.3-70b-versatile", store.TierT2, 1000, 82},
			{"Groq · Llama 3.1 8B Instant", "llama-3.1-8b-instant", store.TierT3, 14400, 78},
		}
		for _, b := range bundles {
			addCand(MagicCandidate{
				Name:           b.name,
				Vendor:         "groq",
				VendorLabel:    "Groq",
				Format:         store.FormatOpenAI,
				BaseURL:        "https://api.groq.com/openai/v1",
				Model:          b.model,
				Tier:           b.tier,
				UseProxy:       true,
				RPMLimit:       30,
				RPDLimit:       b.rpd,
				TPDLimit:       100000,
				ResetTZ:        store.TZUTC,
				MaxConcurrency: 3,
				DialTimeoutMS:  6000,
				ContextWindowK: 128,
				ToolCapable:    true,
				Priority:       b.prio,
				Notes:          "万能粘贴自动识别 Groq Free",
				APIKey:         k,
			})
		}
	}

	// 4. Cerebras (csk-...) -> T1 Qwen3-235B + T2 Llama-3.3-70B
	if k := reCerebrasKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("Cerebras Free")
		bundles := []struct {
			name, model, tier string
			prio              int
		}{
			{"Cerebras · Qwen3 235B", "qwen-3-235b-a22b-instruct-2507", store.TierT1, 84},
			{"Cerebras · Llama 3.3 70B", "llama-3.3-70b", store.TierT2, 80},
		}
		for _, b := range bundles {
			addCand(MagicCandidate{
				Name:           b.name,
				Vendor:         "cerebras",
				VendorLabel:    "Cerebras",
				Format:         store.FormatOpenAI,
				BaseURL:        "https://api.cerebras.ai/v1",
				Model:          b.model,
				Tier:           b.tier,
				UseProxy:       true,
				RPMLimit:       30,
				RPDLimit:       14400,
				TPDLimit:       1000000,
				ResetTZ:        store.TZUTC,
				MaxConcurrency: 3,
				DialTimeoutMS:  6000,
				ContextWindowK: 128,
				ToolCapable:    true,
				Priority:       b.prio,
				Notes:          "万能粘贴自动识别 Cerebras Free",
				APIKey:         k,
			})
		}
	}

	// 5. NVIDIA NIM (nvapi-...) -> T1 DeepSeek-R1 + T2 Llama-3.3-70B
	if k := reNvidiaKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("NVIDIA NIM Free")
		bundles := []struct {
			name, model, tier string
			prio              int
		}{
			{"NVIDIA NIM · DeepSeek R1", "deepseek-ai/deepseek-r1", store.TierT1, 82},
			{"NVIDIA NIM · Llama 3.3 70B", "meta/llama-3.3-70b-instruct", store.TierT2, 78},
		}
		for _, b := range bundles {
			addCand(MagicCandidate{
				Name:           b.name,
				Vendor:         "nvidia-nim",
				VendorLabel:    "NVIDIA NIM",
				Format:         store.FormatOpenAI,
				BaseURL:        "https://integrate.api.nvidia.com/v1",
				Model:          b.model,
				Tier:           b.tier,
				UseProxy:       true,
				RPMLimit:       40,
				RPDLimit:       500,
				ResetTZ:        store.TZUTC,
				MaxConcurrency: 2,
				DialTimeoutMS:  8000,
				ContextWindowK: 128,
				ToolCapable:    true,
				Priority:       b.prio,
				Notes:          "万能粘贴自动识别 NVIDIA NIM Free",
				APIKey:         k,
			})
		}
	}

	// 6. GitHub Models token -> T1 GPT-4o + T2 GPT-4o-mini + T1 DeepSeek-R1
	if k := reGitHubKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("GitHub Models Free")
		bundles := []struct {
			name, model, tier string
			prio              int
		}{
			{"GitHub Models · GPT-4o", "gpt-4o", store.TierT1, 82},
			{"GitHub Models · GPT-4o-mini", "gpt-4o-mini", store.TierT2, 78},
			{"GitHub Models · DeepSeek R1", "DeepSeek-R1", store.TierT1, 80},
		}
		for _, b := range bundles {
			addCand(MagicCandidate{
				Name:           b.name,
				Vendor:         "github-models",
				VendorLabel:    "GitHub Models",
				Format:         store.FormatOpenAI,
				BaseURL:        "https://models.inference.ai.azure.com",
				Model:          b.model,
				Tier:           b.tier,
				UseProxy:       true,
				RPMLimit:       10,
				RPDLimit:       150,
				ResetTZ:        store.TZUTC,
				MaxConcurrency: 2,
				DialTimeoutMS:  8000,
				ContextWindowK: 128,
				ToolCapable:    true,
				Priority:       b.prio,
				Notes:          "万能粘贴自动识别 GitHub Models Free",
				APIKey:         k,
			})
		}
	}

	// 7. ModelScope (ms-...) -> CN direct T1 Qwen3-235B + T2 Qwen2.5-72B
	if k := reModelScopeKey.FindString(text); k != "" {
		matchedPrefixKey = true
		addVendor("魔搭 ModelScope (国内直连)")
		bundles := []struct {
			name, model, tier string
			prio              int
		}{
			{"魔搭 · Qwen3-235B-A22B", "Qwen/Qwen3-235B-A22B", store.TierT1, 82},
			{"魔搭 · Qwen2.5-72B-Instruct", "Qwen/Qwen2.5-72B-Instruct", store.TierT2, 80},
		}
		for _, b := range bundles {
			addCand(MagicCandidate{
				Name:           b.name,
				Vendor:         "modelscope",
				VendorLabel:    "ModelScope",
				Format:         store.FormatOpenAI,
				BaseURL:        "https://api-inference.modelscope.cn/v1",
				Model:          b.model,
				Tier:           b.tier,
				UseProxy:       false,
				RPMLimit:       20,
				RPDLimit:       2000,
				ResetTZ:        store.TZShanghai,
				MaxConcurrency: 2,
				DialTimeoutMS:  5000,
				ContextWindowK: 128,
				ToolCapable:    true,
				Priority:       b.prio,
				Notes:          "万能粘贴自动识别魔搭 ModelScope（每日 2000 次免代理）",
				APIKey:         k,
			})
		}
	}

	// 8. Generic structured snippet fallback (.env / export / curl / JSON with BASE_URL + API_KEY + MODEL)
	if !matchedPrefixKey || strings.Contains(text, "http://") || strings.Contains(text, "https://") {
		if generic, ok := parseGenericSnippet(text); ok {
			// Skip if this URL belongs to an already prefix-matched vendor with same key
			if !matchedPrefixKey || !strings.Contains(strings.ToLower(generic.BaseURL), "openrouter.ai") && !strings.Contains(strings.ToLower(generic.BaseURL), "googleapis.com") {
				addVendor(generic.VendorLabel)
				addCand(generic)
			}
		}
	}

	if len(res.Candidates) == 0 {
		res.Summary = "未识别到已知厂商前缀或包含 BASE_URL 的配置片段，请检查粘贴内容"
	} else if res.OpenRouterAutoSync {
		res.Summary = fmt.Sprintf("识别到 %s（共 %d 个预置节点 + 保存后自动同步 OpenRouter 全量免费模型）", strings.Join(res.DetectedVendors, " / "), len(res.Candidates))
	} else {
		res.Summary = fmt.Sprintf("识别到 %s，已自动生成 %d 个跨档位节点，可一键批量入池", strings.Join(res.DetectedVendors, " / "), len(res.Candidates))
	}
	return res
}

func parseGenericSnippet(text string) (MagicCandidate, bool) {
	var baseURL, apiKey, model, format, name string

	// Try JSON object first
	if strings.HasPrefix(text, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(text), &obj) == nil {
			pick := func(keys ...string) string {
				for _, k := range keys {
					if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
						return strings.TrimSpace(v)
					}
				}
				return ""
			}
			baseURL = pick("base_url", "baseURL", "endpoint", "url", "api_base", "OPENAI_BASE_URL", "ANTHROPIC_BASE_URL")
			apiKey = pick("api_key", "apiKey", "token", "key", "OPENAI_API_KEY", "ANTHROPIC_API_KEY")
			model = pick("model", "model_id", "default_model", "OPENAI_MODEL")
			format = pick("format", "protocol")
			name = pick("name", "label")
		}
	}

	// Parse .env / export KEY=VAL lines
	for _, m := range reEnvLine.FindAllStringSubmatch(text, -1) {
		k := strings.ToUpper(strings.TrimSpace(m[1]))
		v := strings.TrimSpace(m[2])
		if v == "" {
			continue
		}
		switch {
		case strings.Contains(k, "BASE_URL") || strings.Contains(k, "API_BASE") || strings.Contains(k, "ENDPOINT"):
			if baseURL == "" {
				baseURL = v
			}
			if strings.Contains(k, "ANTHROPIC") && format == "" {
				format = store.FormatAnthropic
			}
		case strings.Contains(k, "API_KEY") || strings.HasSuffix(k, "_TOKEN") || k == "API_KEY":
			if apiKey == "" {
				apiKey = v
			}
			if strings.Contains(k, "ANTHROPIC") && format == "" {
				format = store.FormatAnthropic
			}
		case strings.Contains(k, "MODEL"):
			if model == "" {
				model = v
			}
		}
	}

	// Parse curl commands
	if baseURL == "" {
		if u := reCurlURL.FindString(text); u != "" {
			u = strings.TrimRight(u, `'",;)]`)
			if strings.Contains(u, "/v1/messages") {
				format = store.FormatAnthropic
				baseURL = strings.TrimSuffix(u, "/v1/messages")
			} else if strings.Contains(u, "/chat/completions") {
				format = store.FormatOpenAI
				baseURL = strings.TrimSuffix(u, "/chat/completions")
			} else {
				baseURL = u
			}
		}
	}
	if apiKey == "" {
		if m := reBearerToken.FindStringSubmatch(text); len(m) == 2 {
			apiKey = strings.TrimSpace(m[1])
		}
	}
	if model == "" {
		if m := reJSONModel.FindStringSubmatch(text); len(m) == 2 {
			model = strings.TrimSpace(m[1])
		}
	}

	if baseURL == "" {
		return MagicCandidate{}, false
	}

	baseURL = strings.TrimRight(baseURL, "/")
	if format == "" {
		if strings.Contains(strings.ToLower(baseURL), "anthropic") || strings.Contains(strings.ToLower(text), "x-api-key") {
			format = store.FormatAnthropic
		} else {
			format = store.FormatOpenAI
		}
	}

	host := "custom"
	if parsed, err := url.Parse(baseURL); err == nil && parsed.Hostname() != "" {
		host = parsed.Hostname()
	}
	lowHost := strings.ToLower(host)
	isPrivateHost := isLocalOrPrivateHost(lowHost)
	isLocalOrCN := isPrivateHost || strings.HasSuffix(lowHost, ".cn") || strings.Contains(lowHost, "antdigital.com")

	vendor := host
	vendorLabel := "自定义配置 (" + host + ")"
	var totalTokenLimit int64
	budgetGuard := false
	notes := "万能粘贴从配置片段自动解析"

	if strings.Contains(lowHost, "antdigital.com") {
		vendor = "ant-maas"
		vendorLabel = "蚂蚁集团 MaaS (防扣费锁)"
		totalTokenLimit = 20_000_000
		budgetGuard = true
		notes = "蚂蚁 MaaS TokenPlan · 已自动开启 20M 总预算防扣费锁"
	}

	if model == "" {
		switch {
		case strings.Contains(lowHost, "antdigital.com"):
			model = "Ling-3.2-flash"
		case strings.Contains(lowHost, "bigmodel.cn"):
			model = "glm-4-flash"
		case strings.Contains(lowHost, "siliconflow.cn"):
			model = "Qwen/Qwen2.5-7B-Instruct"
		case strings.Contains(lowHost, "modelscope.cn"):
			model = "Qwen/Qwen2.5-72B-Instruct"
		default:
			model = "default-model"
		}
	}
	if name == "" {
		if vendor == "ant-maas" {
			name = fmt.Sprintf("蚂蚁 MaaS · %s", model)
		} else {
			name = fmt.Sprintf("%s · %s", host, model)
		}
	}
	resetTZ := store.TZUTC
	if isLocalOrCN {
		resetTZ = store.TZShanghai
	}
	tier := store.TierT2
	maxConc := 2
	dialMS := 5000
	if isPrivateHost {
		tier = store.TierT3
		maxConc = 1
		dialMS = 2000
	}

	return MagicCandidate{
		Name:            name,
		Vendor:          vendor,
		VendorLabel:     vendorLabel,
		Format:          format,
		BaseURL:         baseURL,
		Model:           model,
		Tier:            tier,
		UseProxy:        !isLocalOrCN,
		RPMLimit:        20,
		RPDLimit:        200,
		TotalTokenLimit: totalTokenLimit,
		BudgetGuard:     budgetGuard,
		ResetTZ:         resetTZ,
		MaxConcurrency:  maxConc,
		DialTimeoutMS:   dialMS,
		ContextWindowK:  128,
		ToolCapable:     true,
		Priority:        68,
		Notes:           notes,
		APIKey:          apiKey,
	}, true
}

func isLocalOrPrivateHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return false
}

func maskSecretPreview(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "••••"
	}
	return k[:4] + "••••" + k[len(k)-4:]
}
