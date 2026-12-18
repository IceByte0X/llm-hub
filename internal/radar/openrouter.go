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
	"strconv"
	"strings"
	"time"

	"llm-hub/internal/store"
)

const DefaultOpenRouterModelsURL = "https://openrouter.ai/api/v1/models"

// FetchOpenRouterFree queries OpenRouter's public /api/v1/models catalog and returns zero-priced models.
func FetchOpenRouterFree(ctx context.Context, modelsURL string, globalProxyURL string) ([]store.DiscoveredModel, error) {
	if strings.TrimSpace(modelsURL) == "" {
		modelsURL = DefaultOpenRouterModelsURL
	}
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: 8 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	if p := strings.TrimSpace(globalProxyURL); p != "" {
		if parsed, err := url.Parse(p); err == nil {
			tr.Proxy = http.ProxyURL(parsed)
		}
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}

	client := &http.Client{Transport: tr, Timeout: 20 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LLM-Hub/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch openrouter models: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("openrouter HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	return ParseOpenRouterModels(body)
}

// ParseOpenRouterModels filters OpenRouter /models payload to strictly zero-cost models.
func ParseOpenRouterModels(body []byte) ([]store.DiscoveredModel, error) {
	var payload struct {
		Data []struct {
			ID                  string   `json:"id"`
			Name                string   `json:"name"`
			Description         string   `json:"description"`
			ContextLength       int      `json:"context_length"`
			SupportedParameters []string `json:"supported_parameters"`
			Pricing             struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse openrouter catalog: %w", err)
	}

	var out []store.DiscoveredModel
	for _, m := range payload.Data {
		if !isZeroPrice(m.Pricing.Prompt) || !isZeroPrice(m.Pricing.Completion) {
			continue
		}
		toolCapable := false
		for _, sp := range m.SupportedParameters {
			if strings.EqualFold(sp, "tools") {
				toolCapable = true
				break
			}
		}
		suggested := suggestTierForFreeModel(m.ID, m.ContextLength, toolCapable)
		desc := strings.TrimSpace(m.Description)
		if len([]rune(desc)) > 110 {
			desc = string([]rune(desc)[:110]) + "…"
		}
		out = append(out, store.DiscoveredModel{
			ID:            m.ID,
			Name:          m.Name,
			ContextLength: m.ContextLength,
			ToolCapable:   toolCapable,
			Parameters:    m.SupportedParameters,
			SuggestedTier: suggested,
			Description:   desc,
		})
	}

	// Sort: tool-capable first, then larger context window, then name.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ToolCapable != out[j].ToolCapable {
			return out[i].ToolCapable
		}
		if out[i].ContextLength != out[j].ContextLength {
			return out[i].ContextLength > out[j].ContextLength
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func isZeroPrice(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return false
	}
	return v == 0
}

func suggestTierForFreeModel(id string, ctxLen int, toolCapable bool) string {
	low := strings.ToLower(id)
	if toolCapable && (strings.Contains(low, "r1") || strings.Contains(low, "235b") || strings.Contains(low, "pro") || strings.Contains(low, "coder") || strings.Contains(low, "70b")) {
		return store.TierT2
	}
	if toolCapable && ctxLen >= 64000 {
		return store.TierT2
	}
	return store.TierT3
}
