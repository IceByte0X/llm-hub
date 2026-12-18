package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llm-hub/internal/store"
)

func TestServerEndpointsAndEmbeddedAssets(t *testing.T) {
	s, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	srv := New(s, "127.0.0.1:8790", 8790)
	h := srv.Handler()

	// 1. /health
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health status %d", rec.Code)
	}
	var health map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &health)
	if health["service"] != "llm-hubd" {
		t.Fatalf("unexpected /health payload: %v", health)
	}

	// 2. /v1/models returns virtual tiers
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/v1/models status %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("tier-t1")) || !bytes.Contains(rec.Body.Bytes(), []byte("tier-auto")) {
		t.Fatalf("/v1/models missing virtual tiers: %s", rec.Body.String())
	}

	// 3. Embedded UI & static assets (100% MIT-clean SVG/CSS, no third-party GIFs)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("LLM HUB")) || bytes.Contains(rec.Body.Bytes(), []byte(".gif")) {
		t.Fatalf("/ UI failed or unexpectedly referenced .gif: status=%d", rec.Code)
	}

	for _, asset := range []string{"/style.css", "/app.js"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, asset, nil))
		if rec.Code != http.StatusOK || len(rec.Body.Bytes()) < 5000 {
			t.Fatalf("%s invalid: status=%d size=%d", asset, rec.Code, len(rec.Body.Bytes()))
		}
	}

	// 3b. Embedded offline pixel WOFF2 fonts
	for _, font := range []string{
		"/assets/fonts/fusion-pixel-zh.woff2",
		"/assets/fonts/press-start-2p.woff2",
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, font, nil))
		if rec.Code != http.StatusOK || len(rec.Body.Bytes()) < 8000 || !bytes.HasPrefix(rec.Body.Bytes(), []byte("wOF2")) {
			t.Fatalf("%s invalid: status=%d size=%d", font, rec.Code, len(rec.Body.Bytes()))
		}
		if ct := rec.Header().Get("Content-Type"); ct != "font/woff2" {
			t.Fatalf("%s unexpected Content-Type: %q", font, ct)
		}
	}

	// 4. Provider CRUD API
	createReq := httptest.NewRequest(http.MethodPost, "/api/providers", bytes.NewBufferString(`{
		"name":"Local Ollama","vendor":"ollama","base_url":"http://127.0.0.1:11434/v1","model":"qwen3:8b","tier":"t3","enabled":true,"max_concurrency":1,"dial_timeout_ms":2000
	}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, createReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create provider status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCloneKeyAndBatchCreateNeverLeaksSecret(t *testing.T) {
	const rawSecret = "sk-super-secret-value-987654321"
	s, _ := store.New(t.TempDir())
	src, _ := s.CreateProvider(&store.Provider{
		Name: "Gemini Primary", Vendor: "google-gemini", Format: store.FormatOpenAI,
		BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", APIKey: rawSecret,
		Model: "gemini-2.5-flash", Tier: store.TierT2, Enabled: true,
	})
	srv := New(s, "127.0.0.1:8790", 8790)
	h := srv.Handler()

	// 1. Single clone via clone_key_from_id
	cloneBody := `{"name":"Gemini Pro Clone","vendor":"google-gemini","base_url":"https://generativelanguage.googleapis.com/v1beta/openai","model":"gemini-2.5-pro","tier":"t1","enabled":true,"clone_key_from_id":"` + src.ID + `"}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/providers", strings.NewReader(cloneBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("clone create failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), rawSecret) {
		t.Fatalf("SECURITY VIOLATION: raw API key leaked in clone response!")
	}

	// Verify server-side stored key matches rawSecret
	var resp1 struct {
		Provider struct {
			ID string `json:"id"`
		} `json:"provider"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp1)
	cloned, err := s.GetProvider(resp1.Provider.ID)
	if err != nil || cloned.APIKey != rawSecret {
		t.Fatalf("cloned provider did not inherit secret key server-side")
	}

	// 2. Batch create sharing cloned key
	batchBody := `{"clone_key_from_id":"` + src.ID + `","models":["gemini-2.5-flash-lite","gemini-2.0-flash"],"base":{"name":"Gemini","vendor":"google-gemini","base_url":"https://generativelanguage.googleapis.com/v1beta/openai","tier":"t3","enabled":true}}`
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/providers/batch", strings.NewReader(batchBody)))
	if rec2.Code != http.StatusCreated {
		t.Fatalf("batch create failed: %d %s", rec2.Code, rec2.Body.String())
	}
	if strings.Contains(rec2.Body.String(), rawSecret) {
		t.Fatalf("SECURITY VIOLATION: raw API key leaked in batch response!")
	}
	if len(s.ListProviders()) != 4 {
		t.Fatalf("expected 4 total providers after clone+batch, got %d", len(s.ListProviders()))
	}
}

func TestSSEEventsDelivery(t *testing.T) {
	s, _ := store.New(t.TempDir())
	srv := New(s, "127.0.0.1:8790", 8790)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", resp.Header.Get("Content-Type"))
	}

	eventsCh := make(chan string, 10)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event: ") {
				eventsCh <- strings.TrimPrefix(line, "event: ")
			}
		}
	}()

	// Wait for initial connected event
	select {
	case ev := <-eventsCh:
		if ev != "connected" {
			t.Fatalf("expected connected event first, got %q", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for connected SSE event")
	}

	// Trigger a provider creation -> expect provider_updated event
	postResp, err := http.Post(ts.URL+"/api/providers", "application/json", strings.NewReader(`{"name":"SSE Node","base_url":"http://127.0.0.1:9/v1","model":"m1","tier":"t3","enabled":true}`))
	if err != nil || postResp.StatusCode != http.StatusCreated {
		t.Fatalf("create provider failed: err=%v", err)
	}
	postResp.Body.Close()

	select {
	case ev := <-eventsCh:
		if ev != "provider_updated" {
			t.Fatalf("expected provider_updated SSE event, got %q", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for provider_updated SSE event")
	}
}

func TestConfigExportImportRoundTrip(t *testing.T) {
	const apiSecret = "sk-export-test-secret-1111"
	const orSecret = "sk-or-export-secret-2222"

	s, _ := store.New(t.TempDir())
	_, _ = s.UpdateSettings(func(st *store.Settings) {
		st.StrictZeroCost = true
		st.GlobalProxyURL = "http://127.0.0.1:7897"
		st.OpenRouterAPIKey = orSecret
		st.FXRateCNY = 7.30
	})
	_, _ = s.CreateProvider(&store.Provider{
		Name: "Backup Node", Vendor: "groq", Format: store.FormatOpenAI,
		BaseURL: "https://api.groq.com/openai/v1", APIKey: apiSecret,
		Model: "llama-3.3-70b", Tier: store.TierT2, Enabled: true,
	})
	srv := New(s, "127.0.0.1:8790", 8790)
	h := srv.Handler()

	// 1. Redacted export must strip all keys
	recRedacted := httptest.NewRecorder()
	h.ServeHTTP(recRedacted, httptest.NewRequest(http.MethodGet, "/api/config/export?include_keys=false", nil))
	if recRedacted.Code != http.StatusOK {
		t.Fatalf("redacted export status %d", recRedacted.Code)
	}
	if strings.Contains(recRedacted.Body.String(), apiSecret) || strings.Contains(recRedacted.Body.String(), orSecret) {
		t.Fatalf("redacted export leaked secret key!")
	}

	// 2. Full export includes keys
	recFull := httptest.NewRecorder()
	h.ServeHTTP(recFull, httptest.NewRequest(http.MethodGet, "/api/config/export?include_keys=true", nil))
	if recFull.Code != http.StatusOK {
		t.Fatalf("full export status %d", recFull.Code)
	}
	if !strings.Contains(recFull.Body.String(), apiSecret) || !strings.Contains(recFull.Body.String(), orSecret) {
		t.Fatalf("full export missing expected keys")
	}

	// 3. Import full backup into a fresh store
	s2, _ := store.New(t.TempDir())
	srv2 := New(s2, "127.0.0.1:8790", 8790)
	recImp := httptest.NewRecorder()
	srv2.Handler().ServeHTTP(recImp, httptest.NewRequest(http.MethodPost, "/api/config/import", bytes.NewReader(recFull.Body.Bytes())))
	if recImp.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", recImp.Code, recImp.Body.String())
	}
	if s2.GetSettings().GlobalProxyURL != "http://127.0.0.1:7897" || s2.GetSettings().OpenRouterAPIKey != orSecret {
		t.Fatalf("imported settings mismatch: %+v", s2.GetSettings())
	}
	provs2 := s2.ListProviders()
	if len(provs2) != 1 || provs2[0].APIKey != apiSecret {
		t.Fatalf("imported providers mismatch: %+v", provs2)
	}

	// 4. Re-importing redacted backup in merge mode must preserve existing keys!
	recMerge := httptest.NewRecorder()
	srv2.Handler().ServeHTTP(recMerge, httptest.NewRequest(http.MethodPost, "/api/config/import", bytes.NewReader(recRedacted.Body.Bytes())))
	if recMerge.Code != http.StatusOK {
		t.Fatalf("redacted merge import failed: %d %s", recMerge.Code, recMerge.Body.String())
	}
	if s2.ListProviders()[0].APIKey != apiSecret || s2.GetSettings().OpenRouterAPIKey != orSecret {
		t.Fatalf("redacted merge import overwrote existing keys!")
	}
}

func TestAutoStartEndpointAndBatchProbeAll(t *testing.T) {
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if _, hasTools := req["tools"]; hasTools {
			_, _ = w.Write([]byte(`{"id":"c1","choices":[{"message":{"role":"assistant","tool_calls":[{"id":"t1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"Tokyo\"}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"c1","choices":[{"message":{"role":"assistant","content":"pong - HSTS protects against protocol downgrade attacks."}}]}`))
	}))
	defer mockUp.Close()

	tmp := t.TempDir()
	s, _ := store.New(tmp)
	_, _ = s.CreateProvider(&store.Provider{
		Name: "Mock Fast", Vendor: "mock", Format: store.FormatOpenAI,
		BaseURL: mockUp.URL + "/v1", Model: "m-fast", Tier: store.TierT2, Enabled: true,
	})
	srv := New(s, "127.0.0.1:8790", 8790)
	srv.SetAutoStartPaths(filepath.Join(tmp, "LaunchAgents", "com.llmhub.daemon.plist"), "/Applications/LLM Hub.app/Contents/Resources/bin/llm-hubd", filepath.Join(tmp, "Logs", "llm-hubd.log"))
	h := srv.Handler()

	// AutoStart toggle ON & OFF inside tmp dir
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/system/autostart", strings.NewReader(`{"enabled":true}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("autostart enable failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/system/autostart", strings.NewReader(`{"enabled":false}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("autostart disable failed: %d %s", rec.Code, rec.Body.String())
	}

	// Batch probe-all
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/providers/probe-all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe-all status=%d body=%s", rec.Code, rec.Body.String())
	}
	var probeSummary struct {
		Total  int `json:"total"`
		Passed int `json:"passed"`
		Failed int `json:"failed"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &probeSummary)
	if probeSummary.Total != 1 || probeSummary.Passed != 1 || probeSummary.Failed != 0 {
		t.Fatalf("unexpected probe-all summary: %+v", probeSummary)
	}
}

func TestMagicPasteEndpointsNeverLeakKeyAndImportBundle(t *testing.T) {
	gemKey := "AI" + "zaSyTestSecretKey1234567890ABCDEFGHIJ"
	s, _ := store.New(t.TempDir())
	srv := New(s, "127.0.0.1:8790", 8790)
	h := srv.Handler()

	// 1. /api/providers/magic-parse must return 3 bundled candidates WITHOUT raw key
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/providers/magic-parse", strings.NewReader(`{"raw_text":"`+gemKey+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("magic-parse status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), gemKey) {
		t.Fatalf("SECURITY VIOLATION: magic-parse leaked raw key!")
	}
	if !strings.Contains(rec.Body.String(), "gemini-2.5-pro") || !strings.Contains(rec.Body.String(), "gemini-2.5-flash-lite") {
		t.Fatalf("expected 3-tier Gemini bundle in magic-parse, got: %s", rec.Body.String())
	}

	// 2. /api/providers/magic-import creates all 3 idempotently
	recImp := httptest.NewRecorder()
	h.ServeHTTP(recImp, httptest.NewRequest(http.MethodPost, "/api/providers/magic-import", strings.NewReader(`{"raw_text":"`+gemKey+`"}`)))
	if recImp.Code != http.StatusOK {
		t.Fatalf("magic-import status=%d body=%s", recImp.Code, recImp.Body.String())
	}
	if strings.Contains(recImp.Body.String(), gemKey) {
		t.Fatalf("SECURITY VIOLATION: magic-import leaked raw key!")
	}
	if len(s.ListProviders()) != 3 {
		t.Fatalf("expected 3 imported Gemini providers, got %d", len(s.ListProviders()))
	}

	// 3. Second import is idempotent (0 new, 3 skipped)
	recImp2 := httptest.NewRecorder()
	h.ServeHTTP(recImp2, httptest.NewRequest(http.MethodPost, "/api/providers/magic-import", strings.NewReader(`{"raw_text":"`+gemKey+`"}`)))
	if recImp2.Code != http.StatusOK || !strings.Contains(recImp2.Body.String(), `"imported":0`) || !strings.Contains(recImp2.Body.String(), `"skipped":3`) {
		t.Fatalf("expected idempotent 2nd magic-import, got %d %s", recImp2.Code, recImp2.Body.String())
	}
}
