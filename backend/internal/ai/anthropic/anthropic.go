// Package anthropic is the Claude adapter (D3: Anthropic direct, through the official Go SDK, Ithaca ADR-0018).
//
// Haiku 5.5 rules from ADR-0001 and plan §4.2: thinking is sent as disabled on every call (it is on by default
// and would eat the 120-token cap); no temperature, top_p, top_k or assistant prefill (Haiku 5.5 rejects them);
// cache_control on the static system block, the persona as a second block; stop_reason "refusal" is ErrRefused so
// the router fails over (Haiku 5.5 has no server-side fallback).
package anthropic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

// Provider calls the Messages API.
type Provider struct {
	client sdk.Client
}

// New returns a provider. baseURL is empty in production and points at an httptest server in tests. The SDK's own
// retries are off: the router decides about retrying (once, on another model).
func New(apiKey, baseURL string, httpClient *http.Client) *Provider {
	opts := []option.RequestOption{option.WithAPIKey(apiKey), option.WithMaxRetries(0)}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	if httpClient != nil {
		opts = append(opts, option.WithHTTPClient(httpClient))
	}
	return &Provider{client: sdk.NewClient(opts...)}
}

// Params builds the request. Exported for the golden test.
func Params(m ai.ModelSpec, req ai.Request) sdk.MessageNewParams {
	maxOut := req.MaxOut
	if maxOut <= 0 {
		maxOut = ai.DefaultMaxOut
	}
	p := sdk.MessageNewParams{
		Model:     sdk.Model(m.Model),
		MaxTokens: int64(maxOut),
		System:    []sdk.TextBlockParam{{Text: req.System.Static, CacheControl: sdk.NewCacheControlEphemeralParam()}},
		// Always disabled, whatever the spec says: ValidateModels already refuses anything else.
		Thinking: sdk.ThinkingConfigParamUnion{OfDisabled: &sdk.ThinkingConfigDisabledParam{}},
	}
	if strings.TrimSpace(req.System.Persona) != "" { // the API rejects an empty text block
		p.System = append(p.System, sdk.TextBlockParam{Text: req.System.Persona})
	}
	for _, t := range ai.Grouped(req.History) {
		block := sdk.NewTextBlock(t.Text)
		if t.Role == ai.Bot {
			p.Messages = append(p.Messages, sdk.NewAssistantMessage(block))
		} else {
			p.Messages = append(p.Messages, sdk.NewUserMessage(block))
		}
	}
	return p
}

// Complete sends one turn.
func (p *Provider) Complete(ctx context.Context, m ai.ModelSpec, req ai.Request) (ai.Reply, error) {
	resp, err := p.client.Messages.New(ctx, Params(m, req))
	if err != nil {
		return ai.Reply{}, mapError(err)
	}
	if resp.StopReason == sdk.StopReasonRefusal {
		return ai.Reply{}, fmt.Errorf("%w: %s", ai.ErrRefused, m.ID)
	}
	var text strings.Builder
	for _, block := range resp.Content {
		if b, ok := block.AsAny().(sdk.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	u := resp.Usage
	raw := text.String()
	reply := ai.Reply{
		Bubbles: ai.ParseLines(raw),
		Raw:     raw,
		Usage: ai.Usage{
			InputTokens:     u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens,
			OutputTokens:    u.OutputTokens,
			CacheReadTokens: u.CacheReadInputTokens,
			CacheWriteToks:  u.CacheCreationInputTokens,
			CostUSD: (float64(u.InputTokens)*m.InPerM + float64(u.OutputTokens)*m.OutPerM +
				float64(u.CacheReadInputTokens)*m.CacheReadPerM + float64(u.CacheCreationInputTokens)*m.CacheWritePerM) / 1e6,
		},
	}
	if len(reply.Bubbles) == 0 {
		return ai.Reply{}, fmt.Errorf("%w: %s returned no text (stop %s)", ai.ErrInvalidOutput, m.ID, resp.StopReason)
	}
	return reply, nil
}

// mapError turns SDK errors into the ai sentinels. The API's message is not included: it can quote our request.
func mapError(err error) error {
	var apiErr *sdk.Error
	if errors.As(err, &apiErr) {
		switch code := apiErr.StatusCode; {
		case code == http.StatusTooManyRequests || code == http.StatusRequestTimeout || code >= 500: // 529 = overloaded
			return fmt.Errorf("%w: anthropic %d", ai.ErrUnavailable, code)
		default:
			return fmt.Errorf("%w: anthropic %d", ai.ErrBadRequest, code)
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ai.ErrUnavailable, err)
	}
	return fmt.Errorf("%w: anthropic: network error", ai.ErrUnavailable)
}
