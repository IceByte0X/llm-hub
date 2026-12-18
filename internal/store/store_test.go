package store

import (
	"testing"
	"time"
)

func TestStorePersistenceAndMidnightReset(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatalf("New store: %v", err)
	}

	// Fix clock to 2026-05-10 23:30 UTC (which is 2026-05-11 07:30 Asia/Shanghai)
	baseTime := time.Date(2026, 5, 10, 23, 30, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return baseTime })

	pUTC, err := s.CreateProvider(&Provider{
		Name:     "OpenRouter Free",
		Vendor:   "openrouter",
		BaseURL:  "https://openrouter.ai/api/v1",
		Model:    "qwen/qwen3:free",
		Tier:     TierT2,
		Enabled:  true,
		RPDLimit: 2,
		ResetTZ:  TZUTC,
	})
	if err != nil {
		t.Fatalf("CreateProvider UTC: %v", err)
	}

	pCN, err := s.CreateProvider(&Provider{
		Name:     "ModelScope Free",
		Vendor:   "modelscope",
		BaseURL:  "https://api-inference.modelscope.cn/v1",
		Model:    "Qwen/Qwen2.5-72B-Instruct",
		Tier:     TierT2,
		Enabled:  true,
		RPDLimit: 5,
		ResetTZ:  TZShanghai,
	})
	if err != nil {
		t.Fatalf("CreateProvider CN: %v", err)
	}

	// Hit RPD limit on UTC provider -> should auto-cooldown until 2026-05-11 00:00 UTC
	_ = s.RecordSuccess(pUTC.ID, 120, 100, 50)
	_ = s.RecordSuccess(pUTC.ID, 130, 100, 50)
	_ = s.RecordSuccess(pCN.ID, 90, 200, 100)

	gotUTC, _ := s.GetProvider(pUTC.ID)
	if gotUTC.DailyRequests != 2 {
		t.Fatalf("expected 2 daily requests, got %d", gotUTC.DailyRequests)
	}
	if gotUTC.CooldownUntil == nil {
		t.Fatalf("expected cooldown until UTC midnight after RPD exhaustion")
	}
	expectedUTCMid := time.Date(2026, 5, 11, 0, 0, 0, 0, time.UTC)
	if !gotUTC.CooldownUntil.Equal(expectedUTCMid) {
		t.Fatalf("expected cooldown %v, got %v", expectedUTCMid, gotUTC.CooldownUntil)
	}

	// Reload from disk to verify atomic persistence
	s2, err := New(dir)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	// Advance clock by 40 minutes to 2026-05-11 00:10 UTC (2026-05-11 08:10 Asia/Shanghai)
	// UTC provider must auto-reset, while Asia/Shanghai provider stays on 2026-05-11!
	s2.SetClock(func() time.Time { return baseTime.Add(40 * time.Minute) })

	reloadedUTC, _ := s2.GetProvider(pUTC.ID)
	if reloadedUTC.DailyRequests != 0 || reloadedUTC.CooldownUntil != nil {
		t.Fatalf("UTC provider should reset at UTC midnight, got reqs=%d cd=%v", reloadedUTC.DailyRequests, reloadedUTC.CooldownUntil)
	}
	reloadedCN, _ := s2.GetProvider(pCN.ID)
	if reloadedCN.DailyRequests != 1 {
		t.Fatalf("Asia/Shanghai provider should NOT reset at UTC midnight, got reqs=%d", reloadedCN.DailyRequests)
	}
}

func TestFailureCircuitBreakerPolicies(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New store: %v", err)
	}
	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })

	p, _ := s.CreateProvider(&Provider{
		Name:    "Test",
		Vendor:  "test",
		BaseURL: "http://example.local/v1",
		Model:   "m1",
		Tier:    TierT2,
		Enabled: true,
	})

	// Content policy must NOT trip circuit breaker
	_ = s.RecordFailure(p.ID, FailureContentPolicy, "20001 content_filter")
	got, _ := s.GetProvider(p.ID)
	if got.CooldownUntil != nil || got.ConsecutiveFailures != 0 {
		t.Fatalf("content policy should not trip breaker")
	}

	// Soft failure #1 does NOT trip yet; #2 trips 60s
	_ = s.RecordFailure(p.ID, FailureSoft, "HTTP 502")
	got, _ = s.GetProvider(p.ID)
	if got.CooldownUntil != nil || got.ConsecutiveFailures != 1 {
		t.Fatalf("soft failure #1 should not trip breaker")
	}
	_ = s.RecordFailure(p.ID, FailureSoft, "HTTP 502")
	got, _ = s.GetProvider(p.ID)
	if got.CooldownUntil == nil || !got.CooldownUntil.Equal(now.Add(60*time.Second)) {
		t.Fatalf("soft failure #2 should trip 60s, got %v", got.CooldownUntil)
	}

	// Reset and verify immediate trip on 1st failure (401/conn refused)
	_, _ = s.ResetProvider(p.ID, false)
	_ = s.RecordFailure(p.ID, FailureImmediate, "HTTP 401 unauthorized")
	got, _ = s.GetProvider(p.ID)
	if got.CooldownUntil == nil {
		t.Fatalf("immediate failure must trip breaker on 1st error")
	}
}
