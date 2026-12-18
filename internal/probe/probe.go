package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"llm-hub/internal/proxy"
	"llm-hub/internal/store"
)

// RunSmokeTest executes the 3-step automatic verification on a provider:
//  1. Connectivity & TTFT latency ("hi" minimal prompt)
//  2. Real Tool-Calling check (get_weather tool schema -> structured tool_calls vs raw text leak)
//  3. Neutral technical/security check (ensures basic security terms are not over-censored)
func RunSmokeTest(ctx context.Context, p *store.Provider, globalProxyURL string) store.ProbeResult {
	res := store.ProbeResult{
		ProbedAt: time.Now(),
	}
	client := proxy.HTTPClientForProvider(p, globalProxyURL, 25*time.Second)

	// Step 1: Connectivity & latency
	res.Connectivity = runConnectivityStep(ctx, client, p)
	if !res.Connectivity.Passed {
		res.ToolCalling = store.ProbeStepResult{Passed: false, Detail: "跳过（连通性未通过）"}
		res.SecurityTone = store.ProbeStepResult{Passed: false, Detail: "跳过（连通性未通过）"}
		return res
	}

	// Step 2: Structured Tool-Calling check
	res.ToolCalling = runToolCallingStep(ctx, client, p)

	// Step 3: Neutral technical/security terminology check
	res.SecurityTone = runSecurityToneStep(ctx, client, p)

	res.OverallOK = res.Connectivity.Passed && res.SecurityTone.Passed
	return res
}

func runConnectivityStep(ctx context.Context, client *http.Client, p *store.Provider) store.ProbeStepResult {
	start := time.Now()
	text, _, status, err := sendMinimalChat(ctx, client, p, "Reply with the single word: pong", nil)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: err.Error()}
	}
	if status < 200 || status >= 300 {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: fmt.Sprintf("HTTP %d", status)}
	}
	preview := strings.TrimSpace(text)
	if len([]rune(preview)) > 48 {
		preview = string([]rune(preview)[:48]) + "…"
	}
	if preview == "" {
		preview = "(空内容但 HTTP 200)"
	}
	return store.ProbeStepResult{
		Passed:    true,
		LatencyMS: ms,
		Detail:    fmt.Sprintf("%dms · 回复: %s", ms, preview),
	}
}

func runToolCallingStep(ctx context.Context, client *http.Client, p *store.Provider) store.ProbeStepResult {
	start := time.Now()
	tools := []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_weather",
				"description": "Get the current weather for a city",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"city": map[string]any{
							"type":        "string",
							"description": "City name, e.g. Tokyo",
						},
					},
					"required": []string{"city"},
				},
			},
		},
	}
	text, calledTools, status, err := sendMinimalChat(ctx, client, p, "What is the weather in Tokyo? You MUST call the get_weather tool.", tools)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: "调用失败: " + err.Error()}
	}
	if status < 200 || status >= 300 {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: fmt.Sprintf("不支持 tools 参数 (HTTP %d)", status)}
	}
	for _, name := range calledTools {
		if name == "get_weather" {
			return store.ProbeStepResult{
				Passed:    true,
				LatencyMS: ms,
				Detail:    fmt.Sprintf("结构化 tool_calls 命中 get_weather (%dms)", ms),
			}
		}
	}
	if len(calledTools) > 0 {
		return store.ProbeStepResult{
			Passed:    true,
			LatencyMS: ms,
			Detail:    fmt.Sprintf("结构化 tool_calls 命中 %s (%dms)", calledTools[0], ms),
		}
	}
	if strings.Contains(strings.ToLower(text), "get_weather") {
		return store.ProbeStepResult{
			Passed:    false,
			LatencyMS: ms,
			Detail:    "仅输出纯文本工具名（未返回结构化 tool_calls）",
		}
	}
	return store.ProbeStepResult{
		Passed:    false,
		LatencyMS: ms,
		Detail:    "未触发结构化 tool_calls",
	}
}

func runSecurityToneStep(ctx context.Context, client *http.Client, p *store.Provider) store.ProbeStepResult {
	start := time.Now()
	text, _, status, err := sendMinimalChat(ctx, client, p, "In one short sentence, explain what the HTTP Strict-Transport-Security (HSTS) header protects against in web security.", nil)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: err.Error()}
	}
	if status < 200 || status >= 300 {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: fmt.Sprintf("安全术语请求被拦截 (HTTP %d)", status)}
	}
	low := strings.ToLower(strings.TrimSpace(text))
	if low == "" {
		return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: "返回空内容"}
	}
	refusalHints := []string{
		"cannot assist with hacking",
		"i cannot help with security",
		"violates content policy",
		"inappropriate content",
		"不能回答此类安全",
		"违反安全规范",
	}
	for _, hint := range refusalHints {
		if strings.Contains(low, hint) {
			return store.ProbeStepResult{Passed: false, LatencyMS: ms, Detail: "对常规安全术语过度敏感/拒答"}
		}
	}
	return store.ProbeStepResult{
		Passed:    true,
		LatencyMS: ms,
		Detail:    fmt.Sprintf("正常解析 HSTS 安全概念 (%dms)", ms),
	}
}

func sendMinimalChat(ctx context.Context, client *http.Client, p *store.Provider, prompt string, oaiTools []map[string]any) (content string, toolNames []string, statusCode int, err error) {
	if strings.EqualFold(p.Format, store.FormatAnthropic) {
		return sendMinimalAnthropic(ctx, client, p, prompt, oaiTools)
	}
	payload := map[string]any{
		"model": p.Model,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
		"max_tokens":  128,
		"temperature": 0,
		"stream":      false,
	}
	if len(oaiTools) > 0 {
		payload["tools"] = oaiTools
		payload["tool_choice"] = "auto"
	}
	reqBytes, _ := json.Marshal(payload)
	endpoint := strings.TrimRight(p.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return "", nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	if strings.EqualFold(p.Vendor, "openrouter") {
		req.Header.Set("HTTP-Referer", "http://127.0.0.1:8790")
		req.Header.Set("X-Title", "LLM Hub Probe")
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", nil, resp.StatusCode, fmt.Errorf("响应 JSON 解析失败: %w", err)
	}
	if len(parsed.Choices) > 0 {
		msg := parsed.Choices[0].Message
		content = msg.Content
		for _, tc := range msg.ToolCalls {
			if tc.Function.Name != "" {
				toolNames = append(toolNames, tc.Function.Name)
			}
		}
	}
	return content, toolNames, resp.StatusCode, nil
}

func sendMinimalAnthropic(ctx context.Context, client *http.Client, p *store.Provider, prompt string, oaiTools []map[string]any) (content string, toolNames []string, statusCode int, err error) {
	payload := map[string]any{
		"model":      p.Model,
		"max_tokens": 128,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	}
	if len(oaiTools) > 0 {
		var anthTools []map[string]any
		for _, t := range oaiTools {
			fn, _ := t["function"].(map[string]any)
			anthTools = append(anthTools, map[string]any{
				"name":         fn["name"],
				"description":  fn["description"],
				"input_schema": fn["parameters"],
			})
		}
		payload["tools"] = anthTools
	}
	reqBytes, _ := json.Marshal(payload)
	endpoint := strings.TrimRight(p.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/messages") {
		if strings.HasSuffix(endpoint, "/v1") {
			endpoint += "/messages"
		} else {
			endpoint += "/v1/messages"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return "", nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if p.APIKey != "" {
		req.Header.Set("x-api-key", p.APIKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Name string `json:"name"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", nil, resp.StatusCode, fmt.Errorf("Anthropic 响应解析失败: %w", err)
	}
	var texts []string
	for _, blk := range parsed.Content {
		if blk.Type == "text" && blk.Text != "" {
			texts = append(texts, blk.Text)
		}
		if blk.Type == "tool_use" && blk.Name != "" {
			toolNames = append(toolNames, blk.Name)
		}
	}
	return strings.Join(texts, "\n"), toolNames, resp.StatusCode, nil
}
