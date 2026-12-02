package llm

import (
	"context"
	"fmt"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// ProbeOne sends one request to exactly one model (no routing, no fallback, first key) and returns its reply.
// 0.31.0: the tool check when a model is added (toolcheck.go in the app) uses it to see how a model calls a tool.
// A model that refuses tools outright is remembered as such (CanUseTools turns false for it).
func ProbeOne(ctx context.Context, cfg *config.Config, provider, model string, msgs []Message, tools []Tool) (*Result, error) {
	p, ok := config.ProviderByID(provider)
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", provider)
	}
	key := ""
	if keys := cfg.AllKeys(provider); len(keys) > 0 {
		key = keys[0]
	}
	r, err := Chat(ctx, p, key, model, msgs, tools, func(string) {})
	if err != nil && NoToolSupport(err) {
		markNoTools(provider, model)
	}
	return r, err
}
