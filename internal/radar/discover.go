package radar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"llm-hub/internal/store"
)

// TemplatePingResult reports live reachability and latency for a curated vendor template.
type TemplatePingResult struct {
	Key        string `json:"key"`
	Reachable  bool   `json:"reachable"`
	LatencyMS  int64  `json:"latency_ms"`
	ViaProxy   bool   `json:"via_proxy"`
	StatusCode int    `json:"status_code"`
	Error      string `json:"error,omitempty"`
}

// RemoteModelInfo represents one model returned by an upstream /models endpoint.
type RemoteModelInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	OwnedBy       string `json:"owned_by,omitempty"`
	ContextLength int    `json:"context_length,omitempty"`
}

// PingTemplates concurrently checks reachability and latency for all curated templates.
func PingTemplates(ctx context.Context, templates []ProviderTemplate, globalProxyURL string) []TemplatePingResult {
	results := make([]TemplatePingResult, len(templates))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)

	for i, tpl := range templates {
		wg.Add(1)
		go func(idx int, t ProviderTemplate) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = pingOneTemplate(ctx, t, globalProxyURL)
		}(i, tpl)
	}
	wg.Wait()
	return results
}

func pingOneTemplate(ctx context.Context, t ProviderTemplate, globalProxyURL string) TemplatePingResult {
	timeout := 3500 * time.Millisecond
	if t.Region == "local" {
		timeout = 1800 * time.Millisecond
	}
	pCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	viaProxy := false
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: timeout,
		}).DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
	}
	if t.UseProxy {
		if raw := strings.TrimSpace(globalProxyURL); raw != "" {
			if parsed, err := url.Parse(raw); err == nil {
				tr.Proxy = http.ProxyURL(parsed)
				viaProxy = true
			}
		} else {
			tr.Proxy = http.ProxyFromEnvironment
		}
	} else {
		tr.Proxy = nil
	}
	defer tr.CloseIdleConnections()

	target := strings.TrimRight(strings.TrimSpace(t.BaseURL), "/")
	if target != "" && !strings.HasSuffix(target, "/models") {
		target += "/models"
	}

	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, target, nil)
	if err != nil {
		return TemplatePingResult{Key: t.Key, Reachable: false, ViaProxy: viaProxy, Error: err.Error()}
	}
	req.Header.Set("User-Agent", "LLM-Hub-Radar/1.0")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Transport: tr, Timeout: timeout}
	start := time.Now()
	resp, err := client.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return TemplatePingResult{
			Key:       t.Key,
			Reachable: false,
			LatencyMS: ms,
			ViaProxy:  viaProxy,
			Error:     shortNetErr(err),
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	// Any valid HTTP response (including 401/403/404/405) proves TCP+TLS+HTTP reachability to the vendor endpoint.
	reachable := resp.StatusCode > 0 && resp.StatusCode < 500
	return TemplatePingResult{
		Key:        t.Key,
		Reachable:  reachable,
		LatencyMS:  ms,
		ViaProxy:   viaProxy,
		StatusCode: resp.StatusCode,
	}
}

func shortNetErr(err error) string {
	s := err.Error()
	if len(s) > 96 {
		return s[:96] + "…"
	}
	return s
}

// FetchProviderModels queries an upstream provider's /models endpoint and returns sorted model IDs.
func FetchProviderModels(ctx context.Context, baseURL, apiKey, format string, useProxy bool, proxyURL, globalProxyURL string) ([]RemoteModelInfo, error) {
	endpoint := buildModelsEndpoint(baseURL, format)
	if endpoint == "" {
		return nil, fmt.Errorf("base_url 不能为空")
	}

	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: 8 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		DisableKeepAlives:     true,
	}
	if useProxy {
		raw := strings.TrimSpace(proxyURL)
		if raw == "" {
			raw = strings.TrimSpace(globalProxyURL)
		}
		if raw != "" {
			if parsed, err := url.Parse(raw); err == nil {
				tr.Proxy = http.ProxyURL(parsed)
			}
		} else {
			tr.Proxy = http.ProxyFromEnvironment
		}
	} else {
		tr.Proxy = nil
	}
	defer tr.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LLM-Hub/1.0")
	key := strings.TrimSpace(apiKey)
	if strings.EqualFold(format, store.FormatAnthropic) {
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	client := &http.Client{Transport: tr, Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 %s 失败: %w", endpoint, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return nil, fmt.Errorf("上游 /models 返回 HTTP %d: %s", resp.StatusCode, msg)
	}
	return ParseModelsList(body)
}

func buildModelsEndpoint(baseURL, format string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b == "" {
		return ""
	}
	if strings.HasSuffix(b, "/chat/completions") {
		b = strings.TrimSuffix(b, "/chat/completions")
	}
	if strings.HasSuffix(b, "/messages") {
		b = strings.TrimSuffix(b, "/messages")
	}
	if strings.HasSuffix(b, "/models") {
		return b
	}
	if strings.EqualFold(format, store.FormatAnthropic) {
		if strings.HasSuffix(b, "/v1") {
			return b + "/models"
		}
		return b + "/v1/models"
	}
	return b + "/models"
}

// ParseModelsList parses OpenAI (`data[].id`), Anthropic (`/v1/models` `data[].id`),
// or Ollama (`models[].name`) model catalog payloads into a deduplicated sorted list.
func ParseModelsList(body []byte) ([]RemoteModelInfo, error) {
	var payload struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			DisplayName   string `json:"display_name"`
			OwnedBy       string `json:"owned_by"`
			ContextLength int    `json:"context_length"`
		} `json:"data"`
		Models []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析 /models 响应失败: %w", err)
	}

	seen := make(map[string]bool)
	var out []RemoteModelInfo

	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(m.DisplayName)
		if name == "" {
			name = strings.TrimSpace(m.Name)
		}
		out = append(out, RemoteModelInfo{
			ID:            id,
			Name:          name,
			OwnedBy:       strings.TrimSpace(m.OwnedBy),
			ContextLength: m.ContextLength,
		})
	}
	for _, m := range payload.Models {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			id = strings.TrimSpace(m.Name)
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(m.DisplayName)
		if name == "" {
			name = strings.TrimSpace(m.Name)
		}
		out = append(out, RemoteModelInfo{
			ID:   id,
			Name: name,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID)
	})
	return out, nil
}
