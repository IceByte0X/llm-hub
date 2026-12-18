package radar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"llm-hub/internal/store"
)

func TestParseOpenRouterFreeAndSyncIdempotency(t *testing.T) {
	sample := []byte(`{
		"data": [
			{
				"id": "paid/gpt-4o",
				"name": "GPT-4o",
				"context_length": 128000,
				"supported_parameters": ["tools", "temperature"],
				"pricing": {"prompt": "0.000005", "completion": "0.000015"}
			},
			{
				"id": "qwen/qwen3-coder:free",
				"name": "Qwen3 Coder (free)",
				"context_length": 131072,
				"supported_parameters": ["tools", "max_tokens"],
				"pricing": {"prompt": "0", "completion": "0"}
			},
			{
				"id": "meta/llama-small:free",
				"name": "Llama Small (free)",
				"context_length": 32768,
				"supported_parameters": ["temperature"],
				"pricing": {"prompt": "0.0", "completion": "0"}
			}
		]
	}`)

	models, err := ParseOpenRouterModels(sample)
	if err != nil {
		t.Fatalf("ParseOpenRouterModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 free models, got %d", len(models))
	}
	if models[0].ID != "qwen/qwen3-coder:free" || !models[0].ToolCapable {
		t.Fatalf("expected tool-capable qwen3-coder first, got %+v", models[0])
	}
	if models[1].ToolCapable {
		t.Fatalf("expected llama-small tool_capable=false")
	}

	s, _ := store.New(t.TempDir())
	added, updated, disabled, err := s.SyncOpenRouterProviders("sk-or-test", models, 5)
	if err != nil || added != 2 || updated != 0 || disabled != 0 {
		t.Fatalf("first sync unexpected: added=%d updated=%d disabled=%d err=%v", added, updated, disabled, err)
	}

	// Second sync with only qwen3-coder still live -> updates 1, disables 1 removed, zero duplicates
	added, updated, disabled, err = s.SyncOpenRouterProviders("", models[:1], 5)
	if err != nil || added != 0 || updated != 1 || disabled != 1 {
		t.Fatalf("second sync unexpected: added=%d updated=%d disabled=%d err=%v", added, updated, disabled, err)
	}
}

func TestParseScutilProxy(t *testing.T) {
	httpSample := `<dictionary> {
  HTTPEnable : 1
  HTTPPort : 7897
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7897
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7897
  SOCKSProxy : 127.0.0.1
}`
	res := ParseScutilProxy(httpSample)
	if res.ProxyURL != "http://127.0.0.1:7897" || res.Source != "macos-scutil-http" {
		t.Fatalf("expected http://127.0.0.1:7897, got %+v", res)
	}

	socksOnly := `<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 1080
  SOCKSProxy : 127.0.0.1
}`
	res2 := ParseScutilProxy(socksOnly)
	if res2.ProxyURL != "socks5://127.0.0.1:1080" || res2.Source != "macos-scutil-socks" {
		t.Fatalf("expected socks5://127.0.0.1:1080, got %+v", res2)
	}

	disabled := `<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
  SOCKSEnable : 0
}`
	res3 := ParseScutilProxy(disabled)
	if res3.ProxyURL != "" || res3.Source != "none" {
		t.Fatalf("expected none, got %+v", res3)
	}
}

func TestParseWindowsRegProxy(t *testing.T) {
	sample := `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Internet Settings
    ProxyEnable    REG_DWORD    0x1
    ProxyServer    REG_SZ    127.0.0.1:7897`
	res := ParseWindowsRegProxy(sample)
	if res.ProxyURL != "http://127.0.0.1:7897" || res.Source != "windows-registry" {
		t.Fatalf("expected http://127.0.0.1:7897, got %+v", res)
	}

	perScheme := `    ProxyEnable    REG_DWORD    0x1
    ProxyServer    REG_SZ    http=127.0.0.1:7890;https=127.0.0.1:7891`
	res2 := ParseWindowsRegProxy(perScheme)
	if res2.ProxyURL != "http://127.0.0.1:7891" {
		t.Fatalf("expected https proxy, got %+v", res2)
	}

	off := `    ProxyEnable    REG_DWORD    0x0
    ProxyServer    REG_SZ    127.0.0.1:7897`
	if got := ParseWindowsRegProxy(off); got.ProxyURL != "" {
		t.Fatalf("expected empty when disabled, got %+v", got)
	}
}

func TestParseAndFetchProviderModels(t *testing.T) {
	oaiMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-secret-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"z-model"},{"id":"a-model","owned_by":"acme"},{"id":"a-model"}]}`))
	}))
	defer oaiMock.Close()

	models, err := FetchProviderModels(context.Background(), oaiMock.URL+"/v1", "sk-secret-123", store.FormatOpenAI, false, "", "")
	if err != nil {
		t.Fatalf("FetchProviderModels openai: %v", err)
	}
	if len(models) != 2 || models[0].ID != "a-model" || models[1].ID != "z-model" {
		t.Fatalf("unexpected sorted models: %+v", models)
	}

	anthMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "sk-anth-999" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-3-7-sonnet","display_name":"Claude 3.7 Sonnet"}]}`))
	}))
	defer anthMock.Close()

	anthModels, err := FetchProviderModels(context.Background(), anthMock.URL, "sk-anth-999", store.FormatAnthropic, false, "", "")
	if err != nil || len(anthModels) != 1 || anthModels[0].ID != "claude-3-7-sonnet" {
		t.Fatalf("FetchProviderModels anthropic failed: models=%+v err=%v", anthModels, err)
	}
}

func TestPingTemplates(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized) // 401 still proves reachable!
	}))
	defer okSrv.Close()

	tpls := []ProviderTemplate{
		{Key: "mock-direct", BaseURL: okSrv.URL + "/v1", Region: "cn", UseProxy: false},
	}
	res := PingTemplates(context.Background(), tpls, "")
	if len(res) != 1 || !res[0].Reachable || res[0].StatusCode != http.StatusUnauthorized || res[0].ViaProxy {
		t.Fatalf("unexpected ping result: %+v", res)
	}
}
