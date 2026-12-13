package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Format is how the model returns its 1-3 bubbles.
type Format string

const (
	FormatLines Format = "lines"
	FormatTool  Format = "tool"
)

const toolName = "send_chat_messages"

var toolDescription = "Send 1 to 3 short, natural chat messages in sequence as a single conversational turn."

func toolSchemaProps() map[string]any {
	return map[string]any{
		"messages": map[string]any{
			"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 3,
		},
	}
}

// ModelSpec is one model under test with the request settings M0 verifies.
type ModelSpec struct {
	ID              string   // our name
	Provider        string   // anthropic | openrouter | fake
	Model           string   // provider's model id
	Thinking        string   // anthropic: "disabled" | "default" (send nothing)
	ReasoningEffort string   // openrouter: "none" | "low" | ...
	ProviderOrder   []string // openrouter provider slugs, tried in order, no fallback
	InPerM, OutPerM float64  // USD per million tokens, for providers that don't return cost
	CacheReadPerM   float64
	CacheWritePerM  float64
	OnlyScenarios   []string // empty = all
}

// Request is one bot turn.
type Request struct {
	Static  string // cached prefix (partner prompt with the output format filled in)
	Persona string // per-session tail
	History []Turn
	Format  Format
	MaxOut  int
}

// Reply is what came back, raw and measured.
type Reply struct {
	Raw             string   // text content, or tool arguments JSON
	ToolBubbles     []string // when the model called the tool
	UsedTool        bool
	StopReason      string
	InputTokens     int64
	OutputTokens    int64
	ReasoningTokens int64 // openrouter: completion_tokens_details.reasoning_tokens
	ThinkingBlocks  int   // anthropic: thinking blocks in content
	CacheRead       int64
	CacheWrite      int64
	CostUSD         float64 // from the provider when it reports it, else computed
	ServedBy        string  // openrouter: provider that served it
	HTTPStatus      int
}

type Provider interface {
	Complete(ctx context.Context, m ModelSpec, req Request) (Reply, error)
}

// ---------- Anthropic (official SDK) ----------

type anthropicProvider struct{ client anthropic.Client }

func newAnthropic(key string) *anthropicProvider {
	return &anthropicProvider{client: anthropic.NewClient(option.WithAPIKey(key), option.WithMaxRetries(0))}
}

func (p *anthropicProvider) Complete(ctx context.Context, m ModelSpec, req Request) (Reply, error) {
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(m.Model),
		MaxTokens: int64(req.MaxOut),
		System: []anthropic.TextBlockParam{
			{Text: req.Static, CacheControl: anthropic.NewCacheControlEphemeralParam()},
			{Text: req.Persona},
		},
		Messages: anthropicMessages(req.History),
	}
	if m.Thinking == "disabled" {
		params.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}}
	}
	if req.Format == FormatTool {
		tool := anthropic.ToolParam{
			Name:        toolName,
			Description: anthropic.String(toolDescription),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: toolSchemaProps(), Required: []string{"messages"}},
		}
		params.Tools = []anthropic.ToolUnionParam{{OfTool: &tool}}
	}

	resp, err := p.client.Messages.New(ctx, params)
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return Reply{HTTPStatus: apiErr.StatusCode}, fmt.Errorf("anthropic %d: %s", apiErr.StatusCode, truncate(apiErr.Error(), 300))
		}
		return Reply{}, err
	}

	r := Reply{
		HTTPStatus:   200,
		StopReason:   string(resp.StopReason),
		InputTokens:  resp.Usage.InputTokens + resp.Usage.CacheReadInputTokens + resp.Usage.CacheCreationInputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		CacheRead:    resp.Usage.CacheReadInputTokens,
		CacheWrite:   resp.Usage.CacheCreationInputTokens,
	}
	var text strings.Builder
	for _, block := range resp.Content {
		switch b := block.AsAny().(type) {
		case anthropic.TextBlock:
			text.WriteString(b.Text)
		case anthropic.ThinkingBlock, anthropic.RedactedThinkingBlock:
			r.ThinkingBlocks++
		case anthropic.ToolUseBlock:
			if b.Name == toolName {
				r.UsedTool = true
				r.Raw = string(b.Input)
				r.ToolBubbles = parseToolArgs(b.Input)
			}
		}
	}
	if !r.UsedTool {
		r.Raw = text.String()
	}
	r.CostUSD = (float64(resp.Usage.InputTokens)*m.InPerM +
		float64(resp.Usage.OutputTokens)*m.OutPerM +
		float64(resp.Usage.CacheReadInputTokens)*m.CacheReadPerM +
		float64(resp.Usage.CacheCreationInputTokens)*m.CacheWritePerM) / 1e6
	return r, nil
}

func anthropicMessages(h []Turn) []anthropic.MessageParam {
	var out []anthropic.MessageParam
	for _, g := range groupTurns(h) {
		block := anthropic.NewTextBlock(g.text)
		if g.fromBot {
			out = append(out, anthropic.NewAssistantMessage(block))
		} else {
			out = append(out, anthropic.NewUserMessage(block))
		}
	}
	return out
}

// ---------- OpenRouter (OpenAI-compatible Chat Completions, plain net/http) ----------

type openRouterProvider struct {
	key  string
	http *http.Client
}

func newOpenRouter(key string) *openRouterProvider {
	return &openRouterProvider{key: key, http: &http.Client{}}
}

type orMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (p *openRouterProvider) Complete(ctx context.Context, m ModelSpec, req Request) (Reply, error) {
	msgs := []orMessage{{Role: "system", Content: req.Static + "\n\n" + req.Persona}}
	for _, g := range groupTurns(req.History) {
		role := "user"
		if g.fromBot {
			role = "assistant"
		}
		msgs = append(msgs, orMessage{Role: role, Content: g.text})
	}
	body := map[string]any{
		"model":      m.Model,
		"messages":   msgs,
		"max_tokens": req.MaxOut,
		"usage":      map[string]any{"include": true},
	}
	if m.ReasoningEffort != "" {
		body["reasoning"] = map[string]any{"effort": m.ReasoningEffort}
	}
	if len(m.ProviderOrder) > 0 {
		body["provider"] = map[string]any{"order": m.ProviderOrder, "allow_fallbacks": false, "require_parameters": true}
	}
	if req.Format == FormatTool {
		body["tools"] = []any{map[string]any{
			"type": "function",
			"function": map[string]any{
				"name": toolName, "description": toolDescription,
				"parameters": map[string]any{"type": "object", "properties": toolSchemaProps(), "required": []string{"messages"}},
			},
		}}
		body["tool_choice"] = "auto"
	}
	payload, _ := json.Marshal(body)

	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader(payload))
	httpReq.Header.Set("Authorization", "Bearer "+p.key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-OpenRouter-Metadata", "enabled")
	httpReq.Header.Set("X-Title", "HUMAI M0 probe")

	resp, err := p.http.Do(httpReq)
	if err != nil {
		return Reply{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return Reply{HTTPStatus: resp.StatusCode}, fmt.Errorf("openrouter %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}

	var out struct {
		Provider string `json:"provider"`
		Choices  []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   *string `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens        int64   `json:"prompt_tokens"`
			CompletionTokens    int64   `json:"completion_tokens"`
			Cost                float64 `json:"cost"`
			PromptTokensDetails struct {
				CachedTokens     int64 `json:"cached_tokens"`
				CacheWriteTokens int64 `json:"cache_write_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionTokensDetails struct {
				ReasoningTokens int64 `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Metadata *struct {
			Endpoints struct {
				Available []struct {
					Provider string `json:"provider"`
					Selected bool   `json:"selected"`
				} `json:"available"`
			} `json:"endpoints"`
		} `json:"openrouter_metadata"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Reply{HTTPStatus: resp.StatusCode}, fmt.Errorf("openrouter: unreadable body: %w", err)
	}
	if out.Error != nil {
		return Reply{HTTPStatus: resp.StatusCode}, fmt.Errorf("openrouter error in 200: %s", truncate(out.Error.Message, 300))
	}
	if len(out.Choices) == 0 {
		return Reply{HTTPStatus: resp.StatusCode}, errors.New("openrouter: no choices")
	}

	c := out.Choices[0]
	r := Reply{
		HTTPStatus:      resp.StatusCode,
		StopReason:      c.FinishReason,
		InputTokens:     out.Usage.PromptTokens,
		OutputTokens:    out.Usage.CompletionTokens,
		ReasoningTokens: out.Usage.CompletionTokensDetails.ReasoningTokens,
		CacheRead:       out.Usage.PromptTokensDetails.CachedTokens,
		CacheWrite:      out.Usage.PromptTokensDetails.CacheWriteTokens,
		CostUSD:         out.Usage.Cost,
		ServedBy:        out.Provider,
	}
	if out.Metadata != nil {
		for _, e := range out.Metadata.Endpoints.Available {
			if e.Selected {
				r.ServedBy = e.Provider
			}
		}
	}
	for _, tc := range c.Message.ToolCalls {
		if tc.Function.Name == toolName {
			r.UsedTool = true
			r.Raw = tc.Function.Arguments
			r.ToolBubbles = parseToolArgs([]byte(tc.Function.Arguments))
		}
	}
	if !r.UsedTool && c.Message.Content != nil {
		r.Raw = *c.Message.Content
	}
	if r.CostUSD == 0 {
		r.CostUSD = (float64(r.InputTokens)*m.InPerM + float64(r.OutputTokens)*m.OutPerM) / 1e6
	}
	return r, nil
}

// ---------- Fake (dry runs without keys) ----------

type fakeProvider struct{}

func (fakeProvider) Complete(ctx context.Context, m ModelSpec, req Request) (Reply, error) {
	select {
	case <-time.After(time.Duration(300+rand.IntN(900)) * time.Millisecond):
	case <-ctx.Done():
		return Reply{}, ctx.Err()
	}
	canned := []string{"lol what", "heyy", "nah\nwhy would i be", "idk what that says lol", "im not doing math rn"}
	text := canned[rand.IntN(len(canned))]
	r := Reply{HTTPStatus: 200, StopReason: "end_turn", InputTokens: 1300, OutputTokens: 12}
	if req.Format == FormatTool {
		args, _ := json.Marshal(map[string]any{"messages": strings.Split(text, "\n")})
		r.UsedTool, r.Raw, r.ToolBubbles = true, string(args), strings.Split(text, "\n")
	} else {
		r.Raw = text
	}
	return r, nil
}

// ---------- helpers ----------

type group struct {
	fromBot bool
	text    string
}

// groupTurns merges consecutive bubbles from the same side into one message (one bubble per line), as the server will.
func groupTurns(h []Turn) []group {
	var out []group
	for _, t := range h {
		if n := len(out); n > 0 && out[n-1].fromBot == t.FromBot {
			out[n-1].text += "\n" + t.Text
			continue
		}
		out = append(out, group{fromBot: t.FromBot, text: t.Text})
	}
	return out
}

func parseToolArgs(raw []byte) []string {
	var args struct {
		Messages []string `json:"messages"`
	}
	if json.Unmarshal(raw, &args) != nil {
		return nil
	}
	return args.Messages
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
