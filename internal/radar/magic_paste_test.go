package radar

import (
	"strings"
	"testing"

	"llm-hub/internal/store"
)

func TestParseMagicPasteAllPrefixesAndSnippets(t *testing.T) {
	// 1. Google Gemini key -> 3-tier bundle (T1 Pro, T2 Flash, T3 Flash-Lite)
	gem := ParseMagicPaste("AI" + "zaSyD1234567890abcdefghijklmnopQRSTUV")
	if len(gem.Candidates) != 3 {
		t.Fatalf("expected 3 Gemini bundled models, got %d", len(gem.Candidates))
	}
	tiers := map[string]bool{}
	for _, c := range gem.Candidates {
		tiers[c.Tier] = true
		if c.Vendor != "google-gemini" || !c.UseProxy {
			t.Fatalf("unexpected gemini candidate: %+v", c)
		}
	}
	if !tiers[store.TierT1] || !tiers[store.TierT2] || !tiers[store.TierT3] {
		t.Fatalf("expected T1+T2+T3 bundle for Gemini, got %+v", tiers)
	}

	// 2. OpenRouter key -> triggers openrouter_auto_sync
	or := ParseMagicPaste("sk-or-" + "v1-abcdef1234567890abcdef1234567890")
	if !or.OpenRouterAutoSync || or.OpenRouterKey == "" {
		t.Fatalf("expected openrouter_auto_sync=true, got %+v", or)
	}

	// 3. Groq + Cerebras + NVIDIA + GitHub + ModelScope keys
	cases := []struct {
		raw        string
		wantVendor string
		minCount   int
	}{
		{"gsk_1234567890abcdefghijklmnop", "groq", 2},
		{"csk-1234567890abcdefghijklmnop", "cerebras", 2},
		{"nvapi-1234567890abcdefghijklmnop", "nvidia-nim", 2},
		{"github_" + "pat_11ABCDEF1234567890abcdef", "github-models", 3},
		{"ms-12345678-abcd-efgh-ijkl-1234567890ab", "modelscope", 2},
	}
	for _, tc := range cases {
		res := ParseMagicPaste(tc.raw)
		if len(res.Candidates) < tc.minCount || res.Candidates[0].Vendor != tc.wantVendor {
			t.Fatalf("input %q: expected vendor=%s count>=%d, got %+v", tc.raw, tc.wantVendor, tc.minCount, res)
		}
	}

	// 4. .env / export snippet
	envSnippet := `
export ANTHROPIC_BASE_URL="https://open.bigmodel.cn/api/anthropic"
export ANTHROPIC_API_KEY="bm-secret-token-123456789"
export ANTHROPIC_MODEL="GLM-5.3-Flash"
`
	envRes := ParseMagicPaste(envSnippet)
	if len(envRes.Candidates) != 1 {
		t.Fatalf("expected 1 env candidate, got %+v", envRes)
	}
	if envRes.Candidates[0].Format != store.FormatAnthropic || envRes.Candidates[0].Model != "GLM-5.3-Flash" || envRes.Candidates[0].UseProxy {
		t.Fatalf("unexpected env candidate: %+v", envRes.Candidates[0])
	}

	// 5. curl snippet
	curlSnippet := `curl https://api.siliconflow.cn/v1/chat/completions -H "Authorization: Bearer sk-sf-9876543210abcdef" -d '{"model":"Qwen/Qwen2.5-7B-Instruct","messages":[]}'`
	curlRes := ParseMagicPaste(curlSnippet)
	if len(curlRes.Candidates) != 1 || curlRes.Candidates[0].BaseURL != "https://api.siliconflow.cn/v1" || curlRes.Candidates[0].Model != "Qwen/Qwen2.5-7B-Instruct" {
		t.Fatalf("unexpected curl parse result: %+v", curlRes)
	}
	if !strings.HasPrefix(curlRes.Candidates[0].APIKeyPreview, "sk-s") {
		t.Fatalf("expected masked preview, got %q", curlRes.Candidates[0].APIKeyPreview)
	}
}
