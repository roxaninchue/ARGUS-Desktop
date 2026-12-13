package main

// The chat's and the background agents' requests fit the model's context window (internal/llm/fit.go). Each model
// call is fitted to the window of the model it goes to, so a long chat, or a turn whose tool results pile up, no
// longer runs into the provider's input limit; when a provider still says it's too long (a gateway group that failed
// over to a smaller model), the limit it names is learned and the call is fitted tighter and made again, twice at
// most. The chat's history is never changed; only what one request carries.

import (
	"context"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureFitScale is the share of the budget each attempt gets, in percent: the first, then after each overflow.
var pureFitScale = []int{100, 60, 35}

// fitRequest is msgs fitted for cfg's model at attempt shrink (0 = the first).
func fitRequest(cfg *config.Config, msgs []llm.Message, tools []llm.Tool, shrink int) []llm.Message {
	scale := pureFitScale[min(max(shrink, 0), len(pureFitScale)-1)]
	budget := llm.BudgetFor(llm.WindowFor(cfg, len(tools) > 0)) * scale / 100
	out, _ := llm.Fit(msgs, tools, budget) // cuts fall on user messages, so every call keeps its result
	return out
}

// completeFitted is one model call that fits the window, and on an overflow learns the limit and tries again tighter.
func completeFitted(ctx context.Context, cfg *config.Config, msgs []llm.Message, tools []llm.Tool) (*llm.Result, error) {
	var r *llm.Result
	var err error
	for try := range pureFitScale {
		r, err = llm.CompleteWith(ctx, cfg, fitRequest(cfg, msgs, tools, try), tools, llm.Opts{})
		if err == nil || !llm.TooLarge(err) || ctx.Err() != nil {
			return r, err
		}
		llm.Learn(cfg, llm.LimitFrom(err))
	}
	return r, err
}
