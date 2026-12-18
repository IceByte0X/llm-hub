package integrate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llm-hub/internal/store"
)

func TestScanAndImportLocalServersAndEnvKeysIdempotently(t *testing.T) {
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"name":"qwen3:8b"},{"name":"llama3.2:latest"}]}`))
	}))
	defer ollamaSrv.Close()

	llamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5-coder:14b"}]}`))
	}))
	defer llamaSrv.Close()

	const groqSecret = "gsk_synthetic_test_token_1234567890"
	const openaiSecret = "sk-synthetic-paid-token-0987654321"
	envMap := map[string]string{
		"GROQ_API_KEY":   groqSecret,
		"OPENAI_API_KEY": openaiSecret,
	}

	s, _ := store.New(t.TempDir())
	opts := ScanOptions{
		OllamaURL:       ollamaSrv.URL,
		LocalOpenAIURLs: []string{llamaSrv.URL, llamaSrv.URL}, // intentional duplicate to verify dedup
		EnableEnvKeys:   true,
		EnvLookup:       func(k string) string { return envMap[k] },
		EnableGHCLI:     false,
	}

	scan := ScanLocalSources(context.Background(), opts, s)
	// 2 Ollama + 1 Local OpenAI + 2 Groq + 1 OpenAI = 6
	if scan.TotalFound != 6 || scan.NewImportable != 6 {
		t.Fatalf("expected 6 deduplicated local/env models, got total=%d new=%d: %+v", scan.TotalFound, scan.NewImportable, scan.Candidates)
	}

	// Verify serialized scan output NEVER leaks raw API keys
	rawJSON, _ := json.Marshal(scan)
	if strings.Contains(string(rawJSON), groqSecret) || strings.Contains(string(rawJSON), openaiSecret) {
		t.Fatalf("SECURITY VIOLATION: scan JSON leaked raw env API key!")
	}

	// First import -> imports all 6
	imp1, err := ImportLocalSources(context.Background(), opts, s, nil)
	if err != nil {
		t.Fatalf("ImportLocalSources #1: %v", err)
	}
	if imp1.Imported != 6 || imp1.Skipped != 0 {
		t.Fatalf("expected imported=6 skipped=0, got %+v", imp1)
	}

	// Verify OpenAI env provider was marked IsPaid=true while Groq is free
	var foundPaidOpenAI, foundFreeGroq bool
	for _, p := range s.ListProviders() {
		if p.Vendor == "openai" && p.IsPaid {
			foundPaidOpenAI = true
		}
		if p.Vendor == "groq" && !p.IsPaid {
			foundFreeGroq = true
		}
	}
	if !foundPaidOpenAI || !foundFreeGroq {
		t.Fatalf("expected paid OpenAI and free Groq providers, got paid=%v free=%v", foundPaidOpenAI, foundFreeGroq)
	}

	// Second import -> idempotent: imported=0, skipped=6
	imp2, err := ImportLocalSources(context.Background(), opts, s, nil)
	if err != nil {
		t.Fatalf("ImportLocalSources #2: %v", err)
	}
	if imp2.Imported != 0 || imp2.Skipped != 6 {
		t.Fatalf("expected idempotent imported=0 skipped=6, got %+v", imp2)
	}
	if len(s.ListProviders()) != 6 {
		t.Fatalf("expected 6 providers in store, got %d", len(s.ListProviders()))
	}
}
