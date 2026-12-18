package integrate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"llm-hub/internal/store"
)

// ScanOptions configures universal local LLM & environment discovery endpoints.
type ScanOptions struct {
	OllamaURL       string
	LMStudioURL     string
	LocalOpenAIURLs []string
	EnableEnvKeys   bool
	EnvLookup       func(string) string
	EnableGHCLI     bool
}

// DefaultScanOptions returns standard localhost ports and environment scanners.
func DefaultScanOptions() ScanOptions {
	localURLs := []string{
		"http://127.0.0.1:8080",
		"http://127.0.0.1:8081",
	}
	if extra := strings.TrimSpace(os.Getenv("LLM_HUB_LOCAL_ENDPOINTS")); extra != "" {
		for _, part := range strings.Split(extra, ",") {
			if u := strings.TrimSpace(part); u != "" {
				localURLs = append(localURLs, u)
			}
		}
	}
	return ScanOptions{
		OllamaURL:       "http://127.0.0.1:11434",
		LMStudioURL:     "http://127.0.0.1:1234",
		LocalOpenAIURLs: localURLs,
		EnableEnvKeys:   true,
		EnvLookup:       os.Getenv,
		EnableGHCLI:     true,
	}
}

// LocalSourceSummary describes one probed local source.
type LocalSourceSummary struct {
	Source    string `json:"source"`
	Available bool   `json:"available"`
	Found     int    `json:"found"`
	Detail    string `json:"detail"`
}

// LocalDiscoveredNode is a candidate provider found on the local machine.
// Secret keys are kept unexported so scan API responses never leak raw tokens.
type LocalDiscoveredNode struct {
	Source         string `json:"source"`
	Name           string `json:"name"`
	Vendor         string `json:"vendor"`
	Format         string `json:"format"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	Tier           string `json:"tier"`
	APIKeyPreview  string `json:"api_key_preview"`
	HasAPIKey      bool   `json:"has_api_key"`
	AlreadyInPool  bool   `json:"already_in_pool"`
	IsPaid         bool   `json:"is_paid"`
	UseProxy       bool   `json:"use_proxy"`
	ProxyURL       string `json:"proxy_url,omitempty"`
	MaxConcurrency int    `json:"max_concurrency"`
	DialTimeoutMS  int    `json:"dial_timeout_ms"`
	ContextWindowK int    `json:"context_window_k"`
	RPMLimit       int    `json:"rpm_limit"`
	RPDLimit       int    `json:"rpd_limit"`
	ResetTZ        string `json:"reset_tz"`
	Priority       int    `json:"priority"`
	Notes          string `json:"notes,omitempty"`

	apiKey string
}

// LocalScanResult summarizes everything found across the local machine.
type LocalScanResult struct {
	Sources        []LocalSourceSummary  `json:"sources"`
	Candidates     []LocalDiscoveredNode `json:"candidates"`
	TotalFound     int                   `json:"total_found"`
	NewImportable  int                   `json:"new_importable"`
	GHCLIAvailable bool                  `json:"gh_cli_available"`
}

// LocalImportResult summarizes a 1-click local scan import.
type LocalImportResult struct {
	Imported  int               `json:"imported"`
	Skipped   int               `json:"skipped"`
	BySource  map[string]int    `json:"by_source"`
	Providers []*store.Provider `json:"providers"`
}

// ScanLocalSources probes Ollama, LM Studio, local OpenAI servers (llama.cpp / LocalAI / vLLM),
// standard shell environment API keys, and GitHub CLI concurrently.
func ScanLocalSources(ctx context.Context, opts ScanOptions, s *store.Store) LocalScanResult {
	existingSig := make(map[string]bool)
	if s != nil {
		for _, p := range s.ListProviders() {
			existingSig[dedupKey(p.BaseURL, p.Model, p.APIKey)] = true
		}
	}

	type probeOut struct {
		summary LocalSourceSummary
		nodes   []LocalDiscoveredNode
		ghOK    bool
	}

	var tasks []func() probeOut

	if strings.TrimSpace(opts.OllamaURL) != "" {
		u := opts.OllamaURL
		tasks = append(tasks, func() probeOut {
			sum, nodes := scanOllama(ctx, u)
			return probeOut{summary: sum, nodes: nodes}
		})
	}
	if strings.TrimSpace(opts.LMStudioURL) != "" {
		u := opts.LMStudioURL
		tasks = append(tasks, func() probeOut {
			sum, nodes := scanOpenAILocal(ctx, "LM Studio", "lm-studio", u)
			return probeOut{summary: sum, nodes: nodes}
		})
	}

	seenEndpoint := make(map[string]bool)
	for _, rawURL := range opts.LocalOpenAIURLs {
		u := strings.TrimRight(strings.TrimSpace(rawURL), "/")
		if u == "" || seenEndpoint[strings.ToLower(u)] {
			continue
		}
		seenEndpoint[strings.ToLower(u)] = true
		endpoint := u
		tasks = append(tasks, func() probeOut {
			hostLabel := strings.TrimPrefix(strings.TrimPrefix(endpoint, "http://"), "https://")
			label := "Local OpenAI (" + hostLabel + ")"
			sum, nodes := scanOpenAILocal(ctx, label, "local-llm", endpoint)
			return probeOut{summary: sum, nodes: nodes}
		})
	}

	if opts.EnableEnvKeys {
		lookup := opts.EnvLookup
		if lookup == nil {
			lookup = os.Getenv
		}
		tasks = append(tasks, func() probeOut {
			sum, nodes := scanEnvAPIKeys(lookup)
			return probeOut{summary: sum, nodes: nodes}
		})
	}

	if opts.EnableGHCLI {
		tasks = append(tasks, func() probeOut {
			sum, nodes := scanGitHubCLI(ctx)
			return probeOut{summary: sum, nodes: nodes, ghOK: sum.Available}
		})
	}

	outs := make([]probeOut, len(tasks))
	var wg sync.WaitGroup
	for i, fn := range tasks {
		wg.Add(1)
		go func(idx int, f func() probeOut) {
			defer wg.Done()
			outs[idx] = f()
		}(i, fn)
	}
	wg.Wait()

	var result LocalScanResult
	seenBatch := make(map[string]bool)

	for _, o := range outs {
		result.Sources = append(result.Sources, o.summary)
		if o.ghOK {
			result.GHCLIAvailable = true
		}
		for _, n := range o.nodes {
			sig := dedupKey(n.BaseURL, n.Model, n.apiKey)
			if seenBatch[sig] {
				continue
			}
			seenBatch[sig] = true
			n.AlreadyInPool = existingSig[sig]
			result.Candidates = append(result.Candidates, n)
			result.TotalFound++
			if !n.AlreadyInPool {
				result.NewImportable++
			}
		}
	}
	return result
}

// ImportLocalSources scans local sources and idempotently imports all newly discovered providers.
func ImportLocalSources(ctx context.Context, opts ScanOptions, s *store.Store, onlySources []string) (LocalImportResult, error) {
	scan := ScanLocalSources(ctx, opts, s)
	filter := make(map[string]bool)
	for _, src := range onlySources {
		if trimmed := strings.ToLower(strings.TrimSpace(src)); trimmed != "" {
			filter[trimmed] = true
		}
	}

	res := LocalImportResult{BySource: make(map[string]int)}
	for _, c := range scan.Candidates {
		if len(filter) > 0 && !filter[strings.ToLower(c.Source)] {
			continue
		}
		if c.AlreadyInPool {
			res.Skipped++
			continue
		}
		prov := &store.Provider{
			Name:           c.Name,
			Vendor:         c.Vendor,
			Format:         c.Format,
			BaseURL:        c.BaseURL,
			APIKey:         c.apiKey,
			Model:          c.Model,
			Tier:           c.Tier,
			Enabled:        true,
			IsPaid:         c.IsPaid,
			UseProxy:       c.UseProxy,
			ProxyURL:       c.ProxyURL,
			RPMLimit:       c.RPMLimit,
			RPDLimit:       c.RPDLimit,
			ResetTZ:        c.ResetTZ,
			MaxConcurrency: c.MaxConcurrency,
			DialTimeoutMS:  c.DialTimeoutMS,
			ContextWindowK: c.ContextWindowK,
			ToolCapable:    true,
			Priority:       c.Priority,
			Notes:          c.Notes,
		}
		created, err := s.CreateProvider(prov)
		if err != nil {
			return res, err
		}
		res.Imported++
		res.BySource[c.Source]++
		res.Providers = append(res.Providers, created)
	}
	return res, nil
}

func scanOllama(ctx context.Context, baseURL string) (LocalSourceSummary, []LocalDiscoveredNode) {
	sum := LocalSourceSummary{Source: "Ollama"}
	u := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	pCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()

	client := &http.Client{Timeout: 800 * time.Millisecond, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, u+"/api/tags", nil)
	if err != nil {
		sum.Detail = "地址无效"
		return sum, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		sum.Detail = "未运行"
		return sum, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		sum.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return sum, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		sum.Detail = "响应解析失败"
		return sum, nil
	}
	var nodes []LocalDiscoveredNode
	for _, m := range parsed.Models {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		nodes = append(nodes, LocalDiscoveredNode{
			Source:         "Ollama",
			Name:           "Ollama · " + name,
			Vendor:         "ollama",
			Format:         store.FormatOpenAI,
			BaseURL:        u + "/v1",
			Model:          name,
			Tier:           store.TierT3,
			MaxConcurrency: 1,
			DialTimeoutMS:  2000,
			ContextWindowK: 64,
			ResetTZ:        store.TZShanghai,
			Priority:       55,
			Notes:          "本机扫描自 Ollama 导入",
		})
	}
	sum.Available = true
	sum.Found = len(nodes)
	sum.Detail = fmt.Sprintf("本机运行中 · %d 个本地模型", len(nodes))
	return sum, nodes
}

func scanOpenAILocal(ctx context.Context, sourceLabel, vendor, baseURL string) (LocalSourceSummary, []LocalDiscoveredNode) {
	sum := LocalSourceSummary{Source: sourceLabel}
	u := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	v1Base := u
	if !strings.HasSuffix(v1Base, "/v1") {
		v1Base += "/v1"
	}
	pCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()

	client := &http.Client{Timeout: 800 * time.Millisecond, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, v1Base+"/models", nil)
	if err != nil {
		sum.Detail = "地址无效"
		return sum, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		sum.Detail = "未检测到在线服务"
		return sum, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		sum.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return sum, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		sum.Detail = "响应解析失败"
		return sum, nil
	}

	var nodes []LocalDiscoveredNode
	for _, m := range parsed.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		nodes = append(nodes, LocalDiscoveredNode{
			Source:         sourceLabel,
			Name:           fmt.Sprintf("%s · %s", sourceLabel, id),
			Vendor:         vendor,
			Format:         store.FormatOpenAI,
			BaseURL:        v1Base,
			Model:          id,
			Tier:           store.TierT3,
			MaxConcurrency: 1,
			DialTimeoutMS:  2000,
			ContextWindowK: 64,
			ResetTZ:        store.TZShanghai,
			Priority:       55,
			Notes:          "本机扫描自本地 OpenAI 兼容推理服务导入",
		})
	}
	sum.Available = true
	sum.Found = len(nodes)
	sum.Detail = fmt.Sprintf("在线 · 发现 %d 个模型", len(nodes))
	return sum, nodes
}

type envKeyPreset struct {
	name           string
	model          string
	tier           string
	rpm            int
	rpd            int
	priority       int
	contextWindowK int
}

type envProviderSpec struct {
	envVar   string
	vendor   string
	format   string
	baseURL  string
	useProxy bool
	isPaid   bool
	resetTZ  string
	presets  []envKeyPreset
}

var standardEnvProviders = []envProviderSpec{
	{
		envVar: "OPENROUTER_API_KEY", vendor: "openrouter", format: store.FormatOpenAI,
		baseURL: "https://openrouter.ai/api/v1", useProxy: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "OpenRouter · Qwen3 Coder (:free)", model: "qwen/qwen3-coder:free", tier: store.TierT2, rpm: 20, rpd: 50, priority: 78, contextWindowK: 128},
		},
	},
	{
		envVar: "GEMINI_API_KEY", vendor: "google-gemini", format: store.FormatOpenAI,
		baseURL: "https://generativelanguage.googleapis.com/v1beta/openai", useProxy: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "Gemini 2.5 Pro Free", model: "gemini-2.5-pro", tier: store.TierT1, rpm: 5, rpd: 100, priority: 88, contextWindowK: 1024},
			{name: "Gemini 2.5 Flash Free", model: "gemini-2.5-flash", tier: store.TierT2, rpm: 10, rpd: 250, priority: 85, contextWindowK: 1024},
			{name: "Gemini 2.5 Flash-Lite Free", model: "gemini-2.5-flash-lite", tier: store.TierT3, rpm: 15, rpd: 1000, priority: 80, contextWindowK: 1024},
		},
	},
	{
		envVar: "GROQ_API_KEY", vendor: "groq", format: store.FormatOpenAI,
		baseURL: "https://api.groq.com/openai/v1", useProxy: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "Groq · Llama 3.3 70B", model: "llama-3.3-70b-versatile", tier: store.TierT2, rpm: 30, rpd: 1000, priority: 82, contextWindowK: 128},
			{name: "Groq · Llama 3.1 8B Instant", model: "llama-3.1-8b-instant", tier: store.TierT3, rpm: 30, rpd: 14400, priority: 75, contextWindowK: 128},
		},
	},
	{
		envVar: "CEREBRAS_API_KEY", vendor: "cerebras", format: store.FormatOpenAI,
		baseURL: "https://api.cerebras.ai/v1", useProxy: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "Cerebras · Llama 3.3 70B", model: "llama-3.3-70b", tier: store.TierT2, rpm: 30, rpd: 14400, priority: 84, contextWindowK: 128},
		},
	},
	{
		envVar: "MODELSCOPE_API_KEY", vendor: "modelscope", format: store.FormatOpenAI,
		baseURL: "https://api-inference.modelscope.cn/v1", useProxy: false, resetTZ: store.TZShanghai,
		presets: []envKeyPreset{
			{name: "ModelScope · Qwen2.5 72B", model: "Qwen/Qwen2.5-72B-Instruct", tier: store.TierT2, rpm: 30, rpd: 2000, priority: 76, contextWindowK: 128},
		},
	},
	{
		envVar: "SILICONFLOW_API_KEY", vendor: "siliconflow", format: store.FormatOpenAI,
		baseURL: "https://api.siliconflow.cn/v1", useProxy: false, resetTZ: store.TZShanghai,
		presets: []envKeyPreset{
			{name: "SiliconFlow · Qwen2.5 7B Free", model: "Qwen/Qwen2.5-7B-Instruct", tier: store.TierT3, rpm: 60, rpd: 2000, priority: 72, contextWindowK: 64},
		},
	},
	{
		envVar: "NVIDIA_API_KEY", vendor: "nvidia-nim", format: store.FormatOpenAI,
		baseURL: "https://integrate.api.nvidia.com/v1", useProxy: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "NVIDIA NIM · Llama 3.3 70B", model: "meta/llama-3.3-70b-instruct", tier: store.TierT2, rpm: 40, rpd: 1000, priority: 78, contextWindowK: 128},
		},
	},
	{
		envVar: "OPENAI_API_KEY", vendor: "openai", format: store.FormatOpenAI,
		baseURL: "https://api.openai.com/v1", useProxy: true, isPaid: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "OpenAI · GPT-4o mini", model: "gpt-4o-mini", tier: store.TierT2, rpm: 60, rpd: 0, priority: 60, contextWindowK: 128},
		},
	},
	{
		envVar: "ANTHROPIC_API_KEY", vendor: "anthropic", format: store.FormatAnthropic,
		baseURL: "https://api.anthropic.com", useProxy: true, isPaid: true, resetTZ: store.TZUTC,
		presets: []envKeyPreset{
			{name: "Anthropic · Claude 3.5 Haiku", model: "claude-3-5-haiku-latest", tier: store.TierT2, rpm: 50, rpd: 0, priority: 60, contextWindowK: 200},
		},
	},
}

func scanEnvAPIKeys(lookup func(string) string) (LocalSourceSummary, []LocalDiscoveredNode) {
	sum := LocalSourceSummary{Source: "Shell Env Keys"}
	var detectedVars []string
	var nodes []LocalDiscoveredNode

	for _, spec := range standardEnvProviders {
		val := strings.TrimSpace(lookup(spec.envVar))
		if val == "" {
			continue
		}
		detectedVars = append(detectedVars, spec.envVar)
		for _, pr := range spec.presets {
			nodes = append(nodes, LocalDiscoveredNode{
				Source:         "Shell Env Keys",
				Name:           pr.name,
				Vendor:         spec.vendor,
				Format:         spec.format,
				BaseURL:        spec.baseURL,
				Model:          pr.model,
				Tier:           pr.tier,
				APIKeyPreview:  previewKey(val),
				HasAPIKey:      true,
				IsPaid:         spec.isPaid,
				UseProxy:       spec.useProxy,
				RPMLimit:       pr.rpm,
				RPDLimit:       pr.rpd,
				ResetTZ:        spec.resetTZ,
				MaxConcurrency: 2,
				DialTimeoutMS:  8000,
				ContextWindowK: pr.contextWindowK,
				Priority:       pr.priority,
				Notes:          fmt.Sprintf("从本机环境变量 %s 自动发现", spec.envVar),
				apiKey:         val,
			})
		}
	}

	if len(detectedVars) == 0 {
		sum.Detail = "未检测到已导出的 API Key 环境变量"
		return sum, nil
	}
	sum.Available = true
	sum.Found = len(nodes)
	sum.Detail = fmt.Sprintf("检测到 %s · 可导入 %d 个节点", strings.Join(detectedVars, ", "), len(nodes))
	return sum, nodes
}

func scanGitHubCLI(ctx context.Context) (LocalSourceSummary, []LocalDiscoveredNode) {
	sum := LocalSourceSummary{Source: "GitHub CLI"}
	ghPath := findGHCLI()
	if ghPath == "" {
		sum.Detail = "未安装 gh CLI"
		return sum, nil
	}
	cCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(cCtx, ghPath, "auth", "token").Output()
	if err != nil {
		sum.Detail = "未登录（运行 gh auth login 后可一键免填表接入 GitHub Models Free）"
		return sum, nil
	}
	token := strings.TrimSpace(string(out))
	if token == "" {
		sum.Detail = "未获取到 Token"
		return sum, nil
	}

	presets := []struct {
		model string
		tier  string
		prio  int
	}{
		{"gpt-4o", store.TierT1, 78},
		{"gpt-4o-mini", store.TierT2, 74},
		{"DeepSeek-R1", store.TierT1, 76},
	}
	var nodes []LocalDiscoveredNode
	for _, pr := range presets {
		nodes = append(nodes, LocalDiscoveredNode{
			Source:         "GitHub CLI",
			Name:           "GitHub Models · " + pr.model,
			Vendor:         "github-models",
			Format:         store.FormatOpenAI,
			BaseURL:        "https://models.inference.ai.azure.com",
			Model:          pr.model,
			Tier:           pr.tier,
			APIKeyPreview:  previewKey(token),
			HasAPIKey:      true,
			UseProxy:       true,
			RPMLimit:       10,
			RPDLimit:       150,
			ResetTZ:        store.TZUTC,
			MaxConcurrency: 2,
			DialTimeoutMS:  8000,
			ContextWindowK: 128,
			Priority:       pr.prio,
			Notes:          "通过本机 GitHub CLI (gh auth token) 自动直连 GitHub Models Free",
			apiKey:         token,
		})
	}
	sum.Available = true
	sum.Found = len(nodes)
	sum.Detail = "已检测到 GitHub CLI 登录，可一键直连 GitHub Models Free!"
	return sum, nodes
}

func findGHCLI() string {
	if p, err := exec.LookPath("gh"); err == nil {
		return p
	}
	for _, c := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func dedupKey(baseURL, model, apiKey string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/") + "|" + strings.TrimSpace(model) + "|" + previewKey(apiKey))
}

func previewKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "••••"
	}
	return k[:4] + "••••" + k[len(k)-4:]
}
