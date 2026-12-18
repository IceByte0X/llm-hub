package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llm-hub/internal/router"
	"llm-hub/internal/store"
)

func TestOpenAIFailoverAndSSEStreaming(t *testing.T) {
	// Upstream 1: always returns 429
	badUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	defer badUpstream.Close()

	// Upstream 2: returns OpenAI SSE stream with reasoning_content + content + usage
	goodUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintln(w, `data: {"id":"chatcmpl-1","choices":[{"delta":{"reasoning_content":"think..."}}]}`)
		_, _ = fmt.Fprintln(w, ``)
		_, _ = fmt.Fprintln(w, `data: {"id":"chatcmpl-1","choices":[{"delta":{"content":"Hello from fallback!"}}]}`)
		_, _ = fmt.Fprintln(w, ``)
		_, _ = fmt.Fprintln(w, `data: {"id":"chatcmpl-1","choices":[],"usage":{"prompt_tokens":40,"completion_tokens":15}}`)
		_, _ = fmt.Fprintln(w, ``)
		_, _ = fmt.Fprintln(w, `data: [DONE]`)
		_, _ = fmt.Fprintln(w, ``)
	}))
	defer goodUpstream.Close()

	s, _ := store.New(t.TempDir())
	_, _ = s.CreateProvider(&store.Provider{
		Name: "Flaky Primary", Vendor: "vendorA", Format: store.FormatOpenAI,
		BaseURL: badUpstream.URL + "/v1", Model: "m-bad", Tier: store.TierT2, Enabled: true, Priority: 90, ToolCapable: true,
	})
	_, _ = s.CreateProvider(&store.Provider{
		Name: "Healthy Backup", Vendor: "vendorB", Format: store.FormatOpenAI,
		BaseURL: goodUpstream.URL + "/v1", Model: "m-good", Tier: store.TierT2, Enabled: true, Priority: 50, ToolCapable: true,
	})

	p := New(s, router.New(s))
	reqBody := `{"model":"tier-t2","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer sk-cursor")
	rec := httptest.NewRecorder()

	p.HandleChatCompletions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after failover, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Hello from fallback!") {
		t.Fatalf("expected streamed content, got: %s", rec.Body.String())
	}
	if rec.Header().Get("X-LLM-Hub-Provider") != "Healthy Backup" {
		t.Fatalf("expected Healthy Backup header, got %q", rec.Header().Get("X-LLM-Hub-Provider"))
	}

	// Verify Cursor client attribution & token stats
	stats, _ := s.TodayClientStats()
	foundCursor := false
	for _, cs := range stats {
		if cs.Client == "Cursor" && cs.TotalTokens == 55 {
			foundCursor = true
		}
	}
	if !foundCursor {
		t.Fatalf("expected Cursor stats with 55 tokens, got %+v", stats)
	}
}

func TestAnthropicBridgeToOpenAINonStreamAndStream(t *testing.T) {
	// Mock OpenAI server that handles both non-stream tool_calls and SSE streaming
	oaiUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintln(w, `data: {"id":"c1","choices":[{"delta":{"content":"Streamed "}}]}`)
			_, _ = fmt.Fprintln(w, ``)
			_, _ = fmt.Fprintln(w, `data: {"id":"c1","choices":[{"delta":{"content":"Anthropic!"},"finish_reason":"stop"}]}`)
			_, _ = fmt.Fprintln(w, ``)
			_, _ = fmt.Fprintln(w, `data: [DONE]`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"chatcmpl-tool",
			"model":"free-model",
			"choices":[{
				"finish_reason":"tool_calls",
				"message":{
					"role":"assistant",
					"content":"",
					"tool_calls":[{
						"id":"call_1",
						"type":"function",
						"function":{"name":"get_weather","arguments":"{\"city\":\"Tokyo\"}"}
					}]
				}
			}],
			"usage":{"prompt_tokens":30,"completion_tokens":12}
		}`))
	}))
	defer oaiUpstream.Close()

	s, _ := store.New(t.TempDir())
	_, _ = s.CreateProvider(&store.Provider{
		Name: "OpenAI Free Pool", Vendor: "openrouter", Format: store.FormatOpenAI,
		BaseURL: oaiUpstream.URL + "/v1", Model: "free-model", Tier: store.TierT2, Enabled: true, ToolCapable: true, Priority: 80,
	})
	p := New(s, router.New(s))

	// 1. Non-stream Anthropic request with tools -> bridged to OpenAI -> returns tool_use block
	anthReq := `{
		"model":"tier-t2",
		"max_tokens":256,
		"system":"You are helpful.",
		"tools":[{"name":"get_weather","description":"weather","input_schema":{"type":"object","properties":{"city":{"type":"string"}}}}],
		"messages":[{"role":"user","content":"weather in Tokyo?"}]
	}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewBufferString(anthReq))
	req.Header.Set("x-api-key", "sk-claude")
	rec := httptest.NewRecorder()
	p.HandleAnthropicMessages(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal anthropic response: %v", err)
	}
	if out["stop_reason"] != "tool_use" {
		t.Fatalf("expected stop_reason=tool_use, got %v", out["stop_reason"])
	}

	// 2. Streaming Anthropic request -> bridged SSE events
	anthStreamReq := `{"model":"tier-t2","max_tokens":128,"stream":true,"messages":[{"role":"user","content":"say hi"}]}`
	req2 := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewBufferString(anthStreamReq))
	req2.Header.Set("x-api-key", "sk-claude")
	rec2 := httptest.NewRecorder()
	p.HandleAnthropicMessages(rec2, req2)

	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 SSE, got %d", rec2.Code)
	}
	bodyStr := rec2.Body.String()
	if !strings.Contains(bodyStr, "event: message_start") ||
		!strings.Contains(bodyStr, "text_delta") ||
		!strings.Contains(bodyStr, "Anthropic!") ||
		!strings.Contains(bodyStr, "event: message_stop") {
		t.Fatalf("unexpected anthropic SSE translation:\n%s", bodyStr)
	}
}

func TestContentPolicySwitchesVendorWithoutTrippingBreaker(t *testing.T) {
	censorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":20001,"message":"content_filter triggered"}}`))
	}))
	defer censorSrv.Close()

	cleanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ok","choices":[{"message":{"role":"assistant","content":"HSTS enforces HTTPS."}}],"usage":{"prompt_tokens":10,"completion_tokens":8}}`))
	}))
	defer cleanSrv.Close()

	s, _ := store.New(t.TempDir())
	p1, _ := s.CreateProvider(&store.Provider{
		Name: "StrictVendor", Vendor: "strict-vendor", Format: store.FormatOpenAI,
		BaseURL: censorSrv.URL + "/v1", Model: "strict-m", Tier: store.TierT3, Enabled: true, Priority: 90,
	})
	_, _ = s.CreateProvider(&store.Provider{
		Name: "Groq", Vendor: "groq", Format: store.FormatOpenAI,
		BaseURL: cleanSrv.URL + "/v1", Model: "groq-m", Tier: store.TierT3, Enabled: true, Priority: 50,
	})

	p := New(s, router.New(s))
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"tier-t3","messages":[{"role":"user","content":"explain HSTS"}]}`))
	rec := httptest.NewRecorder()
	p.HandleChatCompletions(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "HSTS enforces HTTPS.") {
		t.Fatalf("expected vendor switch to Groq, got %d: %s", rec.Code, rec.Body.String())
	}
	afterP1, _ := s.GetProvider(p1.ID)
	if afterP1.CooldownUntil != nil {
		t.Fatalf("content policy rejection must NOT trip breaker on StrictVendor")
	}
}

func TestDetectClientApp(t *testing.T) {
	cases := []struct {
		headerKey string
		headerVal string
		want      string
	}{
		{"X-Client-App", "MyCustomIDE", "MyCustomIDE"},
		{"Authorization", "Bearer sk-claude", "Claude Code"},
		{"Authorization", "Bearer sk-cursor", "Cursor"},
		{"x-api-key", "sk-aider", "Aider"},
		{"Authorization", "Bearer sk-agent", "AI Agent"},
		{"Authorization", "Bearer sk-cli", "CLI App"},
		{"Authorization", "Bearer sk-open-webui", "Open Webui"},
		{"Authorization", "Bearer sk-local", "Local"},
		{"", "", "Local"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		if tc.headerKey != "" {
			req.Header.Set(tc.headerKey, tc.headerVal)
		}
		if got := DetectClientApp(req); got != tc.want {
			t.Fatalf("DetectClientApp(%s=%q) = %q, want %q", tc.headerKey, tc.headerVal, got, tc.want)
		}
	}
}

func TestFailoverAttemptTraceAndDowngradeRecorded(t *testing.T) {
	rlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"429 too many requests"}}`))
	}))
	defer rlSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ok-trace","choices":[{"message":{"role":"assistant","content":"trace ok"}}],"usage":{"prompt_tokens":12,"completion_tokens":6}}`))
	}))
	defer okSrv.Close()

	s, _ := store.New(t.TempDir())
	_, _ = s.CreateProvider(&store.Provider{
		Name: "OpenRouter T1", Vendor: "openrouter", Format: store.FormatOpenAI,
		BaseURL: rlSrv.URL + "/v1", Model: "r1:free", Tier: store.TierT1, Enabled: true, Priority: 90, ToolCapable: true,
	})
	_, _ = s.CreateProvider(&store.Provider{
		Name: "ModelScope T2", Vendor: "modelscope", Format: store.FormatOpenAI,
		BaseURL: okSrv.URL + "/v1", Model: "qwen3-72b", Tier: store.TierT2, Enabled: true, Priority: 70, ToolCapable: true,
	})

	p := New(s, router.New(s))
	var capturedLog *store.RequestLog
	p.SetOnLog(func(entry store.RequestLog) {
		cp := entry
		capturedLog = &cp
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"tier-t1","messages":[{"role":"user","content":"hello"}]}`))
	req.Header.Set("Authorization", "Bearer sk-claude")
	rec := httptest.NewRecorder()
	p.HandleChatCompletions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after tier downgrade failover, got %d: %s", rec.Code, rec.Body.String())
	}
	if capturedLog == nil {
		t.Fatalf("expected OnLog callback to fire")
	}
	if capturedLog.RequestedTier != store.TierT1 || capturedLog.ActualTier != store.TierT2 || !capturedLog.Downgraded {
		t.Fatalf("expected downgrade t1->t2, got req=%q actual=%q downgraded=%v", capturedLog.RequestedTier, capturedLog.ActualTier, capturedLog.Downgraded)
	}
	if len(capturedLog.Attempts) != 2 {
		t.Fatalf("expected 2 route attempts, got %+v", capturedLog.Attempts)
	}
	if capturedLog.Attempts[0].Outcome != "rate_limited" || capturedLog.Attempts[0].StatusCode != 429 {
		t.Fatalf("expected first attempt rate_limited 429, got %+v", capturedLog.Attempts[0])
	}
	if capturedLog.Attempts[1].Outcome != "ok" || capturedLog.Attempts[1].StatusCode != 200 || capturedLog.Attempts[1].ProviderName != "ModelScope T2" {
		t.Fatalf("expected second attempt ok on ModelScope T2, got %+v", capturedLog.Attempts[1])
	}
}
