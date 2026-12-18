package proxy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// AnthropicRequest represents an inbound /v1/messages request body.
type AnthropicRequest struct {
	Model         string           `json:"model"`
	System        json.RawMessage  `json:"system,omitempty"`
	Messages      []map[string]any `json:"messages"`
	MaxTokens     int              `json:"max_tokens,omitempty"`
	Temperature   *float64         `json:"temperature,omitempty"`
	TopP          *float64         `json:"top_p,omitempty"`
	StopSequences []string         `json:"stop_sequences,omitempty"`
	Stream        bool             `json:"stream,omitempty"`
	Tools         []map[string]any `json:"tools,omitempty"`
	ToolChoice    json.RawMessage  `json:"tool_choice,omitempty"`
}

// AnthropicToOpenAIRequest converts an Anthropic Messages request into an OpenAI Chat Completions payload.
func AnthropicToOpenAIRequest(req AnthropicRequest, upstreamModel string) map[string]any {
	out := map[string]any{
		"model":  upstreamModel,
		"stream": req.Stream,
	}
	if req.MaxTokens > 0 {
		out["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		out["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		out["top_p"] = *req.TopP
	}
	if len(req.StopSequences) > 0 {
		out["stop"] = req.StopSequences
	}

	var messages []map[string]any

	// Convert system prompt (string or array of {type:"text", text:"..."})
	if len(req.System) > 0 && string(req.System) != "null" {
		var sysStr string
		if err := json.Unmarshal(req.System, &sysStr); err == nil {
			if strings.TrimSpace(sysStr) != "" {
				messages = append(messages, map[string]any{"role": "system", "content": sysStr})
			}
		} else {
			var blocks []map[string]any
			if err := json.Unmarshal(req.System, &blocks); err == nil {
				var parts []string
				for _, b := range blocks {
					if txt, ok := b["text"].(string); ok && txt != "" {
						parts = append(parts, txt)
					}
				}
				if len(parts) > 0 {
					messages = append(messages, map[string]any{"role": "system", "content": strings.Join(parts, "\n")})
				}
			}
		}
	}

	// Convert messages
	for _, msg := range req.Messages {
		role, _ := msg["role"].(string)
		content := msg["content"]

		switch c := content.(type) {
		case string:
			messages = append(messages, map[string]any{"role": role, "content": c})
		case []any:
			var textParts []string
			var toolCalls []map[string]any
			var toolResults []map[string]any

			for _, item := range c {
				blk, ok := item.(map[string]any)
				if !ok {
					continue
				}
				btype, _ := blk["type"].(string)
				switch btype {
				case "text":
					if t, ok := blk["text"].(string); ok {
						textParts = append(textParts, t)
					}
				case "tool_use":
					id, _ := blk["id"].(string)
					name, _ := blk["name"].(string)
					argsBytes, _ := json.Marshal(blk["input"])
					if len(argsBytes) == 0 || string(argsBytes) == "null" {
						argsBytes = []byte("{}")
					}
					toolCalls = append(toolCalls, map[string]any{
						"id":   id,
						"type": "function",
						"function": map[string]any{
							"name":      name,
							"arguments": string(argsBytes),
						},
					})
				case "tool_result":
					toolUseID, _ := blk["tool_use_id"].(string)
					resContent := extractAnthropicToolResultContent(blk["content"])
					toolResults = append(toolResults, map[string]any{
						"role":         "tool",
						"tool_call_id": toolUseID,
						"content":      resContent,
					})
				}
			}

			if role == "assistant" {
				m := map[string]any{"role": "assistant"}
				if len(textParts) > 0 {
					m["content"] = strings.Join(textParts, "\n")
				} else if len(toolCalls) > 0 {
					m["content"] = nil
				} else {
					m["content"] = ""
				}
				if len(toolCalls) > 0 {
					m["tool_calls"] = toolCalls
				}
				messages = append(messages, m)
			} else {
				// User message may contain tool_result blocks and/or text blocks.
				for _, tr := range toolResults {
					messages = append(messages, tr)
				}
				if len(textParts) > 0 || len(toolResults) == 0 {
					messages = append(messages, map[string]any{
						"role":    role,
						"content": strings.Join(textParts, "\n"),
					})
				}
			}
		default:
			messages = append(messages, map[string]any{"role": role, "content": fmt.Sprintf("%v", c)})
		}
	}
	out["messages"] = messages

	// Convert tools
	if len(req.Tools) > 0 {
		var oaiTools []map[string]any
		for _, t := range req.Tools {
			name, _ := t["name"].(string)
			if name == "" {
				continue
			}
			desc, _ := t["description"].(string)
			params := t["input_schema"]
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			oaiTools = append(oaiTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        name,
					"description": desc,
					"parameters":  params,
				},
			})
		}
		if len(oaiTools) > 0 {
			out["tools"] = oaiTools
		}
	}

	// Convert tool_choice
	if len(req.ToolChoice) > 0 && string(req.ToolChoice) != "null" {
		var tc map[string]any
		if err := json.Unmarshal(req.ToolChoice, &tc); err == nil {
			switch tc["type"] {
			case "auto":
				out["tool_choice"] = "auto"
			case "any":
				out["tool_choice"] = "required"
			case "none":
				out["tool_choice"] = "none"
			case "tool":
				if name, ok := tc["name"].(string); ok && name != "" {
					out["tool_choice"] = map[string]any{
						"type":     "function",
						"function": map[string]any{"name": name},
					}
				}
			}
		}
	}

	return out
}

func extractAnthropicToolResultContent(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					parts = append(parts, txt)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

// OpenAIToAnthropicResponse converts a non-streaming OpenAI response JSON into Anthropic Messages JSON.
func OpenAIToAnthropicResponse(oaiBody []byte, requestedModel string) ([]byte, int64, int64, error) {
	var resp struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role             string `json:"role"`
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(oaiBody, &resp); err != nil {
		return nil, 0, 0, err
	}

	content := make([]map[string]any, 0, 2)
	stopReason := "end_turn"
	var textForEst strings.Builder

	if len(resp.Choices) > 0 {
		ch := resp.Choices[0]
		if ch.Message.ReasoningContent != "" {
			content = append(content, map[string]any{
				"type":     "thinking",
				"thinking": ch.Message.ReasoningContent,
			})
			textForEst.WriteString(ch.Message.ReasoningContent)
		}
		if ch.Message.Content != "" {
			content = append(content, map[string]any{
				"type": "text",
				"text": ch.Message.Content,
			})
			textForEst.WriteString(ch.Message.Content)
		}
		for idx, tc := range ch.Message.ToolCalls {
			id := tc.ID
			if id == "" {
				id = fmt.Sprintf("toolu_%d", idx)
			}
			var inputObj any = map[string]any{}
			if strings.TrimSpace(tc.Function.Arguments) != "" {
				var parsed any
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &parsed); err == nil {
					inputObj = parsed
				}
			}
			content = append(content, map[string]any{
				"type":  "tool_use",
				"id":    id,
				"name":  tc.Function.Name,
				"input": inputObj,
			})
			textForEst.WriteString(tc.Function.Name)
			textForEst.WriteString(tc.Function.Arguments)
		}
		switch ch.FinishReason {
		case "tool_calls":
			stopReason = "tool_use"
		case "length":
			stopReason = "max_tokens"
		default:
			if len(ch.Message.ToolCalls) > 0 {
				stopReason = "tool_use"
			}
		}
	}
	if len(content) == 0 {
		content = append(content, map[string]any{"type": "text", "text": ""})
	}

	msgID := resp.ID
	if msgID == "" {
		msgID = "msg_llmhub"
	}
	modelName := requestedModel
	if modelName == "" {
		modelName = resp.Model
	}

	inTok := resp.Usage.PromptTokens
	outTok := resp.Usage.CompletionTokens
	if outTok == 0 && textForEst.Len() > 0 {
		outTok = EstimateTokens(textForEst.String())
	}

	anthResp := map[string]any{
		"id":            msgID,
		"type":          "message",
		"role":          "assistant",
		"model":         modelName,
		"content":       content,
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage": map[string]any{
			"input_tokens":  inTok,
			"output_tokens": outTok,
		},
	}
	b, err := json.Marshal(anthResp)
	return b, inTok, outTok, err
}

// StreamOpenAIToAnthropic translates an OpenAI SSE stream into Anthropic Messages SSE events.
func StreamOpenAIToAnthropic(w http.ResponseWriter, body io.Reader, requestedModel string, estInputTokens int64) (inTokens int64, outTokens int64) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	writeEvt := func(event string, payload any) {
		b, _ := json.Marshal(payload)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(b))
		if flusher != nil {
			flusher.Flush()
		}
	}

	writeEvt("message_start", map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id":            "msg_llmhub_stream",
			"type":          "message",
			"role":          "assistant",
			"model":         requestedModel,
			"content":       []any{},
			"stop_reason":   nil,
			"stop_sequence": nil,
			"usage": map[string]any{
				"input_tokens":  estInputTokens,
				"output_tokens": 0,
			},
		},
	})

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	textStarted := false
	textBlockIdx := -1
	nextBlockIdx := 0
	stopReason := "end_turn"
	var outBuf strings.Builder

	type toolBlockState struct {
		anthropicIdx int
		id           string
		name         string
		started      bool
	}
	toolBlocks := map[int]*toolBlockState{}

	closeOpenText := func() {
		if textStarted {
			writeEvt("content_block_stop", map[string]any{"type": "content_block_stop", "index": textBlockIdx})
			textStarted = false
		}
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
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
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			if chunk.Usage.PromptTokens > 0 {
				inTokens = chunk.Usage.PromptTokens
			}
			if chunk.Usage.CompletionTokens > 0 {
				outTokens = chunk.Usage.CompletionTokens
			}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		ch := chunk.Choices[0]
		if ch.Delta.Content != "" {
			if !textStarted {
				textBlockIdx = nextBlockIdx
				nextBlockIdx++
				textStarted = true
				writeEvt("content_block_start", map[string]any{
					"type":          "content_block_start",
					"index":         textBlockIdx,
					"content_block": map[string]any{"type": "text", "text": ""},
				})
			}
			outBuf.WriteString(ch.Delta.Content)
			writeEvt("content_block_delta", map[string]any{
				"type":  "content_block_delta",
				"index": textBlockIdx,
				"delta": map[string]any{"type": "text_delta", "text": ch.Delta.Content},
			})
		}
		for _, tc := range ch.Delta.ToolCalls {
			closeOpenText()
			tb, ok := toolBlocks[tc.Index]
			if !ok {
				tb = &toolBlockState{
					anthropicIdx: nextBlockIdx,
					id:           tc.ID,
					name:         tc.Function.Name,
				}
				nextBlockIdx++
				toolBlocks[tc.Index] = tb
			}
			if tc.ID != "" {
				tb.id = tc.ID
			}
			if tc.Function.Name != "" {
				tb.name = tc.Function.Name
			}
			if !tb.started && tb.name != "" {
				if tb.id == "" {
					tb.id = fmt.Sprintf("toolu_%d", tc.Index)
				}
				tb.started = true
				writeEvt("content_block_start", map[string]any{
					"type":  "content_block_start",
					"index": tb.anthropicIdx,
					"content_block": map[string]any{
						"type":  "tool_use",
						"id":    tb.id,
						"name":  tb.name,
						"input": map[string]any{},
					},
				})
			}
			if tc.Function.Arguments != "" && tb.started {
				outBuf.WriteString(tc.Function.Arguments)
				writeEvt("content_block_delta", map[string]any{
					"type":  "content_block_delta",
					"index": tb.anthropicIdx,
					"delta": map[string]any{
						"type":         "input_json_delta",
						"partial_json": tc.Function.Arguments,
					},
				})
			}
		}
		if ch.FinishReason != "" {
			switch ch.FinishReason {
			case "tool_calls":
				stopReason = "tool_use"
			case "length":
				stopReason = "max_tokens"
			}
		}
	}

	closeOpenText()
	for _, tb := range toolBlocks {
		if tb.started {
			writeEvt("content_block_stop", map[string]any{"type": "content_block_stop", "index": tb.anthropicIdx})
		}
	}

	if inTokens == 0 {
		inTokens = estInputTokens
	}
	if outTokens == 0 && outBuf.Len() > 0 {
		outTokens = EstimateTokens(outBuf.String())
	}

	writeEvt("message_delta", map[string]any{
		"type": "message_delta",
		"delta": map[string]any{
			"stop_reason":   stopReason,
			"stop_sequence": nil,
		},
		"usage": map[string]any{
			"output_tokens": outTokens,
		},
	})
	writeEvt("message_stop", map[string]any{"type": "message_stop"})
	return inTokens, outTokens
}
