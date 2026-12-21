package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"llm-hub/internal/router"
	"llm-hub/internal/store"
)

const (
	maxFailoverAttempts = 4
	maxRequestBodyBytes = 16 << 20 // 16 MB
)

// Proxy handles OpenAI /v1/chat/completions and Anthropic /v1/messages requests.
type Proxy struct {
	store  *store.Store
	router *router.Router
	onLog  func(store.RequestLog)
}

// New creates a Proxy wired to store and router.
func New(s *store.Store, r *router.Router) *Proxy {
	return &Proxy{store: s, router: r}
}

// SetOnLog registers an optional callback invoked whenever a request log is recorded.
func (p *Proxy) SetOnLog(fn func(store.RequestLog)) {
	p.onLog = fn
}

func (p *Proxy) emitLog(entry store.RequestLog) {
	saved, _ := p.store.RecordLog(entry)
	if p.onLog != nil {
		p.onLog(saved)
	}
}

func requestedTierFromModel(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "", "tier-auto", "auto":
		return store.TierAuto
	case "tier-t1", "t1":
		return store.TierT1
	case "tier-t2", "t2":
		return store.TierT2
	case "tier-t3", "t3":
		return store.TierT3
	default:
		return ""
	}
}

func isTierDowngraded(requestedTier, actualTier string) bool {
	if requestedTier == "" || requestedTier == store.TierAuto || actualTier == "" {
		return false
	}
	return requestedTier != actualTier
}

func outcomeFromFailure(status int, cls store.FailureClass) string {
	switch {
	case cls == store.FailureContentPolicy:
		return "content_policy"
	case cls == store.FailureBudgetExhausted:
		return "budget_exhausted"
	case cls == store.FailureDailyQuota:
		return "quota_exhausted"
	case status == http.StatusTooManyRequests:
		return "rate_limited"
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "auth_error"
	default:
		return "error"
	}
}

// DetectClientApp attributes requests via X-Client-App header or sk-<appname> API keys.
func DetectClientApp(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("X-Client-App")); h != "" {
		return h
	}
	key := strings.TrimSpace(r.Header.Get("x-api-key"))
	if key == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			key = strings.TrimSpace(auth[7:])
		}
	}
	lower := strings.ToLower(key)
	switch {
	case lower == "sk-claude" || strings.Contains(lower, "claude"):
		return "Claude Code"
	case lower == "sk-cursor" || strings.Contains(lower, "cursor"):
		return "Cursor"
	case lower == "sk-aider" || strings.Contains(lower, "aider"):
		return "Aider"
	case lower == "sk-agent" || strings.HasPrefix(lower, "sk-agent-"):
		return "AI Agent"
	case lower == "sk-cli" || strings.HasPrefix(lower, "sk-cli-"):
		return "CLI App"
	case lower == "sk-cline" || strings.Contains(lower, "cline"):
		return "Cline"
	case lower == "sk-continue":
		return "Continue"
	case lower == "sk-windsurf":
		return "Windsurf"
	case lower == "sk-codex":
		return "Codex"
	case strings.HasPrefix(lower, "sk-"):
		rawName := strings.TrimSpace(key[3:])
		if rawName == "" || strings.EqualFold(rawName, "local") || len(rawName) > 24 {
			return "Local"
		}
		return formatClientAlias(rawName)
	default:
		return "Local"
	}
}

func formatClientAlias(raw string) string {
	for _, r := range raw {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlphaNum && r != '-' && r != '_' {
			return "Local"
		}
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '-' || r == '_' })
	if len(parts) == 0 {
		return "Local"
	}
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		if len(part) <= 3 && strings.ToUpper(part) == part {
			parts[i] = part
		} else {
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		}
	}
	return strings.Join(parts, " ")
}

// EstimateTokens provides a fast fallback token estimate for mixed EN/CJK text.
func EstimateTokens(text string) int64 {
	if text == "" {
		return 0
	}
	runes := utf8.RuneCountInString(text)
	bytesLen := len(text)
	// CJK chars are ~1.2 tokens each, ASCII ~0.28 tokens/char -> blend rune & byte lengths
	est := float64(runes)*0.35 + float64(bytesLen-runes)*0.30
	if est < 1 {
		return 1
	}
	return int64(est)
}

// HTTPClientForProvider constructs an HTTP client honoring provider dial timeout and proxy settings.
func HTTPClientForProvider(p *store.Provider, globalProxyURL string, totalTimeout time.Duration) *http.Client {
	dialTimeout := time.Duration(p.DialTimeoutMS) * time.Millisecond
	if dialTimeout <= 0 {
		dialTimeout = 5 * time.Second
	}
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   dialTimeout,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       60 * time.Second,
	}

	if p.UseProxy {
		rawProxy := strings.TrimSpace(p.ProxyURL)
		if rawProxy == "" {
			rawProxy = strings.TrimSpace(globalProxyURL)
		}
		if rawProxy != "" {
			if parsed, err := url.Parse(rawProxy); err == nil {
				tr.Proxy = http.ProxyURL(parsed)
			}
		} else {
			tr.Proxy = http.ProxyFromEnvironment
		}
	} else {
		// Explicitly bypass system proxy for direct CN / local LAN nodes
		tr.Proxy = nil
	}

	return &http.Client{
		Transport: tr,
		Timeout:   totalTimeout,
	}
}

// ClassifyFailure inspects an upstream status/body/error to determine circuit breaker action.
func ClassifyFailure(statusCode int, body string, err error) store.FailureClass {
	lower := strings.ToLower(body)
	if err != nil {
		errLow := strings.ToLower(err.Error())
		if strings.Contains(errLow, "connection refused") ||
			strings.Contains(errLow, "no such host") ||
			strings.Contains(errLow, "network is unreachable") {
			return store.FailureImmediate
		}
		return store.FailureSoft
	}

	// Content-policy rejections (e.g. error code 20001 / content_filter / data_inspection_failed)
	if strings.Contains(lower, "20001") ||
		strings.Contains(lower, "content_filter") ||
		strings.Contains(lower, "content_policy") ||
		strings.Contains(lower, "data_inspection_failed") ||
		strings.Contains(lower, "inappropriate content") ||
		strings.Contains(lower, "safety_settings") ||
		strings.Contains(lower, "prohibited_content") {
		return store.FailureContentPolicy
	}

	// Prepaid credit / balance exhaustion (e.g. Ant MaaS / domestic TokenPlan / balance empty)
	if statusCode == http.StatusPaymentRequired || statusCode == http.StatusForbidden || statusCode == http.StatusTooManyRequests || statusCode == http.StatusBadRequest {
		if strings.Contains(lower, "insufficient_balance") ||
			strings.Contains(lower, "balance is not enough") ||
			strings.Contains(lower, "account balance") ||
			strings.Contains(lower, "arrearage") ||
			strings.Contains(lower, "credit_exhausted") ||
			strings.Contains(lower, "余额不足") ||
			strings.Contains(lower, "积分不足") ||
			strings.Contains(lower, "欠费") ||
			strings.Contains(lower, "额度已用完") ||
			strings.Contains(lower, "token_plan") && strings.Contains(lower, "exhaust") {
			return store.FailureBudgetExhausted
		}
	}

	// Daily quota / credit exhaustion -> midnight cooldown in reset_tz
	if statusCode == http.StatusTooManyRequests || statusCode == http.StatusForbidden || statusCode == http.StatusPaymentRequired {
		if strings.Contains(lower, "daily") ||
			strings.Contains(lower, "free-models-per-day") ||
			strings.Contains(lower, "rpd") ||
			strings.Contains(lower, "quota exceeded") ||
			strings.Contains(lower, "insufficient_quota") ||
			strings.Contains(lower, "exceeded your current quota") ||
			strings.Contains(lower, "credits") && strings.Contains(lower, "exhausted") {
			return store.FailureDailyQuota
		}
	}

	switch statusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound:
		return store.FailureImmediate
	case http.StatusTooManyRequests:
		return store.FailureSoft
	default:
		if statusCode >= 500 {
			return store.FailureSoft
		}
		// 400 Bad Request is usually payload-specific; treat as soft or content policy
		return store.FailureSoft
	}
}

// HandleChatCompletions handles POST /v1/chat/completions (OpenAI compatible).
func (p *Proxy) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes))
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "failed to read request body")
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON request body")
		return
	}

	requestedModel, _ := payload["model"].(string)
	stream, _ := payload["stream"].(bool)
	hasTools := false
	if tools, ok := payload["tools"].([]any); ok && len(tools) > 0 {
		hasTools = true
	}
	clientApp := DetectClientApp(r)
	estInTok := EstimateTokens(string(rawBody))

	excludeIDs := map[string]bool{}
	excludeVendors := map[string]bool{}
	settings := p.store.GetSettings()

	var lastStatus int
	var lastErrBody string
	var lastErrMsg string
	var lastSel *router.Selection
	var attempts []store.RouteAttempt
	reqTier := requestedTierFromModel(requestedModel)

	for attempt := 0; attempt < maxFailoverAttempts; attempt++ {
		sel, selErr := p.router.Select(router.SelectRequest{
			RequestedModel:       requestedModel,
			HasTools:             hasTools,
			EstimatedInputTokens: int(estInTok),
			PreferredFormat:      store.FormatOpenAI,
			ExcludeProviderIDs:   excludeIDs,
			ExcludeVendors:       excludeVendors,
		})
		if selErr != nil {
			if attempt == 0 {
				writeExhaustedError(w, selErr, false)
				p.emitLog(store.RequestLog{
					Client:         clientApp,
					Endpoint:       "/v1/chat/completions",
					RequestedModel: requestedModel,
					RequestedTier:  reqTier,
					Stream:         stream,
					Status:         http.StatusTooManyRequests,
					Error:          selErr.Error(),
				})
				return
			}
			// We already tried at least one provider and have no more fallback candidates.
			break
		}

		lastSel = sel
		prov := sel.Provider
		start := time.Now()
		status, errBody, errMsg, handled := p.forwardOpenAI(w, r.Context(), prov, settings.GlobalProxyURL, payload, stream, clientApp, requestedModel, reqTier, sel.ResolvedTier, estInTok, attempt, attempts)
		sel.Release()

		if handled {
			return
		}

		attemptMS := time.Since(start).Milliseconds()
		lastStatus = status
		lastErrBody = errBody
		lastErrMsg = errMsg
		excludeIDs[prov.ID] = true

		var callErr error
		if status == 0 {
			callErr = errors.New(errMsg)
		}
		cls := ClassifyFailure(status, errBody, callErr)
		attempts = append(attempts, store.RouteAttempt{
			ProviderID:   prov.ID,
			ProviderName: prov.Name,
			Model:        prov.Model,
			Tier:         prov.Tier,
			StatusCode:   status,
			LatencyMS:    attemptMS,
			Outcome:      outcomeFromFailure(status, cls),
			Error:        truncateLog(errMsg, 120),
		})
		_ = p.store.RecordFailure(prov.ID, cls, errMsg)
		if cls == store.FailureContentPolicy {
			// Switch to another vendor on content policy rejection without tripping this provider's breaker
			excludeVendors[strings.ToLower(prov.Vendor)] = true
		}
	}

	// All attempts failed
	if lastStatus == 0 {
		lastStatus = http.StatusBadGateway
	}
	if lastSel != nil {
		p.emitLog(store.RequestLog{
			Client:         clientApp,
			Endpoint:       "/v1/chat/completions",
			RequestedModel: requestedModel,
			RequestedTier:  reqTier,
			ResolvedTier:   lastSel.ResolvedTier,
			ActualTier:     lastSel.ResolvedTier,
			Downgraded:     isTierDowngraded(reqTier, lastSel.ResolvedTier),
			ProviderID:     lastSel.Provider.ID,
			ProviderName:   lastSel.Provider.Name,
			Vendor:         lastSel.Provider.Vendor,
			UpstreamModel:  lastSel.Provider.Model,
			IsPaid:         lastSel.Provider.IsPaid,
			Stream:         stream,
			Status:         lastStatus,
			FailoverCount:  len(excludeIDs) - 1,
			Attempts:       attempts,
			Error:          lastErrMsg,
		})
	}
	if json.Valid([]byte(lastErrBody)) && len(lastErrBody) > 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(lastStatus)
		_, _ = w.Write([]byte(lastErrBody))
		return
	}
	writeOpenAIError(w, lastStatus, "upstream_error", lastErrMsg)
}

func (p *Proxy) forwardOpenAI(
	w http.ResponseWriter,
	ctx context.Context,
	prov *store.Provider,
	globalProxy string,
	origPayload map[string]any,
	stream bool,
	clientApp string,
	requestedModel string,
	requestedTier string,
	resolvedTier string,
	estInTok int64,
	failoverCount int,
	prevAttempts []store.RouteAttempt,
) (status int, errBody string, errMsg string, handled bool) {
	// Shallow copy payload and swap model name to upstream provider's actual model
	fwdPayload := make(map[string]any, len(origPayload)+1)
	for k, v := range origPayload {
		fwdPayload[k] = v
	}
	fwdPayload["model"] = prov.Model

	reqBytes, err := json.Marshal(fwdPayload)
	if err != nil {
		return http.StatusInternalServerError, "", "failed to encode upstream request", false
	}

	endpoint := buildOpenAIEndpoint(prov.BaseURL)
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return 0, "", err.Error(), false
	}
	upReq.Header.Set("Content-Type", "application/json")
	if prov.APIKey != "" {
		upReq.Header.Set("Authorization", "Bearer "+prov.APIKey)
	}
	if strings.EqualFold(prov.Vendor, "openrouter") {
		upReq.Header.Set("HTTP-Referer", "http://127.0.0.1:8790")
		upReq.Header.Set("X-Title", "LLM Hub")
	}

	totalTimeout := 180 * time.Second
	if stream {
		totalTimeout = 0 // rely on context cancellation + ResponseHeaderTimeout for SSE
	}
	client := HTTPClientForProvider(prov, globalProxy, totalTimeout)
	start := time.Now()
	resp, err := client.Do(upReq)
	if err != nil {
		return 0, "", err.Error(), false
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		bodyStr := strings.TrimSpace(string(b))
		return resp.StatusCode, bodyStr, fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateLog(bodyStr, 180)), false
	}

	// Success headers received -> commit response to client!
	w.Header().Set("X-LLM-Hub-Provider", prov.Name)
	w.Header().Set("X-LLM-Hub-Tier", resolvedTier)
	w.Header().Set("X-LLM-Hub-Model", prov.Model)

	if stream {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)

		inTok, outTok := copyAndSniffOpenAISSE(w, resp.Body)
		if inTok == 0 {
			inTok = estInTok
		}
		latency := time.Since(start).Milliseconds()
		_ = p.store.RecordSuccess(prov.ID, latency, inTok, outTok)
		allAttempts := append(append([]store.RouteAttempt(nil), prevAttempts...), store.RouteAttempt{
			ProviderID:   prov.ID,
			ProviderName: prov.Name,
			Model:        prov.Model,
			Tier:         prov.Tier,
			StatusCode:   http.StatusOK,
			LatencyMS:    latency,
			Outcome:      "ok",
		})
		p.emitLog(store.RequestLog{
			Client:           clientApp,
			Endpoint:         "/v1/chat/completions",
			RequestedModel:   requestedModel,
			RequestedTier:    requestedTier,
			ResolvedTier:     resolvedTier,
			ActualTier:       resolvedTier,
			Downgraded:       isTierDowngraded(requestedTier, resolvedTier),
			ProviderID:       prov.ID,
			ProviderName:     prov.Name,
			Vendor:           prov.Vendor,
			UpstreamModel:    prov.Model,
			IsPaid:           prov.IsPaid,
			Stream:           true,
			Status:           http.StatusOK,
			LatencyMS:        latency,
			PromptTokens:     inTok,
			CompletionTokens: outTok,
			TotalTokens:      inTok + outTok,
			FailoverCount:    failoverCount,
			Attempts:         allAttempts,
		})
		return http.StatusOK, "", "", true
	}

	// Non-streaming OpenAI response
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return http.StatusBadGateway, "", err.Error(), false
	}

	inTok, outTok := extractOpenAIUsage(respBytes, estInTok)
	latency := time.Since(start).Milliseconds()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBytes)

	_ = p.store.RecordSuccess(prov.ID, latency, inTok, outTok)
	allAttempts := append(append([]store.RouteAttempt(nil), prevAttempts...), store.RouteAttempt{
		ProviderID:   prov.ID,
		ProviderName: prov.Name,
		Model:        prov.Model,
		Tier:         prov.Tier,
		StatusCode:   http.StatusOK,
		LatencyMS:    latency,
		Outcome:      "ok",
	})
	p.emitLog(store.RequestLog{
		Client:           clientApp,
		Endpoint:         "/v1/chat/completions",
		RequestedModel:   requestedModel,
		RequestedTier:    requestedTier,
		ResolvedTier:     resolvedTier,
		ActualTier:       resolvedTier,
		Downgraded:       isTierDowngraded(requestedTier, resolvedTier),
		ProviderID:       prov.ID,
		ProviderName:     prov.Name,
		Vendor:           prov.Vendor,
		UpstreamModel:    prov.Model,
		IsPaid:           prov.IsPaid,
		Stream:           false,
		Status:           http.StatusOK,
		LatencyMS:        latency,
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		TotalTokens:      inTok + outTok,
		FailoverCount:    failoverCount,
		Attempts:         allAttempts,
	})
	return http.StatusOK, "", "", true
}

// HandleAnthropicMessages handles POST /v1/messages (Anthropic Messages API).
func (p *Proxy) HandleAnthropicMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAnthropicError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes))
	if err != nil {
		writeAnthropicError(w, http.StatusBadRequest, "invalid_request_error", "failed to read request body")
		return
	}
	var anthReq AnthropicRequest
	if err := json.Unmarshal(rawBody, &anthReq); err != nil {
		writeAnthropicError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON request body")
		return
	}

	clientApp := DetectClientApp(r)
	estInTok := EstimateTokens(string(rawBody))
	hasTools := len(anthReq.Tools) > 0
	excludeIDs := map[string]bool{}
	excludeVendors := map[string]bool{}
	settings := p.store.GetSettings()

	var lastStatus int
	var lastErrBody string
	var lastErrMsg string
	var lastSel *router.Selection
	var attempts []store.RouteAttempt
	reqTier := requestedTierFromModel(anthReq.Model)

	for attempt := 0; attempt < maxFailoverAttempts; attempt++ {
		sel, selErr := p.router.Select(router.SelectRequest{
			RequestedModel:       anthReq.Model,
			HasTools:             hasTools,
			EstimatedInputTokens: int(estInTok),
			PreferredFormat:      store.FormatAnthropic,
			ExcludeProviderIDs:   excludeIDs,
			ExcludeVendors:       excludeVendors,
		})
		if selErr != nil {
			if attempt == 0 {
				writeExhaustedError(w, selErr, true)
				p.emitLog(store.RequestLog{
					Client:         clientApp,
					Endpoint:       "/v1/messages",
					RequestedModel: anthReq.Model,
					RequestedTier:  reqTier,
					Stream:         anthReq.Stream,
					Status:         http.StatusTooManyRequests,
					Error:          selErr.Error(),
				})
				return
			}
			break
		}

		lastSel = sel
		prov := sel.Provider
		var status int
		var errBody, errMsg string
		var handled bool
		start := time.Now()

		if strings.EqualFold(prov.Format, store.FormatAnthropic) {
			status, errBody, errMsg, handled = p.forwardNativeAnthropic(w, r, prov, settings.GlobalProxyURL, rawBody, anthReq, clientApp, reqTier, sel.ResolvedTier, estInTok, attempt, attempts)
		} else {
			status, errBody, errMsg, handled = p.bridgeAnthropicToOpenAI(w, r.Context(), prov, settings.GlobalProxyURL, anthReq, clientApp, reqTier, sel.ResolvedTier, estInTok, attempt, attempts)
		}
		sel.Release()

		if handled {
			return
		}

		attemptMS := time.Since(start).Milliseconds()
		lastStatus = status
		lastErrBody = errBody
		lastErrMsg = errMsg
		excludeIDs[prov.ID] = true

		var callErr error
		if status == 0 {
			callErr = errors.New(errMsg)
		}
		cls := ClassifyFailure(status, errBody, callErr)
		attempts = append(attempts, store.RouteAttempt{
			ProviderID:   prov.ID,
			ProviderName: prov.Name,
			Model:        prov.Model,
			Tier:         prov.Tier,
			StatusCode:   status,
			LatencyMS:    attemptMS,
			Outcome:      outcomeFromFailure(status, cls),
			Error:        truncateLog(errMsg, 120),
		})
		_ = p.store.RecordFailure(prov.ID, cls, errMsg)
		if cls == store.FailureContentPolicy {
			excludeVendors[strings.ToLower(prov.Vendor)] = true
		}
	}

	if lastStatus == 0 {
		lastStatus = http.StatusBadGateway
	}
	if lastSel != nil {
		p.emitLog(store.RequestLog{
			Client:         clientApp,
			Endpoint:       "/v1/messages",
			RequestedModel: anthReq.Model,
			RequestedTier:  reqTier,
			ResolvedTier:   lastSel.ResolvedTier,
			ActualTier:     lastSel.ResolvedTier,
			Downgraded:     isTierDowngraded(reqTier, lastSel.ResolvedTier),
			ProviderID:     lastSel.Provider.ID,
			ProviderName:   lastSel.Provider.Name,
			Vendor:         lastSel.Provider.Vendor,
			UpstreamModel:  lastSel.Provider.Model,
			IsPaid:         lastSel.Provider.IsPaid,
			Stream:         anthReq.Stream,
			Status:         lastStatus,
			FailoverCount:  len(excludeIDs) - 1,
			Attempts:       attempts,
			Error:          lastErrMsg,
		})
	}
	if json.Valid([]byte(lastErrBody)) && len(lastErrBody) > 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(lastStatus)
		_, _ = w.Write([]byte(lastErrBody))
		return
	}
	writeAnthropicError(w, lastStatus, "api_error", lastErrMsg)
}

func (p *Proxy) forwardNativeAnthropic(
	w http.ResponseWriter,
	r *http.Request,
	prov *store.Provider,
	globalProxy string,
	rawBody []byte,
	anthReq AnthropicRequest,
	clientApp string,
	requestedTier string,
	resolvedTier string,
	estInTok int64,
	failoverCount int,
	prevAttempts []store.RouteAttempt,
) (status int, errBody string, errMsg string, handled bool) {
	var bodyMap map[string]any
	if err := json.Unmarshal(rawBody, &bodyMap); err != nil {
		return http.StatusBadRequest, "", "invalid json", false
	}
	bodyMap["model"] = prov.Model
	fwdBytes, _ := json.Marshal(bodyMap)

	endpoint := buildAnthropicEndpoint(prov.BaseURL)
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, bytes.NewReader(fwdBytes))
	if err != nil {
		return 0, "", err.Error(), false
	}
	upReq.Header.Set("Content-Type", "application/json")
	if prov.APIKey != "" {
		upReq.Header.Set("x-api-key", prov.APIKey)
	}
	anthVer := r.Header.Get("anthropic-version")
	if anthVer == "" {
		anthVer = "2023-06-01"
	}
	upReq.Header.Set("anthropic-version", anthVer)

	totalTimeout := 180 * time.Second
	if anthReq.Stream {
		totalTimeout = 0
	}
	client := HTTPClientForProvider(prov, globalProxy, totalTimeout)
	start := time.Now()
	resp, err := client.Do(upReq)
	if err != nil {
		return 0, "", err.Error(), false
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		bodyStr := strings.TrimSpace(string(b))
		return resp.StatusCode, bodyStr, fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateLog(bodyStr, 180)), false
	}

	w.Header().Set("X-LLM-Hub-Provider", prov.Name)
	w.Header().Set("X-LLM-Hub-Tier", resolvedTier)
	w.Header().Set("X-LLM-Hub-Model", prov.Model)

	if anthReq.Stream {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)

		inTok, outTok := copyAndSniffAnthropicSSE(w, resp.Body)
		if inTok == 0 {
			inTok = estInTok
		}
		latency := time.Since(start).Milliseconds()
		_ = p.store.RecordSuccess(prov.ID, latency, inTok, outTok)
		allAttempts := append(append([]store.RouteAttempt(nil), prevAttempts...), store.RouteAttempt{
			ProviderID:   prov.ID,
			ProviderName: prov.Name,
			Model:        prov.Model,
			Tier:         prov.Tier,
			StatusCode:   http.StatusOK,
			LatencyMS:    latency,
			Outcome:      "ok",
		})
		p.emitLog(store.RequestLog{
			Client:           clientApp,
			Endpoint:         "/v1/messages",
			RequestedModel:   anthReq.Model,
			RequestedTier:    requestedTier,
			ResolvedTier:     resolvedTier,
			ActualTier:       resolvedTier,
			Downgraded:       isTierDowngraded(requestedTier, resolvedTier),
			ProviderID:       prov.ID,
			ProviderName:     prov.Name,
			Vendor:           prov.Vendor,
			UpstreamModel:    prov.Model,
			IsPaid:           prov.IsPaid,
			Stream:           true,
			Status:           http.StatusOK,
			LatencyMS:        latency,
			PromptTokens:     inTok,
			CompletionTokens: outTok,
			TotalTokens:      inTok + outTok,
			FailoverCount:    failoverCount,
			Attempts:         allAttempts,
		})
		return http.StatusOK, "", "", true
	}

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return http.StatusBadGateway, "", err.Error(), false
	}
	inTok, outTok := extractAnthropicUsage(respBytes, estInTok)
	latency := time.Since(start).Milliseconds()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBytes)

	_ = p.store.RecordSuccess(prov.ID, latency, inTok, outTok)
	allAttempts := append(append([]store.RouteAttempt(nil), prevAttempts...), store.RouteAttempt{
		ProviderID:   prov.ID,
		ProviderName: prov.Name,
		Model:        prov.Model,
		Tier:         prov.Tier,
		StatusCode:   http.StatusOK,
		LatencyMS:    latency,
		Outcome:      "ok",
	})
	p.emitLog(store.RequestLog{
		Client:           clientApp,
		Endpoint:         "/v1/messages",
		RequestedModel:   anthReq.Model,
		RequestedTier:    requestedTier,
		ResolvedTier:     resolvedTier,
		ActualTier:       resolvedTier,
		Downgraded:       isTierDowngraded(requestedTier, resolvedTier),
		ProviderID:       prov.ID,
		ProviderName:     prov.Name,
		Vendor:           prov.Vendor,
		UpstreamModel:    prov.Model,
		IsPaid:           prov.IsPaid,
		Stream:           false,
		Status:           http.StatusOK,
		LatencyMS:        latency,
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		TotalTokens:      inTok + outTok,
		FailoverCount:    failoverCount,
		Attempts:         allAttempts,
	})
	return http.StatusOK, "", "", true
}

func (p *Proxy) bridgeAnthropicToOpenAI(
	w http.ResponseWriter,
	ctx context.Context,
	prov *store.Provider,
	globalProxy string,
	anthReq AnthropicRequest,
	clientApp string,
	requestedTier string,
	resolvedTier string,
	estInTok int64,
	failoverCount int,
	prevAttempts []store.RouteAttempt,
) (status int, errBody string, errMsg string, handled bool) {
	oaiPayload := AnthropicToOpenAIRequest(anthReq, prov.Model)
	reqBytes, err := json.Marshal(oaiPayload)
	if err != nil {
		return http.StatusInternalServerError, "", err.Error(), false
	}

	endpoint := buildOpenAIEndpoint(prov.BaseURL)
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return 0, "", err.Error(), false
	}
	upReq.Header.Set("Content-Type", "application/json")
	if prov.APIKey != "" {
		upReq.Header.Set("Authorization", "Bearer "+prov.APIKey)
	}
	if strings.EqualFold(prov.Vendor, "openrouter") {
		upReq.Header.Set("HTTP-Referer", "http://127.0.0.1:8790")
		upReq.Header.Set("X-Title", "LLM Hub")
	}

	totalTimeout := 180 * time.Second
	if anthReq.Stream {
		totalTimeout = 0
	}
	client := HTTPClientForProvider(prov, globalProxy, totalTimeout)
	start := time.Now()
	resp, err := client.Do(upReq)
	if err != nil {
		return 0, "", err.Error(), false
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		bodyStr := strings.TrimSpace(string(b))
		return resp.StatusCode, bodyStr, fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateLog(bodyStr, 180)), false
	}

	w.Header().Set("X-LLM-Hub-Provider", prov.Name)
	w.Header().Set("X-LLM-Hub-Tier", resolvedTier)
	w.Header().Set("X-LLM-Hub-Model", prov.Model)
	w.Header().Set("X-LLM-Hub-Bridge", "anthropic->openai")

	if anthReq.Stream {
		inTok, outTok := StreamOpenAIToAnthropic(w, resp.Body, anthReq.Model, estInTok)
		latency := time.Since(start).Milliseconds()
		_ = p.store.RecordSuccess(prov.ID, latency, inTok, outTok)
		allAttempts := append(append([]store.RouteAttempt(nil), prevAttempts...), store.RouteAttempt{
			ProviderID:   prov.ID,
			ProviderName: prov.Name,
			Model:        prov.Model,
			Tier:         prov.Tier,
			StatusCode:   http.StatusOK,
			LatencyMS:    latency,
			Outcome:      "ok",
		})
		p.emitLog(store.RequestLog{
			Client:           clientApp,
			Endpoint:         "/v1/messages",
			RequestedModel:   anthReq.Model,
			RequestedTier:    requestedTier,
			ResolvedTier:     resolvedTier,
			ActualTier:       resolvedTier,
			Downgraded:       isTierDowngraded(requestedTier, resolvedTier),
			ProviderID:       prov.ID,
			ProviderName:     prov.Name,
			Vendor:           prov.Vendor,
			UpstreamModel:    prov.Model,
			IsPaid:           prov.IsPaid,
			Stream:           true,
			Status:           http.StatusOK,
			LatencyMS:        latency,
			PromptTokens:     inTok,
			CompletionTokens: outTok,
			TotalTokens:      inTok + outTok,
			FailoverCount:    failoverCount,
			Attempts:         allAttempts,
		})
		return http.StatusOK, "", "", true
	}

	oaiRespBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return http.StatusBadGateway, "", err.Error(), false
	}
	anthBytes, inTok, outTok, err := OpenAIToAnthropicResponse(oaiRespBytes, anthReq.Model)
	if err != nil {
		return http.StatusBadGateway, "", "failed to translate upstream response: " + err.Error(), false
	}
	if inTok == 0 {
		inTok = estInTok
	}
	latency := time.Since(start).Milliseconds()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(anthBytes)

	_ = p.store.RecordSuccess(prov.ID, latency, inTok, outTok)
	allAttempts := append(append([]store.RouteAttempt(nil), prevAttempts...), store.RouteAttempt{
		ProviderID:   prov.ID,
		ProviderName: prov.Name,
		Model:        prov.Model,
		Tier:         prov.Tier,
		StatusCode:   http.StatusOK,
		LatencyMS:    latency,
		Outcome:      "ok",
	})
	p.emitLog(store.RequestLog{
		Client:           clientApp,
		Endpoint:         "/v1/messages",
		RequestedModel:   anthReq.Model,
		RequestedTier:    requestedTier,
		ResolvedTier:     resolvedTier,
		ActualTier:       resolvedTier,
		Downgraded:       isTierDowngraded(requestedTier, resolvedTier),
		ProviderID:       prov.ID,
		ProviderName:     prov.Name,
		Vendor:           prov.Vendor,
		UpstreamModel:    prov.Model,
		IsPaid:           prov.IsPaid,
		Stream:           false,
		Status:           http.StatusOK,
		LatencyMS:        latency,
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		TotalTokens:      inTok + outTok,
		FailoverCount:    failoverCount,
		Attempts:         allAttempts,
	})
	return http.StatusOK, "", "", true
}

func buildOpenAIEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

func buildAnthropicEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/v1/messages") || strings.HasSuffix(b, "/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func copyAndSniffOpenAISSE(w http.ResponseWriter, body io.Reader) (inTok int64, outTok int64) {
	flusher, _ := w.(http.Flusher)
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var outText strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		_, _ = fmt.Fprintln(w, line)
		if flusher != nil && line == "" {
			flusher.Flush()
		}
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(payload), &chunk); err == nil {
			if chunk.Usage != nil {
				if chunk.Usage.PromptTokens > 0 {
					inTok = chunk.Usage.PromptTokens
				}
				if chunk.Usage.CompletionTokens > 0 {
					outTok = chunk.Usage.CompletionTokens
				}
			}
			for _, ch := range chunk.Choices {
				outText.WriteString(ch.Delta.Content)
				outText.WriteString(ch.Delta.ReasoningContent)
				for _, tc := range ch.Delta.ToolCalls {
					outText.WriteString(tc.Function.Name)
					outText.WriteString(tc.Function.Arguments)
				}
			}
		}
	}
	if flusher != nil {
		flusher.Flush()
	}
	if outTok == 0 && outText.Len() > 0 {
		outTok = EstimateTokens(outText.String())
	}
	return inTok, outTok
}

func copyAndSniffAnthropicSSE(w http.ResponseWriter, body io.Reader) (inTok int64, outTok int64) {
	flusher, _ := w.(http.Flusher)
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var outText strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		_, _ = fmt.Fprintln(w, line)
		if flusher != nil && line == "" {
			flusher.Flush()
		}
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		var evt struct {
			Message *struct {
				Usage *struct {
					InputTokens  int64 `json:"input_tokens"`
					OutputTokens int64 `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage *struct {
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
			Delta *struct {
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(payload), &evt); err == nil {
			if evt.Message != nil && evt.Message.Usage != nil {
				if evt.Message.Usage.InputTokens > 0 {
					inTok = evt.Message.Usage.InputTokens
				}
				if evt.Message.Usage.OutputTokens > 0 {
					outTok = evt.Message.Usage.OutputTokens
				}
			}
			if evt.Usage != nil && evt.Usage.OutputTokens > 0 {
				outTok = evt.Usage.OutputTokens
			}
			if evt.Delta != nil {
				outText.WriteString(evt.Delta.Text)
				outText.WriteString(evt.Delta.PartialJSON)
			}
		}
	}
	if flusher != nil {
		flusher.Flush()
	}
	if outTok == 0 && outText.Len() > 0 {
		outTok = EstimateTokens(outText.String())
	}
	return inTok, outTok
}

func extractOpenAIUsage(body []byte, fallbackIn int64) (inTok int64, outTok int64) {
	var resp struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &resp); err == nil {
		if resp.Usage != nil {
			inTok = resp.Usage.PromptTokens
			outTok = resp.Usage.CompletionTokens
		}
		if outTok == 0 && len(resp.Choices) > 0 {
			outTok = EstimateTokens(resp.Choices[0].Message.Content + resp.Choices[0].Message.ReasoningContent)
		}
	}
	if inTok == 0 {
		inTok = fallbackIn
	}
	return inTok, outTok
}

func extractAnthropicUsage(body []byte, fallbackIn int64) (inTok int64, outTok int64) {
	var resp struct {
		Usage *struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &resp); err == nil && resp.Usage != nil {
		inTok = resp.Usage.InputTokens
		outTok = resp.Usage.OutputTokens
	}
	if inTok == 0 {
		inTok = fallbackIn
	}
	if outTok == 0 {
		outTok = EstimateTokens(string(body)) / 2
	}
	return inTok, outTok
}

func writeExhaustedError(w http.ResponseWriter, err error, isAnthropic bool) {
	var ex *router.ExhaustedError
	resp := map[string]any{
		"message": err.Error(),
		"type":    "rate_limit_error",
		"code":    "quota_exhausted",
	}
	if errors.As(err, &ex) {
		if ex.StrictZeroCost {
			resp["code"] = "strict_zero_cost_exhausted"
		}
		if ex.EarliestResetAt != nil {
			resp["earliest_reset_at"] = ex.EarliestResetAt.Format(time.RFC3339)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	if isAnthropic {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":  "error",
			"error": resp,
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": resp,
	})
}

func writeOpenAIError(w http.ResponseWriter, code int, errType, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    errType,
		},
	})
}

func writeAnthropicError(w http.ResponseWriter, code int, errType, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":    errType,
			"message": msg,
		},
	})
}

func truncateLog(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
