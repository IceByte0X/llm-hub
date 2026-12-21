package radar

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"llm-hub/internal/store"
)

func TestParsePromoTextLLMAndHeuristicFallback(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, store.LoadLocation(store.TZShanghai))
	sampleDigest := `1. 蚂蚁集团 MaaS 平台注册最高领 5000 积分（TokenPlan 预付费），API 地址 https://maas-api.antdigital.com/v1 ，价格页 https://maas.antdigital.com/pricing 。注意：默认 Key 删不掉，积分归零后仍会扣费！

2. 智谱 ZCode 本周末送 1 亿 GLM-5.4 Token，12月25日 09:00 过期作废，每账号限领一次。`

	// 1. Test AI path with fenced JSON
	aiRes := ParsePromoText(context.Background(), sampleDigest, now, func(ctx context.Context, sys, usr string) (string, string, error) {
		return "```json\n{\"promos\":[{\"title\":\"蚂蚁 MaaS 5000 积分\",\"vendor\":\"ant-maas\",\"category\":\"headline\",\"quota_badge\":\"5000 积分\",\"summary\":\"国内直连预付费积分\",\"claim_steps\":\"注册并选 TokenPlan\",\"caution\":\"归零扣费\",\"api_base_url\":\"https://maas-api.antdigital.com/v1\",\"default_model\":\"Ling-3.2-flash\",\"budget_guard\":true,\"total_token_limit\":20000000}]}\n```", "Mock Free T2", nil
	})
	if aiRes.Method != "llm" || aiRes.ModelUsed != "Mock Free T2" || len(aiRes.Promos) != 1 {
		t.Fatalf("unexpected AI parse result: %+v", aiRes)
	}
	if !aiRes.Promos[0].BudgetGuard || aiRes.Promos[0].APIBaseURL != "https://maas-api.antdigital.com/v1" {
		t.Fatalf("expected budget_guard and api_base_url from AI parse, got %+v", aiRes.Promos[0])
	}

	// 2. Test automatic fallback to heuristic engine when pool LLM fails
	fbRes := ParsePromoText(context.Background(), sampleDigest, now, func(ctx context.Context, sys, usr string) (string, string, error) {
		return "", "", errors.New("pool offline")
	})
	if fbRes.Method != "heuristic" || fbRes.FallbackReason == "" {
		t.Fatalf("expected heuristic fallback, got %+v", fbRes)
	}
	if len(fbRes.Promos) != 2 {
		t.Fatalf("expected 2 parsed promos from multi-item digest, got %d: %+v", len(fbRes.Promos), fbRes.Promos)
	}
	ant := fbRes.Promos[0]
	if ant.Vendor != "ant-maas" || !ant.BudgetGuard || ant.APIBaseURL != "https://maas-api.antdigital.com/v1" || !strings.Contains(ant.Caution, "扣费") {
		t.Fatalf("ant heuristic mismatch: %+v", ant)
	}
	zcode := fbRes.Promos[1]
	if zcode.Vendor != "bigmodel" || zcode.ExpiresAt == "" || !zcode.ExpiryBoost || zcode.TotalTokenLimit < 90_000_000 {
		t.Fatalf("zcode heuristic mismatch: %+v", zcode)
	}
}
