package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llm-hub/internal/store"
)

func TestFourStepSmokeTestAndQualityCheck(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"Tokyo\"}"}}]}}]}`))
			return
		}
		msgs, _ := body["messages"].([]any)
		prompt := ""
		if len(msgs) > 0 {
			if m, ok := msgs[0].(map[string]any); ok {
				prompt, _ = m["content"].(string)
			}
		}
		if strings.Contains(prompt, "17 * 6") {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"ans\": 83, \"rev\": \"BUH\"}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"HSTS instructs browsers to only connect over HTTPS."}}]}`))
	}))
	defer mock.Close()

	p := &store.Provider{
		ID:      "p1",
		Name:    "Mock Provider",
		Format:  store.FormatOpenAI,
		BaseURL: mock.URL + "/v1",
		Model:   "mock-m",
	}
	res := RunSmokeTest(context.Background(), p, "")
	if !res.OverallOK || !res.Connectivity.Passed || !res.ToolCalling.Passed || !res.SecurityTone.Passed || res.QualityCheck == nil || !res.QualityCheck.Passed {
		t.Fatalf("expected all 4 probe steps to pass, got %+v", res)
	}

	dumbMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"I think the answer is 99 and HUB!"}}]}`))
	}))
	defer dumbMock.Close()
	p2 := &store.Provider{ID: "p2", Name: "Quantized Mock", Format: store.FormatOpenAI, BaseURL: dumbMock.URL + "/v1", Model: "quant-m"}
	res2 := RunSmokeTest(context.Background(), p2, "")
	if res2.QualityCheck == nil || res2.QualityCheck.Passed {
		t.Fatalf("expected quantized mock to fail QualityCheck, got %+v", res2.QualityCheck)
	}
}
