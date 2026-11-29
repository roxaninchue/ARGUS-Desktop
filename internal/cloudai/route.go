package cloudai

// Router is the desktop's llm.Backend: each request goes to Argus Cloud or to the user's
// Custom models, by the saved Choice.
//
//   - Argus Cloud: the gateway (client.go). No provider keys involved.
//   - Custom: the classic provider router over the user's providers and keys (config.json
//     + keystore). A per-task pin (chat / code / vision) answers with exactly that model.
//     When Custom fails Argus says so plainly; it only asks Argus Cloud instead when the
//     user switched "Use Argus Cloud as a backup" on, and then it says that too.

import (
	"context"
	"errors"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Router routes requests between Argus Cloud and Custom.
type Router struct {
	mu     sync.RWMutex
	choice *Choice
	GW     *Gateway
	// Direct runs the classic router (llm.CompleteDirect); tests may replace it.
	Direct func(ctx context.Context, cfg *config.Config, msgs []llm.Message, tools []llm.Tool, o llm.Opts) (*llm.Result, error)
	// QuickDirect runs the classic quick call (llm.QuickDirect); tests may replace it.
	QuickDirect func(ctx context.Context, cfg *config.Config, msgs []llm.Message, timeout time.Duration) (string, error)
}

// NewRouter routes by choice through gw.
func NewRouter(choice *Choice, gw *Gateway) *Router {
	return &Router{choice: choice, GW: gw, Direct: llm.CompleteDirect, QuickDirect: llm.QuickDirect}
}

// Choice is a copy of the current choice.
func (r *Router) Choice() Choice {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c := *r.choice
	c.Overrides = map[string]Pick{}
	for k, v := range r.choice.Overrides {
		c.Overrides[k] = v
	}
	c.ModelRecent = append([]string(nil), r.choice.ModelRecent...)
	return c
}

// Update changes the choice under the lock and saves it.
func (r *Router) Update(f func(c *Choice)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(r.choice)
	return r.choice.Save()
}

// CustomTask is which pin a Custom request uses: vision (an image the model must see),
// code (code in the last user message), else chat. Tools don't change it.
func CustomTask(msgs []llm.Message) string {
	for _, m := range msgs {
		for _, a := range m.Attach {
			if a.Kind == "image" && !a.Private {
				return "vision"
			}
		}
	}
	if codeCue.MatchString(lastUserText(msgs)) {
		return "code"
	}
	return "chat"
}

// Pinned is cfg narrowed to one model with no fallback, for a per-task pin.
func Pinned(cfg *config.Config, p Pick) *config.Config {
	c := *cfg
	c.Default = &config.Entry{Provider: p.Provider, Model: p.Model}
	c.NoFallback = true
	return &c
}

// CustomFailed is a Custom failure, said plainly. It wraps the router's error so the
// chat's Details still list every model that failed.
type CustomFailed struct {
	Line string
	Err  error
}

func (e *CustomFailed) Error() string { return e.Line }

// PlainLine is the line the chat shows (llm.Plainer).
func (e *CustomFailed) PlainLine() string { return e.Line }
func (e *CustomFailed) Unwrap() error     { return e.Err }

// customLine is the plain line for a Custom failure.
func customLine(err error, fallbackOn bool) string {
	var re *llm.RouteError
	if errors.As(err, &re) && (re.NoModels || re.NoTools) {
		return re.Error() // already says what to set up
	}
	line := "Your custom model couldn't answer: " + strings.TrimSuffix(llm.Plain(err), ".") + "."
	if !fallbackOn {
		line += " " + brand.NAME + " Cloud wasn't asked, because using it as a backup is off (Settings › Models)."
	}
	return line
}

// Complete implements llm.Backend.
func (r *Router) Complete(ctx context.Context, cfg *config.Config, msgs []llm.Message, tools []llm.Tool, o llm.Opts) (*llm.Result, error, bool) {
	ch := r.Choice()
	if ch.Cloud() {
		cctx := ctx
		if ch.ModelPick != "" {
			if pref, eff := ResolveManualPick(ch.ModelPick, ch.ModelEffort, len(tools) > 0, hasNonPrivateImage(msgs)); pref != "" {
				cctx = WithManualPick(ctx, pref, eff)
			}
		}
		res, err := r.GW.Complete(cctx, msgs, tools, o.OnText, false)
		return res, err, true
	}
	use := cfg
	if p, ok := ch.OverrideFor(CustomTask(msgs)); ok {
		use = Pinned(cfg, p)
	}
	started := false
	o2 := o
	o2.OnText = func(s string) {
		started = true
		if o.OnText != nil {
			o.OnText(s)
		}
	}
	res, err := r.Direct(ctx, use, msgs, tools, o2)
	if err == nil || ctx.Err() != nil {
		return res, err, true
	}
	if !ch.FallbackToCloud || started {
		return nil, &CustomFailed{Line: customLine(err, ch.FallbackToCloud), Err: err}, true
	}
	if o.OnStatus != nil {
		o.OnStatus("Your custom model couldn't answer, so " + brand.NAME + " Cloud is answering")
	}
	cres, cerr := r.GW.Complete(ctx, msgs, tools, o.OnText, false)
	if cerr != nil {
		line := cerr.Error()
		var ce *Error
		if errors.As(cerr, &ce) {
			line = ce.Line
		}
		return nil, &CustomFailed{Line: "Your custom model couldn't answer (" + strings.TrimSuffix(llm.Plain(err), ".") + "), and neither could " + brand.NAME + " Cloud: " + line, Err: err}, true
	}
	cres.Note = "Your custom model couldn't answer, so " + brand.NAME + " Cloud did."
	return cres, nil, true
}

// Quick implements llm.Backend (titles, learning, summaries).
func (r *Router) Quick(ctx context.Context, cfg *config.Config, msgs []llm.Message, timeout time.Duration) (string, error, bool) {
	ch := r.Choice()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if ch.Cloud() {
		res, err := r.GW.Complete(ctx, msgs, nil, nil, true)
		if err != nil {
			return "", err, true
		}
		return res.Text, nil, true
	}
	if p, ok := ch.OverrideFor("chat"); ok {
		res, err := r.Direct(ctx, Pinned(cfg, p), msgs, nil, llm.Opts{})
		if err == nil {
			return res.Text, nil, true
		}
		return r.quickFallback(ctx, ch, msgs, err)
	}
	t, err := r.QuickDirect(ctx, cfg, msgs, timeout)
	if err == nil {
		return t, nil, true
	}
	return r.quickFallback(ctx, ch, msgs, err)
}

func (r *Router) quickFallback(ctx context.Context, ch Choice, msgs []llm.Message, err error) (string, error, bool) {
	if !ch.FallbackToCloud || ctx.Err() != nil {
		return "", &CustomFailed{Line: customLine(err, ch.FallbackToCloud), Err: err}, true
	}
	res, cerr := r.GW.Complete(ctx, msgs, nil, nil, true)
	if cerr != nil {
		return "", &CustomFailed{Line: customLine(err, true), Err: err}, true
	}
	return res.Text, nil, true
}

// CompleteVision implements llm.VisionBackend for screen.Describe:
//   - Argus Cloud mode routes through the gateway (honoring any vision-capable manual pick).
//   - Custom mode with a pinned "vision" override uses that model (falling back to Cloud if enabled).
//   - Custom mode without a "vision" override returns handled=false so screen.Describe uses VisionTargets(cfg).
func (r *Router) CompleteVision(ctx context.Context, cfg *config.Config, msgs []llm.Message) (*llm.Result, error, bool) {
	ch := r.Choice()
	if ch.Cloud() {
		res, err := r.GW.Complete(visionPickCtx(ctx, ch), msgs, nil, nil, false)
		return res, err, true
	}
	p, ok := ch.OverrideFor("vision")
	if !ok {
		return nil, nil, false
	}
	res, err := r.Direct(ctx, Pinned(cfg, p), msgs, nil, llm.Opts{})
	if err == nil || ctx.Err() != nil {
		return res, err, true
	}
	if !ch.FallbackToCloud {
		return nil, &CustomFailed{Line: customLine(err, ch.FallbackToCloud), Err: err}, true
	}
	cres, cerr := r.GW.Complete(ctx, msgs, nil, nil, false)
	if cerr != nil {
		return nil, &CustomFailed{Line: customLine(err, true), Err: err}, true
	}
	return cres, nil, true
}

// visionPickCtx keeps the user's Cloud model pick for a vision request only when the live list
// says that model can see. Any other pick (a text-only model, or no live list yet) is left out,
// so the gateway's vision route answers: seeing must never depend on the chat model (0.24.3).
func visionPickCtx(ctx context.Context, ch Choice) context.Context {
	if ch.ModelPick == "" {
		return ctx
	}
	if list, _ := CachedLiveModels(); len(list) == 0 {
		return ctx
	}
	if pref, eff := ResolveManualPick(ch.ModelPick, ch.ModelEffort, false, true); pref != "" {
		return WithManualPick(ctx, pref, eff)
	}
	return ctx
}

// CloudVision implements llm.CloudVisionBackend: Argus Cloud as the last way to look at an image
// when Custom models couldn't. Not handled when Cloud already answered this request (tried),
// when the user switched Cloud off as a backup, or when nobody is signed in.
func (r *Router) CloudVision(ctx context.Context, msgs []llm.Message, tried bool) (*llm.Result, error, bool) {
	ch := r.Choice()
	if tried || ch.Cloud() || !ch.FallbackToCloud || r.GW == nil {
		return nil, nil, false
	}
	if r.GW.Token == nil || strings.TrimSpace(r.GW.Token()) == "" {
		return nil, nil, false
	}
	res, err := r.GW.Complete(ctx, msgs, nil, nil, false)
	return res, err, true
}
