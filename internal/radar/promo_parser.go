package radar

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"llm-hub/internal/store"
)

// PromoLLMFunc executes a lightweight text completion using an active provider from the pool.
type PromoLLMFunc func(ctx context.Context, systemPrompt, userPrompt string) (reply string, modelLabel string, err error)

// PromoParseResult reports the parsed promo cards and which extraction engine produced them.
type PromoParseResult struct {
	Method         string          `json:"method"` // "llm" | "heuristic"
	ModelUsed      string          `json:"model_used,omitempty"`
	FallbackReason string          `json:"fallback_reason,omitempty"`
	Promos         []PromoDropView `json:"promos"`
}

const promoParserSystemPrompt = `你是 LLM Hub 免费算力情报解析器。用户会粘贴来自抖音、小红书、群聊或博客的「免费 Token / 白嫖额度 / API 活动」文案。
请从中拆解出 1 到 6 条独立活动情报，严格只输出合法 JSON（不要 Markdown 代码块、不要多余说明），格式如下：
{
  "promos": [
    {
      "title": "简短标题（含平台与核心福利）",
      "vendor": "小写英文标识，如 ant-maas / bigmodel / google-gemini / openrouter / siliconflow / modelscope / custom",
      "category": "headline|weekend|trial|app_free",
      "category_label": "4-10字中文分类标签",
      "quota_badge": "额度徽章，如 5000 积分 / 1 亿 Token / 试用 1 个月 / 每日免费",
      "summary": "1-2句简明摘要",
      "claim_steps": "具体领取或接入步骤",
      "caution": "避坑风险（重点标注：绑卡、积分归零扣费、默认 Key 删不掉、超人数收费、过期作废、量化降智等；无明显风险可留空）",
      "difficulty": "极易|容易|较难",
      "stars": 4,
      "signup_url": "活动或注册链接（若原文有）",
      "pricing_url": "价格/免费版链接（若原文有）",
      "api_base_url": "OpenAI 兼容 API Base URL（如 https://.../v1，若无则留空）",
      "default_model": "文中提到的主力模型 ID（若有）",
      "default_tier": "t1|t2|t3",
      "total_token_limit": 20000000,
      "budget_guard": true,
      "expiry_boost": false,
      "expires_at": "RFC3339 到期时间（北京时间 +08:00，如 2026-12-21T09:00:00+08:00；无明确到期时间则留空）"
    }
  ]
}
规则：
1. 若提及「归零扣费 / 预付费 / 积分 / 一次性赠金 / 绑卡 / TokenPlan」，必须设 budget_guard=true 并给出合理的 total_token_limit（例如积分池 20000000，1亿活动 95000000）。
2. 若提及明确截止日期或周末过期，必须填写 expires_at（按当前年份推算，时区 +08:00）并设 expiry_boost=true。
3. 严禁编造原文中不存在的 URL。`

// ParsePromoText tries AI extraction via an in-pool model first, and automatically falls back
// to deterministic regex/heuristic extraction when the pool is offline or returns invalid JSON.
func ParsePromoText(ctx context.Context, rawText string, now time.Time, llmFn PromoLLMFunc) PromoParseResult {
	text := strings.TrimSpace(rawText)
	if text == "" {
		return PromoParseResult{Method: "heuristic"}
	}

	var fallbackReason string
	if llmFn != nil {
		nowStr := now.In(store.LoadLocation(store.TZShanghai)).Format("2006-01-02 15:04:05 +08:00")
		userPrompt := fmt.Sprintf("当前北京时间：%s\n\n请解析以下免费 Token 情报原文：\n%s", nowStr, text)
		reply, modelUsed, err := llmFn(ctx, promoParserSystemPrompt, userPrompt)
		if err != nil {
			fallbackReason = err.Error()
		} else if parsed, pErr := decodeLLMPromoJSON(reply, now); pErr == nil && len(parsed) > 0 {
			for i := range parsed {
				parsed[i].IsCustom = true
				if parsed[i].SourceNote == "" {
					parsed[i].SourceNote = "AI 自动拆解 · " + modelUsed
				}
			}
			return PromoParseResult{
				Method:    "llm",
				ModelUsed: modelUsed,
				Promos:    EvaluatePromos(parsed, now),
			}
		} else if pErr != nil {
			fallbackReason = "模型输出非标准 JSON，已自动切换本地正则引擎: " + pErr.Error()
		} else {
			fallbackReason = "模型未提取出有效条目，已自动切换本地正则引擎"
		}
	}

	drops := ParsePromoHeuristic(text, now)
	return PromoParseResult{
		Method:         "heuristic",
		FallbackReason: fallbackReason,
		Promos:         EvaluatePromos(drops, now),
	}
}

func decodeLLMPromoJSON(raw string, now time.Time) ([]PromoDrop, error) {
	cleaned := extractJSONEnvelope(raw)
	if cleaned == "" {
		return nil, fmt.Errorf("empty json")
	}

	var items []PromoDrop
	var wrapper struct {
		Promos []PromoDrop `json:"promos"`
	}
	if err := json.Unmarshal([]byte(cleaned), &wrapper); err == nil && len(wrapper.Promos) > 0 {
		items = wrapper.Promos
	} else if err2 := json.Unmarshal([]byte(cleaned), &items); err2 != nil {
		// Try single object
		var single PromoDrop
		if err3 := json.Unmarshal([]byte(cleaned), &single); err3 != nil || strings.TrimSpace(single.Title) == "" {
			return nil, err
		}
		items = []PromoDrop{single}
	}

	var out []PromoDrop
	for _, it := range items {
		it = normalizeParsedPromo(it, now)
		if it.Title != "" {
			out = append(out, it)
		}
	}
	return out, nil
}

func extractJSONEnvelope(raw string) string {
	s := strings.TrimSpace(raw)
	// Strip markdown fences if present
	if idx := strings.Index(s, "```"); idx >= 0 {
		s = s[idx+3:]
		if nl := strings.Index(s, "\n"); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	objStart := strings.Index(s, "{")
	arrStart := strings.Index(s, "[")
	if objStart >= 0 && (arrStart < 0 || objStart < arrStart) {
		if end := strings.LastIndex(s, "}"); end > objStart {
			return s[objStart : end+1]
		}
	}
	if arrStart >= 0 {
		if end := strings.LastIndex(s, "]"); end > arrStart {
			return s[arrStart : end+1]
		}
	}
	return s
}

var (
	reAnyURL        = regexp.MustCompile(`https?://[^\s"'<>()（）【】\[\]，。；;]+`)
	reMultiItemSplit = regexp.MustCompile(`(?m)^\s*(?:[0-9]{1,2}[\.、\)]\s*|0[1-9]\s*/\s*0[1-9]|【[^】]{2,20}】|[-*•]\s+)`)
	reQuotaBillion  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*亿\s*(?:[A-Za-z0-9._-]+\s*)?(?:token|Token|TOKEN|额度)?`)
	reQuotaPoints   = regexp.MustCompile(`(?:最高|送|领|赠)?\s*([0-9]+(?:\.[0-9]+)?)\s*(万|千|w|W|k|K)?\s*(积分|元|美元|\$|次|Token|token|M)`)
	reDateCN        = regexp.MustCompile(`(?:(\d{4})年)?(\d{1,2})\s*[月/\-\.]\s*(\d{1,2})\s*[日号]?\s*(?:(\d{1,2})\s*[:点时]\s*(\d{1,2})?)?`)
	reModelID       = regexp.MustCompile(`(?i)\b(deepseek[-_\s]?[a-z0-9.\-]+|glm[-_\s]?[0-9.a-z\-]+|gemini[-_\s]?[0-9.a-z\-]+|qwen[0-9.\-a-z/]+|ling[a-z0-9.\-]*|claude[-_\s]?[0-9.a-z\-]+|gpt[-_\s]?[0-9.a-z\-]+|llama[-_\s]?[0-9.a-z\-]+)\b`)
)

// ParsePromoHeuristic extracts 1..N structured promo cards from arbitrary Chinese/English text without requiring an LLM.
func ParsePromoHeuristic(rawText string, now time.Time) []PromoDrop {
	blocks := splitPromoBlocks(rawText)
	if len(blocks) == 0 {
		return nil
	}
	var out []PromoDrop
	for _, blk := range blocks {
		d := parseOnePromoBlock(blk, now)
		if d.Title != "" {
			out = append(out, d)
		}
	}
	return out
}

func splitPromoBlocks(raw string) []string {
	text := strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")
	if text == "" {
		return nil
	}

	// First try blank-line paragraph split when multiple substantial paragraphs exist
	if strings.Contains(text, "\n\n") {
		parts := regexp.MustCompile(`\n\s*\n+`).Split(text, -1)
		var good []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if len([]rune(p)) >= 12 {
				good = append(good, p)
			}
		}
		if len(good) >= 2 && len(good) <= 8 {
			return good
		}
	}

	// Otherwise try numbered list item boundaries (e.g. "1. ...", "2. ...")
	locs := reMultiItemSplit.FindAllStringIndex(text, -1)
	if len(locs) >= 2 {
		var blocks []string
		for i, loc := range locs {
			start := loc[0]
			end := len(text)
			if i+1 < len(locs) {
				end = locs[i+1][0]
			}
			chunk := strings.TrimSpace(text[start:end])
			if len([]rune(chunk)) >= 10 {
				blocks = append(blocks, chunk)
			}
		}
		if len(blocks) >= 2 {
			return blocks
		}
	}

	return []string{text}
}

func parseOnePromoBlock(blk string, now time.Time) PromoDrop {
	low := strings.ToLower(blk)
	lines := strings.Split(blk, "\n")
	firstLine := strings.TrimSpace(lines[0])
	firstLine = regexp.MustCompile(`^[0-9]{1,2}[\.、\)]\s*`).ReplaceAllString(firstLine, "")
	firstLine = strings.Trim(firstLine, " -*•")

	// Extract URLs and classify API base URL vs signup/pricing URL
	urls := reAnyURL.FindAllString(blk, -1)
	var apiBaseURL, signupURL, pricingURL string
	for _, u := range urls {
		u = strings.TrimRight(u, ".,;!?)]】）")
		lu := strings.ToLower(u)
		switch {
		case strings.Contains(lu, "/v1") || strings.Contains(lu, "/paas/v4") || strings.Contains(lu, "api.") || strings.Contains(lu, "-api."):
			if apiBaseURL == "" {
				apiBaseURL = strings.TrimSuffix(strings.TrimSuffix(u, "/chat/completions"), "/messages")
			}
		case strings.Contains(lu, "pricing") || strings.Contains(lu, "price"):
			if pricingURL == "" {
				pricingURL = u
			}
		default:
			if signupURL == "" {
				signupURL = u
			}
		}
	}

	// Detect vendor & smart API defaults
	vendor, vendorCN, knownAPI, knownModel := detectPromoVendor(low, apiBaseURL)
	if apiBaseURL == "" && knownAPI != "" && (strings.Contains(low, "api") || strings.Contains(low, "key") || strings.Contains(low, "token") || strings.Contains(low, "maas")) {
		apiBaseURL = knownAPI
	}

	model := ""
	if m := reModelID.FindString(blk); m != "" {
		model = strings.ReplaceAll(strings.TrimSpace(m), " ", "-")
	} else if knownModel != "" {
		model = knownModel
	}

	// Quota & lifetime token cap
	quotaBadge := "免费额度"
	var totalTokenLimit int64
	if m := reQuotaBillion.FindStringSubmatch(blk); len(m) >= 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 {
			quotaBadge = fmt.Sprintf("%s 亿 Token", m[1])
			totalTokenLimit = int64(v * 95_000_000)
		}
	} else if m := reQuotaPoints.FindStringSubmatch(blk); len(m) >= 4 {
		num, unit, kind := m[1], m[2], m[3]
		quotaBadge = strings.TrimSpace(num + unit + " " + kind)
		if kind == "积分" || kind == "元" || kind == "$" || kind == "美元" {
			totalTokenLimit = 20_000_000
		}
	} else if strings.Contains(blk, "试用") {
		if strings.Contains(blk, "1个月") || strings.Contains(blk, "1 个月") || strings.Contains(blk, "一个月") {
			quotaBadge = "试用 1 个月"
		} else {
			quotaBadge = "限时试用"
		}
	}

	// Expiration date extraction
	expiresAt := extractExpiryRFC3339(blk, now)
	expiryBoost := expiresAt != ""

	// Risk & Billing Guard detection
	var risks []string
	budgetGuard := false
	if containsAny(low, "归零", "扣费", "欠费", "预付费", "tokenplan", "超额收费", "收费", "积分") {
		budgetGuard = true
		if totalTokenLimit == 0 {
			totalTokenLimit = 20_000_000
		}
	}
	if containsAny(low, "归零", "仍会扣费", "继续扣费", "默认 key 删不掉", "删不掉") {
		risks = append(risks, "赠送积分归零后可能继续扣费，建议开启总预算防扣费硬锁且勿泄露 Key")
	}
	if containsAny(low, "绑卡", "信用卡", "自动续费") {
		risks = append(risks, "需要绑卡，务必记录到期日并及时取消自动续费")
	}
	if containsAny(low, "5人", "5 人", "五人") && containsAny(low, "收费", "扣费") {
		risks = append(risks, "团队人数超过上限将触发收费")
	}
	if containsAny(low, "量化", "降智") {
		risks = append(risks, "疑似量化/降智版本，入池后建议执行 4 步防降智体检")
	}
	if expiresAt != "" && containsAny(low, "过期", "作废", "截止", "限时", "周末") {
		risks = append(risks, "限时额度过期作废，建议开启临期优先冲刺并在到期后自动锁死")
	}

	// Category & Tier
	category := "headline"
	categoryLabel := "自定义情报 · API 额度"
	difficulty := "容易"
	defaultTier := store.TierT2
	switch {
	case containsAny(low, "周末", "限时", "过期", "两批"):
		category = "weekend"
		categoryLabel = "限时福利 · 临期冲刺"
		defaultTier = store.TierT1
	case containsAny(low, "试用", "绑卡", "域名邮箱", "team"):
		category = "trial"
		categoryLabel = "限时试用 · 需注意续费"
		difficulty = "较难"
	case apiBaseURL == "" && containsAny(low, "广告", "手机", "app", "客户端", "网页", "量化", "降智"):
		category = "app_free"
		categoryLabel = "客户端免费 · 质量提醒"
		defaultTier = store.TierT3
	case budgetGuard:
		category = "headline"
		categoryLabel = "预付费赠金 · 已加防扣锁"
		difficulty = "极易"
	}

	title := firstLine
	if len([]rune(title)) > 34 {
		title = string([]rune(title)[:34]) + "…"
	}
	if vendorCN != "" && !strings.Contains(title, vendorCN) && len([]rune(title)) < 20 {
		title = vendorCN + " · " + title
	}
	if title == "" {
		title = vendorCN + " 免费额度情报"
	}

	summary := strings.TrimSpace(strings.ReplaceAll(blk, "\n", " "))
	if len([]rune(summary)) > 110 {
		summary = string([]rune(summary)[:110]) + "…"
	}

	claimSteps := "按原文链接完成注册领取；若为 OpenAI 兼容 API，点击下方按钮即可带防扣费锁/到期时间一键预填入池。"
	if apiBaseURL != "" {
		claimSteps = fmt.Sprintf("获取 API Key 后点下方按钮预填接口 %s（可先拉取 /models 再跑 4 步体检）。", apiBaseURL)
	}

	return normalizeParsedPromo(PromoDrop{
		Title:           title,
		Vendor:          vendor,
		Category:        category,
		CategoryLabel:   categoryLabel,
		QuotaBadge:      quotaBadge,
		Summary:         summary,
		ClaimSteps:      claimSteps,
		Caution:         strings.Join(risks, "；"),
		Difficulty:      difficulty,
		Stars:           4,
		SignupURL:       signupURL,
		PricingURL:      pricingURL,
		APIBaseURL:      apiBaseURL,
		DefaultModel:    model,
		DefaultTier:     defaultTier,
		TotalTokenLimit: totalTokenLimit,
		BudgetGuard:     budgetGuard,
		ExpiryBoost:     expiryBoost,
		ExpiresAt:       expiresAt,
		SourceNote:      "本地正则引擎自动解析",
		IsCustom:        true,
	}, now)
}

func detectPromoVendor(low, apiBaseURL string) (vendor, labelCN, defaultAPI, defaultModel string) {
	check := low + " " + strings.ToLower(apiBaseURL)
	switch {
	case containsAny(check, "antdigital", "蚂蚁", "支付宝", "ling-"):
		return "ant-maas", "蚂蚁集团 MaaS", "https://maas-api.antdigital.com/v1", "Ling-3.2-flash"
	case containsAny(check, "bigmodel", "智谱", "zcode", "glm-"):
		return "bigmodel", "智谱 BigModel", "https://open.bigmodel.cn/api/paas/v4", "glm-5.4"
	case containsAny(check, "openrouter"):
		return "openrouter", "OpenRouter", "https://openrouter.ai/api/v1", "qwen/qwen3-coder:free"
	case containsAny(check, "aistudio", "gemini", "谷歌", "google"):
		return "google-gemini", "Google Gemini", "", "gemini-2.5-flash"
	case containsAny(check, "siliconflow", "硅基"):
		return "siliconflow", "硅基流动", "https://api.siliconflow.cn/v1", "Qwen/Qwen2.5-7B-Instruct"
	case containsAny(check, "modelscope", "魔搭"):
		return "modelscope", "魔搭 ModelScope", "https://api-inference.modelscope.cn/v1", "Qwen/Qwen3-235B-A22B"
	case containsAny(check, "groq"):
		return "groq", "Groq", "https://api.groq.com/openai/v1", "llama-3.3-70b-versatile"
	case containsAny(check, "cerebras"):
		return "cerebras", "Cerebras", "https://api.cerebras.ai/v1", "qwen-3-235b-a22b-instruct-2507"
	case containsAny(check, "nvidia", "nim"):
		return "nvidia-nim", "NVIDIA NIM", "https://integrate.api.nvidia.com/v1", "deepseek-ai/deepseek-r1"
	case containsAny(check, "freebuff"):
		return "freebuff", "freebuff", "", "DeepSeek-V4.1-Flash-1214"
	default:
		if apiBaseURL != "" {
			if u, err := url.Parse(apiBaseURL); err == nil && u.Hostname() != "" {
				return strings.ToLower(u.Hostname()), u.Hostname(), apiBaseURL, ""
			}
		}
		return "custom-promo", "免费渠道", "", ""
	}
}

func extractExpiryRFC3339(text string, now time.Time) string {
	loc := store.LoadLocation(store.TZShanghai)
	nowCST := now.In(loc)

	// Look for sentences mentioning expiration/deadline first
	target := text
	for _, line := range strings.Split(text, "\n") {
		if containsAny(strings.ToLower(line), "过期", "截止", "作废", "有效", "到期", "结束") {
			target = line
			break
		}
	}

	matches := reDateCN.FindAllStringSubmatch(target, -1)
	if len(matches) == 0 && target != text {
		matches = reDateCN.FindAllStringSubmatch(text, -1)
	}
	if len(matches) > 0 {
		// Pick the last date on the deadline line (usually the end/expiration date)
		m := matches[len(matches)-1]
		year := nowCST.Year()
		if m[1] != "" {
			if y, err := strconv.Atoi(m[1]); err == nil && y >= 2024 && y <= 2035 {
				year = y
			}
		}
		month, _ := strconv.Atoi(m[2])
		day, _ := strconv.Atoi(m[3])
		hour, minute := 23, 59
		if m[4] != "" {
			hour, _ = strconv.Atoi(m[4])
			minute = 0
			if m[5] != "" {
				minute, _ = strconv.Atoi(m[5])
			}
		}
		if month >= 1 && month <= 12 && day >= 1 && day <= 31 && hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59 {
			t := time.Date(year, time.Month(month), day, hour, minute, 0, 0, loc)
			// Only accept dates that look like an expiration (within reasonable window or explicitly marked)
			if containsAny(strings.ToLower(target), "过期", "截止", "作废", "到期", "结束", "valid", "expire") || t.After(nowCST) {
				return t.Format(time.RFC3339)
			}
		}
	}
	if containsAny(strings.ToLower(text), "月底", "本月底") {
		firstNext := time.Date(nowCST.Year(), nowCST.Month()+1, 1, 0, 0, 0, 0, loc)
		endMonth := firstNext.Add(-time.Minute)
		return endMonth.Format(time.RFC3339)
	}
	return ""
}

func normalizeParsedPromo(d PromoDrop, now time.Time) PromoDrop {
	d.Title = strings.TrimSpace(d.Title)
	d.Vendor = strings.TrimSpace(strings.ToLower(d.Vendor))
	if d.Vendor == "" {
		d.Vendor = "custom-promo"
	}
	if strings.TrimSpace(d.ID) == "" {
		d.ID = store.NewID("promo")
	}
	switch d.Category {
	case "headline", "weekend", "trial", "app_free":
	default:
		if d.APIBaseURL != "" {
			d.Category = "headline"
		} else {
			d.Category = "app_free"
		}
	}
	if strings.TrimSpace(d.CategoryLabel) == "" {
		d.CategoryLabel = "自定义情报"
	}
	if strings.TrimSpace(d.QuotaBadge) == "" {
		d.QuotaBadge = "免费额度"
	}
	if strings.TrimSpace(d.Difficulty) == "" {
		d.Difficulty = "容易"
	}
	if d.Stars <= 0 || d.Stars > 5 {
		d.Stars = 4
	}
	if d.DefaultTier == "" {
		d.DefaultTier = store.TierT2
	}
	if d.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, d.ExpiresAt); err != nil {
			d.ExpiresAt = ""
		} else {
			d.ExpiryBoost = true
		}
	}
	if d.BudgetGuard && d.TotalTokenLimit <= 0 {
		d.TotalTokenLimit = 20_000_000
	}
	if strings.TrimSpace(d.PublishedAt) == "" {
		d.PublishedAt = now.In(store.LoadLocation(store.TZShanghai)).Format("2006-01-02")
	}
	return d
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
