package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"llm-hub/internal/integrate"
	"llm-hub/internal/probe"
	"llm-hub/internal/proxy"
	"llm-hub/internal/radar"
	"llm-hub/internal/router"
	"llm-hub/internal/store"
	"llm-hub/internal/system"
	"llm-hub/web"
)

const Version = "1.2.0"

// Server exposes both OpenAI/Anthropic LLM gateway routes and management/UI routes.
type Server struct {
	store      *store.Store
	router     *router.Router
	proxy      *proxy.Proxy
	broker     *sseBroker
	startedAt  time.Time
	listenAddr string
	listenPort int
	mux        *http.ServeMux

	// Configurable for tests & custom paths
	openRouterURL string
	plistPath     string
	binaryPath    string
	logPath       string
}

// New creates a configured Server ready to attach to net/http.
func New(s *store.Store, listenAddr string, listenPort int) *Server {
	r := router.New(s)
	p := proxy.New(s, r)
	srv := &Server{
		store:         s,
		router:        r,
		proxy:         p,
		broker:        newSSEBroker(),
		startedAt:     time.Now(),
		listenAddr:    listenAddr,
		listenPort:    listenPort,
		mux:           http.NewServeMux(),
		openRouterURL: radar.DefaultOpenRouterModelsURL,
		plistPath:     system.DefaultPlistPath(),
		binaryPath:    system.DefaultAppBinary,
		logPath:       system.DefaultLogPath(),
	}
	p.SetOnLog(func(entry store.RequestLog) {
		fx := s.GetSettings().FXRateCNY
		if fx <= 0 {
			fx = 7.25
		}
		srv.broker.Publish("request_completed", map[string]any{
			"log":       entry,
			"fx_rate":   fx,
			"saved_cny": entry.SavedUSD * fx,
		})
	})
	srv.registerRoutes()
	return srv
}

// SetOpenRouterURL overrides the OpenRouter catalog URL (used in tests).
func (s *Server) SetOpenRouterURL(u string) {
	s.openRouterURL = u
}

// SetAutoStartPaths overrides LaunchAgent plist/binary/log paths (used in tests).
func (s *Server) SetAutoStartPaths(plistPath, binaryPath, logPath string) {
	s.plistPath = plistPath
	s.binaryPath = binaryPath
	s.logPath = logPath
}

// StartBackground runs startup proxy auto-detection and periodic OpenRouter :free radar auto-sync.
func (s *Server) StartBackground(ctx context.Context) {
	// 1. Auto-detect macOS/env system proxy if none configured yet
	st := s.store.GetSettings()
	if strings.TrimSpace(st.GlobalProxyURL) == "" {
		detected := radar.DetectSystemProxyInfo()
		if detected.ProxyURL != "" {
			if _, err := s.store.UpdateSettings(func(cfg *store.Settings) {
				if strings.TrimSpace(cfg.GlobalProxyURL) == "" {
					cfg.GlobalProxyURL = detected.ProxyURL
				}
			}); err == nil {
				log.Printf("[llm-hubd] auto-detected system proxy %s (%s)", detected.ProxyURL, detected.Source)
			}
		}
	}

	// 2. Async initial OpenRouter :free radar refresh (if empty or older than 6h) + 6h ticker
	go func() {
		cache := s.store.GetRadarCache()
		needsRefresh := len(cache.Models) == 0 || cache.UpdatedAt == nil || time.Since(*cache.UpdatedAt) > 6*time.Hour
		if needsRefresh {
			s.refreshRadarBackground(ctx)
		}

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.refreshRadarBackground(ctx)
			}
		}
	}()
}

func (s *Server) refreshRadarBackground(parent context.Context) {
	rCtx, cancel := context.WithTimeout(parent, 22*time.Second)
	defer cancel()
	settings := s.store.GetSettings()
	models, err := radar.FetchOpenRouterFree(rCtx, s.openRouterURL, settings.GlobalProxyURL)
	if err != nil {
		log.Printf("[llm-hubd] background OpenRouter radar sync skipped/failed: %v", err)
		return
	}
	now := time.Now()
	rc := store.RadarCache{
		UpdatedAt: &now,
		Source:    s.openRouterURL,
		Models:    models,
	}
	_ = s.store.SaveRadarCache(rc)
	log.Printf("[llm-hubd] background OpenRouter radar synced %d :free models", len(models))
	s.broker.Publish("radar_updated", map[string]any{
		"count":      len(models),
		"updated_at": now,
	})
}

// Handler returns the root HTTP handler with CORS and panic recovery.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, x-api-key, anthropic-version, X-Client-App")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	// Gateway & health endpoints
	s.mux.HandleFunc("/health", s.handleHealth)
	s.mux.HandleFunc("/v1/models", s.handleModels)
	s.mux.HandleFunc("/v1/chat/completions", s.proxy.HandleChatCompletions)
	s.mux.HandleFunc("/v1/messages", s.proxy.HandleAnthropicMessages)

	// Management APIs
	s.mux.HandleFunc("/api/events", s.handleEvents)
	s.mux.HandleFunc("/api/overview", s.handleOverview)
	s.mux.HandleFunc("/api/providers", s.handleProvidersCollection)
	s.mux.HandleFunc("/api/providers/batch", s.handleProvidersBatch)
	s.mux.HandleFunc("/api/providers/discover-models", s.handleDiscoverModels)
	s.mux.HandleFunc("/api/providers/magic-parse", s.handleMagicParse)
	s.mux.HandleFunc("/api/providers/magic-import", s.handleMagicImport)
	s.mux.HandleFunc("/api/providers/probe-all", s.handleProbeAll)
	s.mux.HandleFunc("/api/providers/", s.handleProviderItem)
	s.mux.HandleFunc("/api/radar/templates", s.handleRadarTemplates)
	s.mux.HandleFunc("/api/radar/promos/parse", s.handleRadarPromosParse)
	s.mux.HandleFunc("/api/radar/promos/", s.handleRadarPromoItem)
	s.mux.HandleFunc("/api/radar/promos", s.handleRadarPromos)
	s.mux.HandleFunc("/api/radar/ping", s.handleRadarPing)
	s.mux.HandleFunc("/api/radar/refresh", s.handleRadarRefresh)
	s.mux.HandleFunc("/api/radar/openrouter/sync", s.handleRadarOpenRouterSync)
	s.mux.HandleFunc("/api/settings", s.handleSettings)
	s.mux.HandleFunc("/api/system/proxy-detect", s.handleSystemProxyDetect)
	s.mux.HandleFunc("/api/system/autostart", s.handleSystemAutoStart)
	s.mux.HandleFunc("/api/integrate/scan-local", s.handleScanLocal)
	s.mux.HandleFunc("/api/integrate/import-local", s.handleImportLocal)
	s.mux.HandleFunc("/api/config/export", s.handleConfigExport)
	s.mux.HandleFunc("/api/config/import", s.handleConfigImport)
	s.mux.HandleFunc("/api/logs", s.handleLogs)
	s.mux.HandleFunc("/api/playground", s.handlePlayground)

	// Embedded Web UI
	staticFS, _ := fs.Sub(web.Assets, ".")
	fileServer := http.FileServer(http.FS(staticFS))
	s.mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Content-Type", "font/woff2")
			w.Header().Set("Cache-Control", "public, max-age=86400")
		}
		fileServer.ServeHTTP(w, r)
	}))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	providers := s.store.ListProviders()
	tiers := map[string]map[string]int{
		"t1": {"total": 0, "healthy": 0},
		"t2": {"total": 0, "healthy": 0},
		"t3": {"total": 0, "healthy": 0},
	}
	for _, p := range providers {
		if _, ok := tiers[p.Tier]; !ok {
			continue
		}
		tiers[p.Tier]["total"]++
		if s.router.RuntimeStatus(p).HealthStatus == "healthy" {
			tiers[p.Tier]["healthy"]++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":    "llm-hubd",
		"status":     "ok",
		"version":    Version,
		"addr":       s.listenAddr,
		"port":       s.listenPort,
		"uptime_sec": int64(time.Since(s.startedAt).Seconds()),
		"tiers":      tiers,
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	nowUnix := time.Now().Unix()
	models := []map[string]any{
		{"id": "tier-t1", "object": "model", "created": nowUnix, "owned_by": "llm-hub", "description": "T1 深度推理 / 规划池"},
		{"id": "tier-t2", "object": "model", "created": nowUnix, "owned_by": "llm-hub", "description": "T2 稳定工具调用执行池"},
		{"id": "tier-t3", "object": "model", "created": nowUnix, "owned_by": "llm-hub", "description": "T3 零成本 / 极速 / 本地侦察池"},
		{"id": "tier-auto", "object": "model", "created": nowUnix, "owned_by": "llm-hub", "description": "智能路由（有 tools -> T2/T1，无 tools -> T3/T2）"},
	}

	seen := map[string]bool{
		"tier-t1": true, "tier-t2": true, "tier-t3": true, "tier-auto": true,
	}
	for _, p := range s.store.ListProviders() {
		if !p.Enabled {
			continue
		}
		rt := s.router.RuntimeStatus(p)
		if rt.HealthStatus != "healthy" && rt.HealthStatus != "busy" {
			continue
		}
		if !seen[p.Model] {
			seen[p.Model] = true
			models = append(models, map[string]any{
				"id":       p.Model,
				"object":   "model",
				"created":  p.CreatedAt.Unix(),
				"owned_by": p.Vendor,
			})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   models,
	})
}

type providerView struct {
	*store.Provider
	APIKeyPreview string                 `json:"api_key_preview"`
	HasAPIKey     bool                   `json:"has_api_key"`
	Runtime       router.RuntimeSnapshot `json:"runtime"`
}

func (s *Server) toProviderView(p *store.Provider) providerView {
	cp := *p
	rawKey := cp.APIKey
	cp.APIKey = "" // Never expose full secret key in GET responses
	return providerView{
		Provider:      &cp,
		APIKeyPreview: maskKey(rawKey),
		HasAPIKey:     strings.TrimSpace(rawKey) != "",
		Runtime:       s.router.RuntimeStatus(p),
	}
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	settings := s.store.GetSettings()
	providers := s.store.ListProviders()
	clientStats, totalSavedUSD := s.store.TodayClientStats()
	logs := s.store.ListLogs(30)

	var todaySavedUSD float64
	var todayRequests int64
	var todayTokens int64
	var todayFreeReqs int64
	byClient := map[string]store.ClientDailyStats{
		"Claude Code": {Client: "Claude Code"},
		"Cursor":      {Client: "Cursor"},
		"Local":       {Client: "Local"},
	}
	for _, cs := range clientStats {
		todaySavedUSD += cs.SavedUSD
		todayRequests += cs.Requests
		todayFreeReqs += cs.FreeRequests
		todayTokens += cs.TotalTokens
		byClient[cs.Client] = cs
	}

	type tierSummary struct {
		Tier           string `json:"tier"`
		Label          string `json:"label"`
		Subtitle       string `json:"subtitle"`
		Total          int    `json:"total"`
		Enabled        int    `json:"enabled"`
		Healthy        int    `json:"healthy"`
		FreeCount      int    `json:"free_count"`
		ToolCapable    int    `json:"tool_capable"`
		DailyUsedRPD   int    `json:"daily_used_rpd"`
		DailyLimitRPD  int    `json:"daily_limit_rpd"`
		HasUnlimited   bool   `json:"has_unlimited"`
		NextResetInSec int64  `json:"next_reset_in_sec"`
	}

	tiers := map[string]*tierSummary{
		"t1": {Tier: "t1", Label: "Tier T1 · 强推理 / 规划池", Subtitle: "深度分析与高难度决策"},
		"t2": {Tier: "t2", Label: "Tier T2 · 工具调用主力池", Subtitle: "AI Agent / IDE 稳定工具执行"},
		"t3": {Tier: "t3", Label: "Tier T3 · 零成本 / 极速 / 本地池", Subtitle: "高频任务、摘要与本地 Ollama / llama.cpp"},
	}
	for _, p := range providers {
		ts, ok := tiers[p.Tier]
		if !ok {
			continue
		}
		ts.Total++
		if !p.Enabled {
			continue
		}
		ts.Enabled++
		if !p.IsPaid {
			ts.FreeCount++
		}
		if p.ToolCapable {
			ts.ToolCapable++
		}
		rt := s.router.RuntimeStatus(p)
		if rt.HealthStatus == "healthy" || rt.HealthStatus == "busy" {
			ts.Healthy++
		}
		ts.DailyUsedRPD += p.DailyRequests
		if p.RPDLimit > 0 {
			ts.DailyLimitRPD += p.RPDLimit
		} else {
			ts.HasUnlimited = true
		}
		if ts.NextResetInSec == 0 || (rt.NextResetInSec > 0 && rt.NextResetInSec < ts.NextResetInSec) {
			ts.NextResetInSec = rt.NextResetInSec
		}
	}

	radarCache := s.store.GetRadarCache()
	freeDiscovered := len(radarCache.Models)

	writeJSON(w, http.StatusOK, map[string]any{
		"version":         Version,
		"addr":            s.listenAddr,
		"port":            s.listenPort,
		"uptime_sec":      int64(time.Since(s.startedAt).Seconds()),
		"strict_zero_cost": settings.StrictZeroCost,
		"fx_rate_cny":     settings.FXRateCNY,
		"today": map[string]any{
			"saved_usd":     todaySavedUSD,
			"saved_cny":     todaySavedUSD * settings.FXRateCNY,
			"requests":      todayRequests,
			"free_requests": todayFreeReqs,
			"tokens":        todayTokens,
			"by_client":     byClient,
		},
		"cumulative": map[string]any{
			"saved_usd": totalSavedUSD,
			"saved_cny": totalSavedUSD * settings.FXRateCNY,
		},
		"tiers":            []*tierSummary{tiers["t1"], tiers["t2"], tiers["t3"]},
		"provider_count":   len(providers),
		"radar_free_count": freeDiscovered,
		"recent_logs":      logs,
	})
}

func (s *Server) handleProvidersCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		providers := s.store.ListProviders()
		views := make([]providerView, 0, len(providers))
		for _, p := range providers {
			views = append(views, s.toProviderView(p))
		}
		writeJSON(w, http.StatusOK, map[string]any{"providers": views})
	case http.MethodPost:
		var req struct {
			store.Provider
			CloneKeyFromID string `json:"clone_key_from_id"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
			return
		}
		in := req.Provider
		if strings.TrimSpace(in.BaseURL) == "" || strings.TrimSpace(in.Model) == "" {
			writeJSONError(w, http.StatusBadRequest, "base_url 和 model 不能为空")
			return
		}
		if strings.TrimSpace(in.APIKey) == "" && strings.TrimSpace(req.CloneKeyFromID) != "" {
			src, err := s.store.GetProvider(strings.TrimSpace(req.CloneKeyFromID))
			if err != nil {
				writeJSONError(w, http.StatusNotFound, "找不到待克隆 API Key 的源节点")
				return
			}
			in.APIKey = src.APIKey
		}
		created, err := s.store.CreateProvider(&in)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broker.Publish("provider_updated", map[string]any{"action": "created", "id": created.ID})
		writeJSON(w, http.StatusCreated, map[string]any{"provider": s.toProviderView(created)})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleProviderItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/providers/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSONError(w, http.StatusBadRequest, "missing provider id")
		return
	}
	id := parts[0]

	// Sub-actions: /api/providers/{id}/probe or /api/providers/{id}/reset
	if len(parts) == 2 {
		switch parts[1] {
		case "probe":
			if r.Method != http.MethodPost {
				writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			prov, err := s.store.GetProvider(id)
			if err != nil {
				writeJSONError(w, http.StatusNotFound, "未找到该模型节点")
				return
			}
			settings := s.store.GetSettings()
			res := probe.RunSmokeTest(r.Context(), prov, settings.GlobalProxyURL)
			updated, err := s.store.RecordProbe(id, res)
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			s.broker.Publish("provider_updated", map[string]any{"action": "probed", "id": id, "ok": res.OverallOK})
			writeJSON(w, http.StatusOK, map[string]any{
				"probe":    res,
				"provider": s.toProviderView(updated),
			})
			return
		case "reset":
			if r.Method != http.MethodPost {
				writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			var body struct {
				ResetDaily bool `json:"reset_daily"`
				ResetTotal bool `json:"reset_total"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
			updated, err := s.store.ResetProvider(id, body.ResetDaily, body.ResetTotal)
			if err != nil {
				writeJSONError(w, http.StatusNotFound, "未找到该模型节点")
				return
			}
			s.broker.Publish("provider_updated", map[string]any{"action": "reset", "id": id})
			writeJSON(w, http.StatusOK, map[string]any{"provider": s.toProviderView(updated)})
			return
		default:
			writeJSONError(w, http.StatusNotFound, "unknown provider action")
			return
		}
	}

	switch r.Method {
	case http.MethodGet:
		p, err := s.store.GetProvider(id)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, "未找到该模型节点")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"provider": s.toProviderView(p)})
	case http.MethodPut:
		var patch map[string]json.RawMessage
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&patch); err != nil {
			writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
			return
		}
		updated, err := s.store.UpdateProvider(id, func(p *store.Provider) {
			applyProviderPatch(p, patch)
		})
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeJSONError(w, http.StatusNotFound, "未找到该模型节点")
				return
			}
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broker.Publish("provider_updated", map[string]any{"action": "updated", "id": id})
		writeJSON(w, http.StatusOK, map[string]any{"provider": s.toProviderView(updated)})
	case http.MethodDelete:
		if err := s.store.DeleteProvider(id); err != nil {
			writeJSONError(w, http.StatusNotFound, "未找到该模型节点")
			return
		}
		s.broker.Publish("provider_updated", map[string]any{"action": "deleted", "id": id})
		writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func applyProviderPatch(p *store.Provider, patch map[string]json.RawMessage) {
	setStr := func(key string, dst *string) {
		if raw, ok := patch[key]; ok {
			var v string
			if json.Unmarshal(raw, &v) == nil {
				*dst = v
			}
		}
	}
	setInt := func(key string, dst *int) {
		if raw, ok := patch[key]; ok {
			var v int
			if json.Unmarshal(raw, &v) == nil {
				*dst = v
			}
		}
	}
	setInt64 := func(key string, dst *int64) {
		if raw, ok := patch[key]; ok {
			var v int64
			if json.Unmarshal(raw, &v) == nil {
				*dst = v
			}
		}
	}
	setBool := func(key string, dst *bool) {
		if raw, ok := patch[key]; ok {
			var v bool
			if json.Unmarshal(raw, &v) == nil {
				*dst = v
			}
		}
	}

	setStr("name", &p.Name)
	setStr("vendor", &p.Vendor)
	setStr("format", &p.Format)
	setStr("base_url", &p.BaseURL)
	if raw, ok := patch["api_key"]; ok {
		var v string
		if json.Unmarshal(raw, &v) == nil && strings.TrimSpace(v) != "" && v != "__KEEP__" {
			p.APIKey = strings.TrimSpace(v)
		}
	}
	setStr("model", &p.Model)
	setStr("tier", &p.Tier)
	setBool("enabled", &p.Enabled)
	setBool("is_paid", &p.IsPaid)
	setBool("use_proxy", &p.UseProxy)
	setStr("proxy_url", &p.ProxyURL)
	setInt("rpm_limit", &p.RPMLimit)
	setInt("rpd_limit", &p.RPDLimit)
	setInt64("tpd_limit", &p.TPDLimit)
	setInt64("total_token_limit", &p.TotalTokenLimit)
	setInt64("total_req_limit", &p.TotalReqLimit)
	setBool("expiry_boost", &p.ExpiryBoost)
	setBool("budget_guard", &p.BudgetGuard)
	if raw, ok := patch["expires_at"]; ok {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "null" || trimmed == `""` {
			p.ExpiresAt = nil
		} else {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				s = strings.TrimSpace(s)
				if s == "" {
					p.ExpiresAt = nil
				} else if parsed, ok := parseFlexibleTime(s); ok {
					p.ExpiresAt = &parsed
				}
			}
		}
	}
	setStr("reset_tz", &p.ResetTZ)
	setInt("max_concurrency", &p.MaxConcurrency)
	setInt("dial_timeout_ms", &p.DialTimeoutMS)
	setInt("context_window_k", &p.ContextWindowK)
	setBool("tool_capable", &p.ToolCapable)
	setInt("priority", &p.Priority)
	setStr("notes", &p.Notes)
}

func parseFlexibleTime(raw string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	loc := store.LoadLocation(store.TZShanghai)
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (s *Server) combinedPromos(ctx context.Context, includeRemote bool) ([]radar.PromoDrop, string) {
	custom := s.store.ListCustomPromos()
	base := radar.CuratedPromoDrops()
	feedErr := ""
	if includeRemote {
		settings := s.store.GetSettings()
		if strings.TrimSpace(settings.PromoFeedURL) != "" {
			fetched, err := radar.FetchPromoFeed(ctx, settings.PromoFeedURL, settings.GlobalProxyURL)
			if err != nil {
				feedErr = err.Error()
			} else {
				base = fetched
			}
		}
	}
	merged := make([]radar.PromoDrop, 0, len(custom)+len(base))
	seen := make(map[string]bool, len(custom)+len(base))
	for _, c := range custom {
		c.IsCustom = true
		if c.ID != "" && !seen[c.ID] {
			seen[c.ID] = true
			merged = append(merged, c)
		}
	}
	for _, b := range base {
		if !seen[b.ID] {
			seen[b.ID] = true
			merged = append(merged, b)
		}
	}
	return merged, feedErr
}

func (s *Server) handleRadarTemplates(w http.ResponseWriter, r *http.Request) {
	cache := s.store.GetRadarCache()
	settings := s.store.GetSettings()
	now := s.store.Now()
	drops, _ := s.combinedPromos(r.Context(), false)
	writeJSON(w, http.StatusOK, map[string]any{
		"templates":          radar.CuratedTemplates(),
		"promos":             radar.EvaluatePromos(drops, now),
		"promo_feed_url":     settings.PromoFeedURL,
		"openrouter_free":    cache,
		"openrouter_key_set": strings.TrimSpace(settings.OpenRouterAPIKey) != "",
	})
}

func (s *Server) handleRadarPromos(w http.ResponseWriter, r *http.Request) {
	settings := s.store.GetSettings()
	now := s.store.Now()
	switch r.Method {
	case http.MethodGet:
		drops, feedErr := s.combinedPromos(r.Context(), true)
		writeJSON(w, http.StatusOK, map[string]any{
			"promos":         radar.EvaluatePromos(drops, now),
			"promo_feed_url": settings.PromoFeedURL,
			"feed_error":     feedErr,
		})
	case http.MethodPost:
		var req struct {
			Promo  *store.PromoDrop  `json:"promo"`
			Promos []store.PromoDrop `json:"promos"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
			return
		}
		items := req.Promos
		if req.Promo != nil {
			items = append(items, *req.Promo)
		}
		if len(items) == 0 {
			writeJSONError(w, http.StatusBadRequest, "未提供有效情报条目")
			return
		}
		if _, err := s.store.SaveCustomPromos(items); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		drops, _ := s.combinedPromos(r.Context(), false)
		s.broker.Publish("radar_updated", map[string]any{"action": "promo_saved", "count": len(items)})
		writeJSON(w, http.StatusCreated, map[string]any{
			"saved":  len(items),
			"promos": radar.EvaluatePromos(drops, now),
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleRadarPromoItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/radar/promos/"), "/")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "missing promo id")
		return
	}
	if err := s.store.DeleteCustomPromo(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeJSONError(w, http.StatusNotFound, "未找到该自定义情报")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	drops, _ := s.combinedPromos(r.Context(), false)
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": id,
		"promos":  radar.EvaluatePromos(drops, s.store.Now()),
	})
}

func (s *Server) handleRadarPromosParse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		RawText string `json:"raw_text"`
		Save    bool   `json:"save"`
		UseLLM  *bool  `json:"use_llm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}
	raw := strings.TrimSpace(req.RawText)
	if raw == "" {
		writeJSONError(w, http.StatusBadRequest, "请先粘贴免费 Token 情报文案或链接")
		return
	}

	useLLM := true
	if req.UseLLM != nil {
		useLLM = *req.UseLLM
	}

	var llmFn radar.PromoLLMFunc
	if useLLM {
		llmFn = s.callPoolModelForPromoParse
	}

	res := radar.ParsePromoText(r.Context(), raw, s.store.Now(), llmFn)
	savedCount := 0
	if req.Save && len(res.Promos) > 0 {
		toSave := make([]store.PromoDrop, 0, len(res.Promos))
		for _, v := range res.Promos {
			toSave = append(toSave, v.PromoDrop)
		}
		if _, err := s.store.SaveCustomPromos(toSave); err == nil {
			savedCount = len(toSave)
			s.broker.Publish("radar_updated", map[string]any{"action": "promo_parsed", "saved": savedCount})
		}
	}

	drops, _ := s.combinedPromos(r.Context(), false)
	writeJSON(w, http.StatusOK, map[string]any{
		"method":          res.Method,
		"model_used":      res.ModelUsed,
		"fallback_reason": res.FallbackReason,
		"parsed":          res.Promos,
		"saved":           savedCount,
		"promos":          radar.EvaluatePromos(drops, s.store.Now()),
	})
}

// callPoolModelForPromoParse uses an available in-pool model (preferring free nodes) to extract structured promo JSON.
func (s *Server) callPoolModelForPromoParse(ctx context.Context, systemPrompt, userPrompt string) (string, string, error) {
	sel, err := s.router.Select(router.SelectRequest{
		RequestedModel: "tier-auto",
		HasTools:       false,
	})
	if err != nil {
		return "", "", fmt.Errorf("模型池暂无在线节点，已自动切换本地正则解析")
	}
	defer sel.Release()

	p := sel.Provider
	pCtx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()

	settings := s.store.GetSettings()
	client := proxy.HTTPClientForProvider(p, settings.GlobalProxyURL, 14*time.Second)

	if strings.EqualFold(p.Format, store.FormatAnthropic) {
		payload := map[string]any{
			"model":      p.Model,
			"max_tokens": 1200,
			"system":     systemPrompt,
			"messages": []map[string]any{
				{"role": "user", "content": userPrompt},
			},
		}
		b, _ := json.Marshal(payload)
		ep := strings.TrimRight(p.BaseURL, "/")
		if !strings.HasSuffix(ep, "/messages") {
			if strings.HasSuffix(ep, "/v1") {
				ep += "/messages"
			} else {
				ep += "/v1/messages"
			}
		}
		req, err := http.NewRequestWithContext(pCtx, http.MethodPost, ep, bytes.NewReader(b))
		if err != nil {
			return "", p.Name, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		if p.APIKey != "" {
			req.Header.Set("x-api-key", p.APIKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", p.Name, err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", p.Name, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var parsed struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return "", p.Name, err
		}
		var texts []string
		for _, blk := range parsed.Content {
			if blk.Type == "text" && blk.Text != "" {
				texts = append(texts, blk.Text)
			}
		}
		return strings.Join(texts, "\n"), p.Name, nil
	}

	payload := map[string]any{
		"model": p.Model,
		"messages": []map[string]any{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"max_tokens":  1200,
		"temperature": 0.1,
		"stream":      false,
	}
	b, _ := json.Marshal(payload)
	ep := strings.TrimRight(p.BaseURL, "/")
	if !strings.HasSuffix(ep, "/chat/completions") {
		ep += "/chat/completions"
	}
	req, err := http.NewRequestWithContext(pCtx, http.MethodPost, ep, bytes.NewReader(b))
	if err != nil {
		return "", p.Name, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	if strings.EqualFold(p.Vendor, "openrouter") {
		req.Header.Set("HTTP-Referer", "http://127.0.0.1:8790")
		req.Header.Set("X-Title", "LLM Hub Promo Parser")
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", p.Name, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", p.Name, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", p.Name, fmt.Errorf("上游响应缺少 choices")
	}
	return parsed.Choices[0].Message.Content, p.Name, nil
}

func (s *Server) handleRadarRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	settings := s.store.GetSettings()
	models, err := radar.FetchOpenRouterFree(r.Context(), s.openRouterURL, settings.GlobalProxyURL)
	now := time.Now()
	if err != nil {
		// Preserve previously cached models if fetch failed (e.g. offline), but return clear error detail
		prev := s.store.GetRadarCache()
		prev.Error = err.Error()
		_ = s.store.SaveRadarCache(prev)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":           "刷新 OpenRouter 免费列表失败（请检查网络或全局代理）: " + err.Error(),
			"openrouter_free": s.store.GetRadarCache(),
		})
		return
	}
	rc := store.RadarCache{
		UpdatedAt: &now,
		Source:    s.openRouterURL,
		Models:    models,
	}
	_ = s.store.SaveRadarCache(rc)
	s.broker.Publish("radar_updated", map[string]any{"count": len(models), "updated_at": now})
	writeJSON(w, http.StatusOK, map[string]any{
		"count":           len(models),
		"openrouter_free": s.store.GetRadarCache(),
	})
}

func (s *Server) handleRadarPing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	settings := s.store.GetSettings()
	results := radar.PingTemplates(r.Context(), radar.CuratedTemplates(), settings.GlobalProxyURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"results":          results,
		"global_proxy_url": settings.GlobalProxyURL,
	})
}

func (s *Server) handleDiscoverModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ProviderID string `json:"provider_id"`
		BaseURL    string `json:"base_url"`
		APIKey     string `json:"api_key"`
		Format     string `json:"format"`
		UseProxy   *bool  `json:"use_proxy"`
		ProxyURL   string `json:"proxy_url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}

	baseURL := strings.TrimSpace(req.BaseURL)
	apiKey := strings.TrimSpace(req.APIKey)
	format := strings.TrimSpace(req.Format)
	proxyURL := strings.TrimSpace(req.ProxyURL)
	useProxy := false
	if req.UseProxy != nil {
		useProxy = *req.UseProxy
	}

	if pid := strings.TrimSpace(req.ProviderID); pid != "" {
		src, err := s.store.GetProvider(pid)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, "未找到指定的源节点")
			return
		}
		if baseURL == "" {
			baseURL = src.BaseURL
		}
		if apiKey == "" {
			apiKey = src.APIKey
		}
		if format == "" {
			format = src.Format
		}
		if req.UseProxy == nil {
			useProxy = src.UseProxy
		}
		if proxyURL == "" {
			proxyURL = src.ProxyURL
		}
	}

	if baseURL == "" {
		writeJSONError(w, http.StatusBadRequest, "base_url 不能为空")
		return
	}
	if format == "" {
		format = store.FormatOpenAI
	}

	settings := s.store.GetSettings()
	models, err := radar.FetchProviderModels(r.Context(), baseURL, apiKey, format, useProxy, proxyURL, settings.GlobalProxyURL)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"models": models,
		"count":  len(models),
	})
}

func (s *Server) handleProvidersBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Base           store.Provider `json:"base"`
		Models         []string       `json:"models"`
		CloneKeyFromID string         `json:"clone_key_from_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}
	if strings.TrimSpace(req.Base.BaseURL) == "" {
		writeJSONError(w, http.StatusBadRequest, "base_url 不能为空")
		return
	}
	if len(req.Models) == 0 {
		writeJSONError(w, http.StatusBadRequest, "请至少勾选一个模型")
		return
	}

	apiKey := strings.TrimSpace(req.Base.APIKey)
	if apiKey == "" && strings.TrimSpace(req.CloneKeyFromID) != "" {
		src, err := s.store.GetProvider(strings.TrimSpace(req.CloneKeyFromID))
		if err != nil {
			writeJSONError(w, http.StatusNotFound, "找不到待克隆 API Key 的源节点")
			return
		}
		apiKey = src.APIKey
	}

	existing := s.store.ListProviders()
	existsSig := make(map[string]bool, len(existing))
	for _, ep := range existing {
		existsSig[strings.ToLower(strings.TrimRight(ep.BaseURL, "/")+"|"+ep.Model)] = true
	}

	var createdViews []providerView
	skipped := 0
	basePrefix := strings.TrimSpace(req.Base.Name)
	if basePrefix == "" {
		basePrefix = strings.TrimSpace(req.Base.Vendor)
	}

	for _, rawModel := range req.Models {
		m := strings.TrimSpace(rawModel)
		if m == "" {
			continue
		}
		sig := strings.ToLower(strings.TrimRight(strings.TrimSpace(req.Base.BaseURL), "/") + "|" + m)
		if existsSig[sig] {
			skipped++
			continue
		}
		item := req.Base
		item.ID = ""
		item.Model = m
		item.APIKey = apiKey
		if basePrefix != "" {
			item.Name = fmt.Sprintf("%s · %s", basePrefix, m)
		} else {
			item.Name = m
		}
		created, err := s.store.CreateProvider(&item)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		existsSig[sig] = true
		createdViews = append(createdViews, s.toProviderView(created))
	}

	if len(createdViews) > 0 {
		s.broker.Publish("provider_updated", map[string]any{"action": "batch_created", "count": len(createdViews)})
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"created":   len(createdViews),
		"skipped":   skipped,
		"providers": createdViews,
	})
}

func (s *Server) handleProbeAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	providers := s.store.ListProviders()
	var targets []*store.Provider
	for _, p := range providers {
		if p.Enabled {
			targets = append(targets, p)
		}
	}

	type probeItem struct {
		ID        string            `json:"id"`
		Name      string            `json:"name"`
		Model     string            `json:"model"`
		Tier      string            `json:"tier"`
		OverallOK bool              `json:"overall_ok"`
		ToolOK    bool              `json:"tool_ok"`
		LatencyMS int64             `json:"latency_ms"`
		Probe     store.ProbeResult `json:"probe"`
	}

	settings := s.store.GetSettings()
	results := make([]probeItem, len(targets))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup

	for i, prov := range targets {
		wg.Add(1)
		go func(idx int, p *store.Provider) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res := probe.RunSmokeTest(r.Context(), p, settings.GlobalProxyURL)
			_, _ = s.store.RecordProbe(p.ID, res)
			results[idx] = probeItem{
				ID:        p.ID,
				Name:      p.Name,
				Model:     p.Model,
				Tier:      p.Tier,
				OverallOK: res.OverallOK,
				ToolOK:    res.ToolCalling.Passed,
				LatencyMS: res.Connectivity.LatencyMS,
				Probe:     res,
			}
		}(i, prov)
	}
	wg.Wait()

	passed, failed, toolPassed := 0, 0, 0
	for _, it := range results {
		if it.OverallOK {
			passed++
		} else {
			failed++
		}
		if it.ToolOK {
			toolPassed++
		}
	}
	s.broker.Publish("provider_updated", map[string]any{
		"action": "probe_all",
		"total":  len(results),
		"passed": passed,
		"failed": failed,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"total":               len(results),
		"passed":              passed,
		"failed":              failed,
		"tool_capable_passed": toolPassed,
		"results":             results,
	})
}

func (s *Server) handleSystemProxyDetect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	res := radar.DetectSystemProxyInfo()
	st := s.store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"proxy_url":            res.ProxyURL,
		"source":               res.Source,
		"current_global_proxy": st.GlobalProxyURL,
	})
}

func (s *Server) handleSystemAutoStart(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, system.GetAutoStartStatus(s.plistPath, s.binaryPath, s.logPath))
	case http.MethodPost:
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
			return
		}
		st, err := system.SetAutoStart(s.plistPath, s.binaryPath, s.logPath, req.Enabled)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleScanLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	opts := integrate.DefaultScanOptions()
	res := integrate.ScanLocalSources(r.Context(), opts, s.store)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleImportLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Sources []string `json:"sources"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req)

	opts := integrate.DefaultScanOptions()
	res, err := integrate.ImportLocalSources(r.Context(), opts, s.store, req.Sources)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]providerView, 0, len(res.Providers))
	for _, p := range res.Providers {
		views = append(views, s.toProviderView(p))
	}
	if res.Imported > 0 {
		s.broker.Publish("provider_updated", map[string]any{"action": "local_scan_import", "imported": res.Imported})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported":  res.Imported,
		"skipped":   res.Skipped,
		"by_source": res.BySource,
		"providers": views,
	})
}

func (s *Server) handleMagicParse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		RawText string `json:"raw_text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}
	res := radar.ParseMagicPaste(req.RawText)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMagicImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		RawText            string `json:"raw_text"`
		AutoSyncOpenRouter *bool  `json:"auto_sync_openrouter"`
		MaxOpenRouterSync  int    `json:"max_openrouter_sync"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}

	parsed := radar.ParseMagicPaste(req.RawText)
	if len(parsed.Candidates) == 0 && !parsed.OpenRouterAutoSync {
		writeJSONError(w, http.StatusBadRequest, parsed.Summary)
		return
	}

	autoSyncOR := true
	if req.AutoSyncOpenRouter != nil {
		autoSyncOR = *req.AutoSyncOpenRouter
	}
	maxOR := req.MaxOpenRouterSync
	if maxOR <= 0 {
		maxOR = 8
	}

	orSyncedAdded, orSyncedUpdated := 0, 0
	if parsed.OpenRouterAutoSync && parsed.OpenRouterKey != "" && autoSyncOR {
		_, _ = s.store.UpdateSettings(func(st *store.Settings) {
			st.OpenRouterAPIKey = parsed.OpenRouterKey
		})
		cache := s.store.GetRadarCache()
		models := cache.Models
		if len(models) == 0 {
			settings := s.store.GetSettings()
			if fetched, err := radar.FetchOpenRouterFree(r.Context(), s.openRouterURL, settings.GlobalProxyURL); err == nil && len(fetched) > 0 {
				now := time.Now()
				_ = s.store.SaveRadarCache(store.RadarCache{UpdatedAt: &now, Source: s.openRouterURL, Models: fetched})
				models = fetched
			}
		}
		if len(models) > 0 {
			if added, updated, _, err := s.store.SyncOpenRouterProviders(parsed.OpenRouterKey, models, maxOR); err == nil {
				orSyncedAdded = added
				orSyncedUpdated = updated
			}
		}
	}

	existing := s.store.ListProviders()
	seen := make(map[string]bool, len(existing))
	for _, ep := range existing {
		seen[strings.ToLower(strings.TrimRight(ep.BaseURL, "/")+"|"+ep.Model+"|"+maskKey(ep.APIKey))] = true
	}

	var createdViews []providerView
	skipped := 0
	for _, c := range parsed.Candidates {
		// If OpenRouter auto-sync already added models from live radar, skip the static openrouter fallback seed
		if c.Vendor == "openrouter" && (orSyncedAdded > 0 || orSyncedUpdated > 0) {
			continue
		}
		sig := strings.ToLower(strings.TrimRight(c.BaseURL, "/") + "|" + c.Model + "|" + maskKey(c.APIKey))
		if seen[sig] {
			skipped++
			continue
		}
		created, err := s.store.CreateProvider(&store.Provider{
			Name:           c.Name,
			Vendor:         c.Vendor,
			Format:         c.Format,
			BaseURL:        c.BaseURL,
			APIKey:         c.APIKey,
			Model:          c.Model,
			Tier:           c.Tier,
			Enabled:        true,
			IsPaid:         false,
			UseProxy:       c.UseProxy,
			RPMLimit:        c.RPMLimit,
			RPDLimit:        c.RPDLimit,
			TPDLimit:        c.TPDLimit,
			TotalTokenLimit: c.TotalTokenLimit,
			BudgetGuard:     c.BudgetGuard,
			ExpiryBoost:     c.ExpiryBoost,
			ResetTZ:         c.ResetTZ,
			MaxConcurrency: c.MaxConcurrency,
			DialTimeoutMS:  c.DialTimeoutMS,
			ContextWindowK: c.ContextWindowK,
			ToolCapable:    c.ToolCapable,
			Priority:       c.Priority,
			Notes:          c.Notes,
		})
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		seen[sig] = true
		createdViews = append(createdViews, s.toProviderView(created))
	}

	totalAdded := len(createdViews) + orSyncedAdded
	if totalAdded > 0 || orSyncedUpdated > 0 {
		s.broker.Publish("provider_updated", map[string]any{"action": "magic_import", "imported": totalAdded})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported":           totalAdded,
		"skipped":            skipped,
		"openrouter_synced":  orSyncedAdded,
		"openrouter_updated": orSyncedUpdated,
		"detected_vendors":   parsed.DetectedVendors,
		"providers":          createdViews,
	})
}

func (s *Server) handleConfigExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	includeKeys := strings.EqualFold(r.URL.Query().Get("include_keys"), "true") || r.URL.Query().Get("include_keys") == "1"
	backup := s.store.ExportConfig(includeKeys)
	if strings.EqualFold(r.URL.Query().Get("download"), "1") || strings.EqualFold(r.URL.Query().Get("download"), "true") {
		suffix := "redacted"
		if includeKeys {
			suffix = "full"
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="llm-hub-backup-%s-%s.json"`, suffix, time.Now().Format("20060102-1504")))
	}
	writeJSON(w, http.StatusOK, backup)
}

func (s *Server) handleConfigImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Mode          string            `json:"mode"`
		SchemaVersion int               `json:"schema_version"`
		Settings      *store.Settings   `json:"settings"`
		Providers     []*store.Provider `json:"providers"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的备份 JSON 格式")
		return
	}
	if req.Settings == nil && len(req.Providers) == 0 {
		writeJSONError(w, http.StatusBadRequest, "备份文件中未包含任何设置或节点数据")
		return
	}
	res, err := s.store.ImportConfig(store.ConfigBackup{
		SchemaVersion: req.SchemaVersion,
		Settings:      req.Settings,
		Providers:     req.Providers,
	}, req.Mode)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broker.Publish("provider_updated", map[string]any{"action": "config_import", "imported": res.ImportedProviders})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRadarOpenRouterSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		APIKey    string `json:"api_key"`
		MaxImport int    `json:"max_import"`
		Refresh   bool   `json:"refresh"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req)
	if req.MaxImport <= 0 {
		req.MaxImport = 8
	}

	cache := s.store.GetRadarCache()
	models := cache.Models
	if len(models) == 0 || req.Refresh {
		settings := s.store.GetSettings()
		fetched, err := radar.FetchOpenRouterFree(r.Context(), s.openRouterURL, settings.GlobalProxyURL)
		if err == nil && len(fetched) > 0 {
			now := time.Now()
			_ = s.store.SaveRadarCache(store.RadarCache{
				UpdatedAt: &now,
				Source:    s.openRouterURL,
				Models:    fetched,
			})
			models = fetched
		} else if len(models) == 0 {
			writeJSONError(w, http.StatusBadGateway, "尚未拉取到 OpenRouter 免费模型列表，请先刷新雷达或检查代理设置")
			return
		}
	}

	added, updated, disabled, err := s.store.SyncOpenRouterProviders(req.APIKey, models, req.MaxImport)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broker.Publish("provider_updated", map[string]any{"action": "openrouter_sync", "added": added, "updated": updated})
	writeJSON(w, http.StatusOK, map[string]any{
		"added":           added,
		"updated":         updated,
		"disabled":        disabled,
		"openrouter_free": s.store.GetRadarCache(),
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		st := s.store.GetSettings()
		writeJSON(w, http.StatusOK, map[string]any{
			"strict_zero_cost":       st.StrictZeroCost,
			"global_proxy_url":       st.GlobalProxyURL,
			"openrouter_key_set":     strings.TrimSpace(st.OpenRouterAPIKey) != "",
			"openrouter_key_preview": maskKey(st.OpenRouterAPIKey),
			"fx_rate_cny":            st.FXRateCNY,
			"promo_feed_url":         st.PromoFeedURL,
		})
	case http.MethodPut:
		var patch map[string]json.RawMessage
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&patch); err != nil {
			writeJSONError(w, http.StatusBadRequest, "无效的 JSON")
			return
		}
		updated, err := s.store.UpdateSettings(func(st *store.Settings) {
			if raw, ok := patch["strict_zero_cost"]; ok {
				var v bool
				if json.Unmarshal(raw, &v) == nil {
					st.StrictZeroCost = v
				}
			}
			if raw, ok := patch["global_proxy_url"]; ok {
				var v string
				if json.Unmarshal(raw, &v) == nil {
					st.GlobalProxyURL = strings.TrimSpace(v)
				}
			}
			if raw, ok := patch["openrouter_api_key"]; ok {
				var v string
				if json.Unmarshal(raw, &v) == nil && v != "__KEEP__" {
					st.OpenRouterAPIKey = strings.TrimSpace(v)
				}
			}
			if raw, ok := patch["fx_rate_cny"]; ok {
				var v float64
				if json.Unmarshal(raw, &v) == nil && v > 0 {
					st.FXRateCNY = v
				}
			}
			if raw, ok := patch["promo_feed_url"]; ok {
				var v string
				if json.Unmarshal(raw, &v) == nil {
					st.PromoFeedURL = strings.TrimSpace(v)
				}
			}
		})
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"strict_zero_cost":       updated.StrictZeroCost,
			"global_proxy_url":       updated.GlobalProxyURL,
			"openrouter_key_set":     strings.TrimSpace(updated.OpenRouterAPIKey) != "",
			"openrouter_key_preview": maskKey(updated.OpenRouterAPIKey),
			"fx_rate_cny":            updated.FXRateCNY,
			"promo_feed_url":         updated.PromoFeedURL,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	limit := 80
	if q := r.URL.Query().Get("limit"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 {
			limit = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logs": s.store.ListLogs(limit),
	})
}

func (s *Server) handlePlayground(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Model    string `json:"model"`
		Prompt   string `json:"prompt"`
		WithTool bool   `json:"with_tool"`
		Client   string `json:"client"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的试跑请求")
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		req.Model = "tier-auto"
	}
	if strings.TrimSpace(req.Prompt) == "" {
		req.Prompt = "用一句话打个招呼，并说明你当前正在为 LLM Hub 省钱引擎服务。"
	}
	client := strings.TrimSpace(req.Client)
	if client == "" {
		client = "Playground"
	}

	payload := map[string]any{
		"model": req.Model,
		"messages": []map[string]any{
			{"role": "user", "content": req.Prompt},
		},
		"stream": false,
	}
	if req.WithTool {
		payload["tools"] = []map[string]any{
			{
				"type": "function",
				"function": map[string]any{
					"name":        "get_weather",
					"description": "查询指定城市天气",
					"parameters": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"city": map[string]any{"type": "string"},
						},
						"required": []string{"city"},
					},
				},
			},
		}
	}

	bodyBytes, _ := json.Marshal(payload)
	inReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(bodyBytes)).WithContext(r.Context())
	inReq.Header.Set("Content-Type", "application/json")
	inReq.Header.Set("X-Client-App", client)

	rec := httptest.NewRecorder()
	start := time.Now()
	s.proxy.HandleChatCompletions(rec, inReq)
	elapsed := time.Since(start).Milliseconds()

	var parsed any
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)

	writeJSON(w, rec.Code, map[string]any{
		"status":     rec.Code,
		"latency_ms": elapsed,
		"provider":   rec.Header().Get("X-LLM-Hub-Provider"),
		"tier":       rec.Header().Get("X-LLM-Hub-Tier"),
		"model":      rec.Header().Get("X-LLM-Hub-Model"),
		"response":   parsed,
		"raw":        rec.Body.String(),
	})
}

func maskKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "••••"
	}
	return k[:4] + "••••" + k[len(k)-4:]
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
