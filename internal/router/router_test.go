package router

import (
	"errors"
	"testing"
	"time"

	"llm-hub/internal/store"
)

func TestStrictZeroCostAndFallback(t *testing.T) {
	s, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	now := time.Date(2026, 5, 10, 10, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })

	freeT1, _ := s.CreateProvider(&store.Provider{
		Name:        "Free T1",
		Vendor:      "gemini",
		BaseURL:     "https://example.test/v1",
		Model:       "gemini-2.5-pro",
		Tier:        store.TierT1,
		Enabled:     true,
		IsPaid:      false,
		RPDLimit:    1,
		ResetTZ:     store.TZUTC,
		ToolCapable: true,
		Priority:    80,
	})
	paidT1, _ := s.CreateProvider(&store.Provider{
		Name:        "Paid T1",
		Vendor:      "anthropic",
		BaseURL:     "https://example.test/v1",
		Model:       "claude-sonnet",
		Tier:        store.TierT1,
		Enabled:     true,
		IsPaid:      true,
		ResetTZ:     store.TZUTC,
		ToolCapable: true,
		Priority:    50,
	})

	// Exhaust Free T1
	_ = s.RecordSuccess(freeT1.ID, 100, 100, 100)

	r := New(s)

	// 1. Default strict_zero_cost=false -> falls back to Paid T1
	sel, err := r.Select(SelectRequest{RequestedModel: "tier-t1", HasTools: true})
	if err != nil {
		t.Fatalf("expected fallback to paid when strict=false, got err: %v", err)
	}
	if sel.Provider.ID != paidT1.ID {
		t.Fatalf("expected paidT1, got %s", sel.Provider.ID)
	}
	sel.Release()

	// 2. Enable strict_zero_cost=true -> MUST reject paidT1 and return ExhaustedError with EarliestResetAt
	_, _ = s.UpdateSettings(func(st *store.Settings) { st.StrictZeroCost = true })
	_, err = r.Select(SelectRequest{RequestedModel: "tier-t1", HasTools: true})
	if err == nil {
		t.Fatalf("expected ExhaustedError when strict_zero_cost=true")
	}
	var ex *ExhaustedError
	if !errors.As(err, &ex) {
		t.Fatalf("expected *ExhaustedError, got %T", err)
	}
	if !ex.StrictZeroCost || ex.EarliestResetAt == nil {
		t.Fatalf("expected StrictZeroCost=true and non-nil EarliestResetAt, got %+v", ex)
	}
}

func TestConcurrencySemaphoreAndLeastPressure(t *testing.T) {
	s, _ := store.New(t.TempDir())
	now := time.Date(2026, 5, 10, 10, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })

	localQ, _ := s.CreateProvider(&store.Provider{
		Name:           "Local Ollama",
		Vendor:         "ollama",
		BaseURL:        "http://127.0.0.1:11434/v1",
		Model:          "qwen3:8b",
		Tier:           store.TierT3,
		Enabled:        true,
		MaxConcurrency: 1,
		RPMLimit:       10,
		RPDLimit:       100,
		ToolCapable:    true,
		Priority:       90,
	})
	cloudFast, _ := s.CreateProvider(&store.Provider{
		Name:           "BigModel Flash",
		Vendor:         "bigmodel",
		BaseURL:        "https://open.bigmodel.cn/api/paas/v4",
		Model:          "glm-4-flash",
		Tier:           store.TierT3,
		Enabled:        true,
		MaxConcurrency: 3,
		RPMLimit:       60,
		RPDLimit:       5000,
		ToolCapable:    true,
		Priority:       80,
	})

	r := New(s)

	// First request leases localQ (higher priority)
	sel1, err := r.Select(SelectRequest{RequestedModel: "tier-t3"})
	if err != nil || sel1.Provider.ID != localQ.ID {
		t.Fatalf("expected localQ first, got sel=%v err=%v", sel1, err)
	}

	// Second concurrent request MUST NOT block on localQ (max_concurrency=1), immediately picks cloudFast
	sel2, err := r.Select(SelectRequest{RequestedModel: "tier-t3"})
	if err != nil || sel2.Provider.ID != cloudFast.ID {
		t.Fatalf("expected immediate yield to cloudFast, got sel=%v err=%v", sel2, err)
	}

	sel1.Release()
	sel2.Release()

	// Verify tier-auto routing with tools vs without tools
	t2Tool, _ := s.CreateProvider(&store.Provider{
		Name:        "T2 Worker",
		Vendor:      "groq",
		BaseURL:     "https://api.groq.com/openai/v1",
		Model:       "llama-3.3-70b",
		Tier:        store.TierT2,
		Enabled:     true,
		ToolCapable: true,
		Priority:    70,
	})
	selTool, err := r.Select(SelectRequest{RequestedModel: "tier-auto", HasTools: true})
	if err != nil || selTool.Provider.ID != t2Tool.ID {
		t.Fatalf("expected tier-auto with tools -> T2 worker, got %v err=%v", selTool, err)
	}
	selTool.Release()

	selNoTool, err := r.Select(SelectRequest{RequestedModel: "tier-auto", HasTools: false})
	if err != nil || selNoTool.ResolvedTier != store.TierT3 {
		t.Fatalf("expected tier-auto without tools -> T3, got %v err=%v", selNoTool, err)
	}
	selNoTool.Release()
}

func TestLifetimeBudgetCapAndExpiryBoost(t *testing.T) {
	s, _ := store.New(t.TempDir())
	now := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })

	expSoon := now.Add(12 * time.Hour)
	expPast := now.Add(-1 * time.Hour)

	permanent, _ := s.CreateProvider(&store.Provider{
		Name:        "Permanent Free",
		Vendor:      "bigmodel",
		BaseURL:     "https://example.test/v1",
		Model:       "glm-4-flash",
		Tier:        store.TierT1,
		Enabled:     true,
		ToolCapable: true,
		Priority:    90,
	})
	expiring, _ := s.CreateProvider(&store.Provider{
		Name:            "ZCode Weekend 100M",
		Vendor:          "bigmodel",
		BaseURL:         "https://example.test/v1",
		Model:           "glm-5.4",
		Tier:            store.TierT1,
		Enabled:         true,
		ToolCapable:     true,
		Priority:        70,
		TotalTokenLimit: 1000,
		BudgetGuard:     true,
		ExpiresAt:       &expSoon,
		ExpiryBoost:     true,
	})
	expired, _ := s.CreateProvider(&store.Provider{
		Name:        "Expired Promo",
		Vendor:      "promo",
		BaseURL:     "https://example.test/v1",
		Model:       "old-promo",
		Tier:        store.TierT1,
		Enabled:     true,
		ToolCapable: true,
		Priority:    100,
		ExpiresAt:   &expPast,
	})

	r := New(s)
	if st := r.RuntimeStatus(expired); st.HealthStatus != "expired" {
		t.Fatalf("expected expired status, got %+v", st)
	}

	sel, err := r.Select(SelectRequest{RequestedModel: "tier-t1", HasTools: true})
	if err != nil || sel.Provider.ID != expiring.ID {
		t.Fatalf("expected expiry-boosted node first, got %v err=%v", sel, err)
	}
	sel.Release()

	_ = s.RecordSuccess(expiring.ID, 100, 600, 500)
	updated, _ := s.GetProvider(expiring.ID)
	if st := r.RuntimeStatus(updated); st.HealthStatus != "budget_capped" {
		t.Fatalf("expected budget_capped status, got %+v", st)
	}

	now = now.Add(24 * time.Hour)
	updatedNextDay, _ := s.GetProvider(expiring.ID)
	if st := r.RuntimeStatus(updatedNextDay); st.HealthStatus != "expired" {
		t.Fatalf("expected expired after +24h, got %+v", st)
	}

	sel2, err := r.Select(SelectRequest{RequestedModel: "tier-t1", HasTools: true})
	if err != nil || sel2.Provider.ID != permanent.ID {
		t.Fatalf("expected permanent provider fallback, got %v err=%v", sel2, err)
	}
	sel2.Release()
}
