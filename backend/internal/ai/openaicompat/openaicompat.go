// Package openaicompat is the OpenRouter adapter: the OpenAI-compatible Chat Completions shape plus OpenRouter's
// provider routing and reasoning fields (D3; ADR-0001).
//
// Every request sends reasoning effort "none" (DeepSeek V4.1 Flash reasons at "high" by default), the provider
// order with data_collection "deny" (player text must not go to providers that train on it), and asks for usage so
// the real cost comes back. Plain net/http: OpenRouter has no official Go SDK.
package openaicompat

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

// DefaultBaseURL is OpenRouter's API.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// Provider calls /chat/completions.
type Provider struct {
	key, baseURL string
	http         *http.Client
}

// New returns a provider; baseURL empty means DefaultBaseURL.
func New(apiKey, baseURL string, httpClient *http.Client) *Provider {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Provider{key: apiKey, baseURL: baseURL, http: httpClient}
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type routing struct {
	Order          []string `json:"order,omitzero"`
	AllowFallbacks bool     `json:"allow_fallbacks"`
	DataCollection string   `json:"data_collection,omitzero"`
	ZDR            bool     `json:"zdr,omitzero"`
}

type reasoning struct {
	Effort string `json:"effort"`
}

// Body is the request body. Exported for the golden test.
type Body struct {
	Model     string    `json:"model"`
	Messages  []message `json:"messages"`
	MaxTokens int       `json:"max_tokens"`
	Reasoning reasoning `json:"reasoning"`
	Provider  *routing  `json:"provider,omitzero"`
	Usage     struct {
		Include bool `json:"include"`
	} `json:"usage"`
	User string `json:"user,omitzero"` // the room id: OpenRouter's sticky routing keeps one room on one cache
}

// BuildBody builds the request body for one turn.
func BuildBody(m ai.ModelSpec, req ai.Request) Body {
	maxOut := req.MaxOut
	if maxOut <= 0 {
		maxOut = ai.DefaultMaxOut
	}
	b := Body{
		Model: m.Model,
		// One system message: the static part first, byte-identical, so the provider's prefix cache applies.
		Messages:  []message{{Role: "system", Content: strings.TrimRight(req.System.Static+"\n\n"+req.System.Persona, "\n")}},
		MaxTokens: maxOut,
		Reasoning: reasoning{Effort: "none"}, // always: ValidateModels refuses anything else
		User:      req.Session,
	}
	b.Usage.Include = true
	if len(m.ProviderOrder) > 0 || m.DataCollection != "" || m.ZDR {
		b.Provider = &routing{Order: m.ProviderOrder, AllowFallbacks: m.AllowFallbacks, DataCollection: m.DataCollection,
			ZDR: m.ZDR}
	}
	for _, t := range ai.Grouped(req.History) {
		role := "user"
		if t.Role == ai.Bot {
			role = "assistant"
		}
		b.Messages = append(b.Messages, message{Role: role, Content: t.Text})
	}
	return b
}

type response struct {
	Provider string `json:"provider"`
	Choices  []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content *string `json:"content"`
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
		Code int `json:"code"`
	} `json:"error"`
}

// Complete sends one turn.
func (p *Provider) Complete(ctx context.Context, m ai.ModelSpec, req ai.Request) (ai.Reply, error) {
	payload, err := json.Marshal(BuildBody(m, req))
	if err != nil {
		return ai.Reply{}, fmt.Errorf("%w: encode: %w", ai.ErrBadRequest, err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return ai.Reply{}, fmt.Errorf("%w: %w", ai.ErrBadRequest, err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Title", "HUMAI")

	resp, err := p.http.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return ai.Reply{}, fmt.Errorf("%w: %w", ai.ErrUnavailable, err)
		}
		return ai.Reply{}, fmt.Errorf("%w: openrouter: network error", ai.ErrUnavailable)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ai.Reply{}, fmt.Errorf("%w: openrouter: reading body: %w", ai.ErrUnavailable, err)
	}
	if err := statusError(resp.StatusCode); err != nil {
		return ai.Reply{}, err
	}
	var out response
	if err := json.Unmarshal(raw, &out); err != nil {
		return ai.Reply{}, fmt.Errorf("%w: openrouter: unreadable body", ai.ErrInvalidOutput)
	}
	if out.Error != nil { // OpenRouter can report an upstream failure inside a 200
		if err := statusError(out.Error.Code); err != nil {
			return ai.Reply{}, err
		}
		return ai.Reply{}, fmt.Errorf("%w: openrouter error in a 200", ai.ErrUnavailable)
	}
	if len(out.Choices) == 0 || out.Choices[0].Message.Content == nil {
		return ai.Reply{}, fmt.Errorf("%w: openrouter: no content", ai.ErrInvalidOutput)
	}
	text := *out.Choices[0].Message.Content
	reply := ai.Reply{
		Bubbles:  ai.ParseLines(text),
		Raw:      text,
		ServedBy: out.Provider,
		Usage: ai.Usage{
			InputTokens:     out.Usage.PromptTokens,
			OutputTokens:    out.Usage.CompletionTokens,
			CacheReadTokens: out.Usage.PromptTokensDetails.CachedTokens,
			CacheWriteToks:  out.Usage.PromptTokensDetails.CacheWriteTokens,
			ReasoningTokens: out.Usage.CompletionTokensDetails.ReasoningTokens,
			CostUSD:         out.Usage.Cost,
		},
	}
	if reply.Usage.CostUSD == 0 {
		reply.Usage.CostUSD = (float64(reply.Usage.InputTokens)*m.InPerM + float64(reply.Usage.OutputTokens)*m.OutPerM) / 1e6
	}
	if len(reply.Bubbles) == 0 {
		return ai.Reply{}, fmt.Errorf("%w: %s returned no text", ai.ErrInvalidOutput, m.ID)
	}
	return reply, nil
}

func statusError(code int) error {
	switch {
	case code == 0 || (code >= 200 && code < 300):
		return nil
	case code == http.StatusTooManyRequests || code >= 500 || code == http.StatusRequestTimeout:
		return fmt.Errorf("%w: openrouter %d", ai.ErrUnavailable, code)
	case code == http.StatusPaymentRequired:
		return fmt.Errorf("%w: openrouter 402 (credits)", ai.ErrUnavailable)
	default:
		return fmt.Errorf("%w: openrouter %d", ai.ErrBadRequest, code)
	}
}
