package radar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"llm-hub/internal/store"
)

// PromoDrop aliases store.PromoDrop so radar and store share one canonical schema.
type PromoDrop = store.PromoDrop

// PromoDropView adds live server-computed expiration and countdown metadata.
type PromoDropView struct {
	PromoDrop
	Expired      bool  `json:"expired"`
	RemainingSec int64 `json:"remaining_sec,omitempty"`
	ExpiringSoon bool  `json:"expiring_soon,omitempty"`
}

// CuratedPromoDrops returns the built-in free-token intel cards (including timed drops and safety cautions).
func CuratedPromoDrops() []PromoDrop {
	return []PromoDrop{
		{
			ID:              "ant-maas-5000",
			Title:           "蚂蚁集团 MaaS · 最高领 5000 积分",
			Vendor:          "ant-maas",
			Category:        "headline",
			CategoryLabel:   "今日头条 · API 预付费",
			QuotaBadge:      "5000 积分",
			Summary:         "国内直连 OpenAI 兼容接口（maas-api.antdigital.com/v1），聚合 Ling / DeepSeek / Qwen 等主流模型。新用户三步叠满 5000 积分。",
			ClaimSteps:      "1. 注册领邀请 2000 积分 → 2. 打开价格页领免费版 1000 积分 → 3. 支付宝搜「AI 福利社」找蚂蚁 MaaS 再领 2000 积分；创建 Key 务必选 TokenPlan 预付费。",
			Caution:         "默认 Key 删不掉 · 积分归零后仍会继续扣费 · 千万别泄露 Key！建议直接用下方按钮带「20M 总预算防扣费硬锁」接入。",
			Difficulty:      "极易",
			Stars:           4,
			SignupURL:       "https://maas.antdigital.com/",
			PricingURL:      "https://maas.antdigital.com/pricing",
			APIBaseURL:      "https://maas-api.antdigital.com/v1",
			TemplateKey:     "ant-maas",
			DefaultModel:    "Ling-3.2-flash",
			DefaultTier:     store.TierT2,
			TotalTokenLimit: 20_000_000,
			BudgetGuard:     true,
			PublishedAt:     "2026-12-18",
			SourceNote:      "免费 Token 情报 · 活动期内有效",
		},
		{
			ID:              "zhipu-zcode-100m",
			Title:           "智谱 ZCode · 周末送 1 亿 GLM-5.4 Token",
			Vendor:          "bigmodel",
			Category:        "weekend",
			CategoryLabel:   "周末福利 · 限时过期",
			QuotaBadge:      "1 亿 Token",
			Summary:         "智谱 ZCode 周末活动送 1 亿 GLM-5.4 Token，每账号限领一次，北京时间 12/18 21:00 与 12/20 00:00 两批应用内领取。",
			ClaimSteps:      "打开智谱 ZCode 应用内领取 1 亿 GLM-5.4 额度；若接入 API 节点，建议直接点下方「限时冲刺接入」，自动开启「临期优先冲刺」先烧完再切常驻池。",
			Caution:         "北京时间 12 月 21 日 09:00 过期作废！到期后 LLM Hub 会自动硬熔断锁死，防止过期后误扣余额。",
			Difficulty:      "极易",
			Stars:           4,
			SignupURL:       "https://open.bigmodel.cn/usercenter/apikeys",
			APIBaseURL:      "https://open.bigmodel.cn/api/paas/v4",
			TemplateKey:     "bigmodel",
			DefaultModel:    "glm-5.4",
			DefaultTier:     store.TierT1,
			TotalTokenLimit: 95_000_000,
			BudgetGuard:     true,
			ExpiryBoost:     true,
			ExpiresAt:       "2026-12-21T09:00:00+08:00",
			PublishedAt:     "2026-12-18",
			SourceNote:      "限时周末活动 · 临期优先消耗",
		},
		{
			ID:            "google-gemini-team-trial",
			Title:         "谷歌 Gemini Team 标准版 · 试用 1 个月",
			Vendor:        "google-gemini",
			Category:      "trial",
			CategoryLabel: "团队试用 · 需域名邮箱",
			QuotaBadge:    "试用 1 个月",
			Summary:       "Google Enterprise Gemini Team 标准版提供 1 个月试用，可拉 4 人组成 5 人小队，支持 Gemini 4 Hydrogen。",
			ClaimSteps:    "准备 .com / .de 等自定义域名邮箱与支付卡，访问官方试用入口注册并控制团队总人数 ≤ 5 人；记得在到期前关闭自动续费。",
			Caution:       "需绑卡且总人数超过 5 人会直接收费；仅含 Gemini 4 Hydrogen，适合作为非 API 客户端补充算力。",
			Difficulty:    "较难",
			Stars:         3,
			SignupURL:     "https://enterprise.gemini.google.com/signup/gemini_team/start?sku=gemini_team_standard",
			PublishedAt:   "2026-12-18",
			SourceNote:    "试用期 1 个月 · 注意人数上限",
		},
		{
			ID:            "freebuff-ds-v41-flash",
			Title:         "freebuff 上线 DeepSeek V4.1 Flash 1214",
			Vendor:        "freebuff",
			Category:      "app_free",
			CategoryLabel: "客户端免费 · 降智避坑",
			QuotaBadge:    "0 元 · 每日额度",
			Summary:       "手机与电脑端可直接体验 DeepSeek V4.1 Flash 1214，每日提供固定免费额度（含广告展示）。",
			ClaimSteps:    "适合手机/网页轻度尝鲜；若接入同类免费聚合/中转 API，务必在 LLM Hub 运行「4 步防降智体检」验证严格 JSON 与逻辑推理是否被量化降智。",
			Caution:       "疑似量化版本、存在明显降智风险，不建议用于 T1 复杂推理或高敏代码任务。",
			Difficulty:    "容易",
			Stars:         2,
			PublishedAt:   "2026-12-18",
			SourceNote:    "质量避坑提醒 · 建议用 4 步体检把关",
		},
	}
}

// EvaluatePromos annotates promo drops with live expired / countdown flags.
func EvaluatePromos(drops []PromoDrop, now time.Time) []PromoDropView {
	out := make([]PromoDropView, 0, len(drops))
	for _, d := range drops {
		v := PromoDropView{PromoDrop: d}
		if ts := strings.TrimSpace(d.ExpiresAt); ts != "" {
			if exp, err := time.Parse(time.RFC3339, ts); err == nil {
				if !now.Before(exp) {
					v.Expired = true
				} else {
					rem := int64(exp.Sub(now).Seconds())
					v.RemainingSec = rem
					v.ExpiringSoon = rem <= int64((72 * time.Hour).Seconds())
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// FetchPromoFeed downloads an optional user-configured JSON promo feed and merges it ahead of curated drops.
func FetchPromoFeed(ctx context.Context, feedURL, globalProxyURL string) ([]PromoDrop, error) {
	u := strings.TrimSpace(feedURL)
	if u == "" {
		return CuratedPromoDrops(), nil
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return CuratedPromoDrops(), fmt.Errorf("无效的情报源 URL: %s", u)
	}

	tr := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 6 * time.Second}).DialContext,
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	if p := strings.TrimSpace(globalProxyURL); p != "" {
		if pu, err := url.Parse(p); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{Transport: tr, Timeout: 12 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return CuratedPromoDrops(), err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LLM-Hub-Radar/1.2")

	resp, err := client.Do(req)
	if err != nil {
		return CuratedPromoDrops(), err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return CuratedPromoDrops(), fmt.Errorf("情报源返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CuratedPromoDrops(), err
	}

	var remote []PromoDrop
	if err := json.Unmarshal(body, &remote); err != nil {
		var wrapped struct {
			Promos []PromoDrop `json:"promos"`
		}
		if err2 := json.Unmarshal(body, &wrapped); err2 != nil {
			return CuratedPromoDrops(), fmt.Errorf("解析情报源 JSON 失败: %w", err2)
		}
		remote = wrapped.Promos
	}

	merged := make([]PromoDrop, 0, len(remote)+4)
	seen := make(map[string]bool)
	for _, d := range remote {
		if strings.TrimSpace(d.Title) == "" {
			continue
		}
		id := strings.TrimSpace(d.ID)
		if id == "" {
			id = strings.ToLower(strings.TrimSpace(d.Title))
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		d.ID = id
		merged = append(merged, d)
	}
	for _, d := range CuratedPromoDrops() {
		if !seen[d.ID] {
			seen[d.ID] = true
			merged = append(merged, d)
		}
	}
	return merged, nil
}
