package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"llm-hub/internal/store"
)

func TestThreeStepSmokeTest(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"Tokyo\"}"}}]}}]}`))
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
	if !res.OverallOK || !res.Connectivity.Passed || !res.ToolCalling.Passed || !res.SecurityTone.Passed {
		t.Fatalf("expected all 3 probe steps to pass, got %+v", res)
	}
}
