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
		return r.cloudComplete(ctx, ch, msgs, tools, o)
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

// PickBusyLine is the status a turn shows when the model the user picked couldn't answer and
// Auto took over.
const PickBusyLine = "The model you picked is busy, so another model is answering"

// RetryLine is the status before the last, patient round when every model was busy.
const RetryLine = "Every model was busy, trying again"

// LastRoundWait is the pause before that last round.
var LastRoundWait = 4 * time.Second

// MoveOn reports whether another model or a later try can fix a Cloud failure: busy, rate
// limited, a provider error, or the network. Sign-in, the waiting list, today's allowance, a
// refused request shape and Stop are final (Argus Mobile Failover.fixable).
func MoveOn(err error) bool {
	var ce *Error
	if !errors.As(err, &ce) {
		return false
	}
	return ce.Line == Busy || ce.Line == Unreachable
}

// cloudComplete is one model call through Argus Cloud (0.27.1, Mark 2026-11-30: "Argus Cloud is
// busy right now" ended a turn while the memory call, which goes Auto, got through). Mobile's
// rule: while any model is left, nobody sees a busy error.
//   - The user's pick is tried first. When it can't answer, it is held down (the picker hides it)
//     and the same call goes Auto, with a status line saying so.
//   - When Auto is busy too, one more round after LastRoundWait.
//   - Never after words are on screen: an answer is never restarted underneath itself.
func (r *Router) cloudComplete(ctx context.Context, ch Choice, msgs []llm.Message, tools []llm.Tool, o llm.Opts) (*llm.Result, error, bool) {
	started := false
	var onText func(string)
	if o.OnText != nil {
		onText = func(s string) {
			started = true
			o.OnText(s)
		}
	}
	status := func(s string) {
		if o.OnStatus != nil {
			o.OnStatus(s)
		}
	}
	again := func(err error) bool { return err != nil && ctx.Err() == nil && !started && MoveOn(err) }
	pref := ""
	cctx := ctx
	if ch.ModelPick != "" {
		var eff string
		if pref, eff = ResolveManualPick(ch.ModelPick, ch.ModelEffort, len(tools) > 0, hasNonPrivateImage(msgs)); pref != "" {
			cctx = WithManualPick(ctx, pref, eff)
		}
	}
	res, err := r.GW.Complete(cctx, msgs, tools, onText, false)
	if !again(err) {
		return res, err, true
	}
	if pref != "" {
		MarkModelFailed(pref)
		status(PickBusyLine)
		if res, err = r.GW.Complete(ctx, msgs, tools, onText, false); !again(err) {
			if err == nil && res != nil {
				res.Note = PickBusyLine + "."
			}
			return res, err, true
		}
	}
	status(RetryLine)
	t := time.NewTimer(LastRoundWait)
	select {
	case <-ctx.Done():
		t.Stop()
		return nil, ctx.Err(), true
	case <-t.C:
	}
	res, err = r.GW.Complete(ctx, msgs, tools, onText, false)
	return res, err, true
}
