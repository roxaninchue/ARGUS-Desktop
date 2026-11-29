package screen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/ocr"
)

// Vision-capable fallbacks for providers whose default model can't see.
var visionFallback = map[string]string{
	"groq":    "meta-llama/llama-4-scout-17b-16e-instruct",
	"mistral": "mistral-small-latest",
	"gemini":  "gemini-2.5-flash",
}

type visionTarget struct{ provider, model string }

// VisionTargets lists the models from the user's route that can look at an image.
func VisionTargets(cfg *config.Config) []visionTarget {
	var out []visionTarget
	seen := map[string]bool{}
	add := func(p, m string) {
		k := p + "|" + m
		if m == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, visionTarget{p, m})
	}
	ts := llm.Targets(cfg, false)
	for _, t := range ts {
		if llm.Info(t.Provider, t.Model).Vision {
			add(t.Provider, t.Model)
		}
	}
	for _, t := range ts {
		if m, ok := visionFallback[t.Provider]; ok {
			add(t.Provider, m)
		}
	}
	// 0.24.3: the chosen model may not see (or the route is pinned to one model). Every other
	// provider the user has a key for can still look: its known vision model.
	for _, p := range config.All() {
		if p.BaseURL == "" || p.ID == config.KeylessID || p.ID == "ollama" || p.ID == config.Custom || cfg.Key(p.ID) == "" {
			continue
		}
		if m, ok := visionFallback[p.ID]; ok {
			add(p.ID, m)
			continue
		}
		for _, mi := range llm.Catalog[p.ID] {
			if mi.Vision {
				add(p.ID, mi.ID)
				break
			}
		}
	}
	return out
}

var vclient = &http.Client{Timeout: 60 * time.Second}

// Describe sends the screenshot and the question to the first vision model that answers.
// With Private vision on, the screenshot never leaves the computer: it is read here
// (OCR, size, colours) and only that text comes back.
func Describe(ctx context.Context, cfg *config.Config, jpeg []byte, question string) (string, string, error) {
	if cfg.PrivateVision {
		f, err := os.CreateTemp("", "argus-look-*.jpg")
		if err != nil {
			return "", "", err
		}
		name := f.Name()
		defer os.Remove(name)
		_, werr := f.Write(jpeg)
		f.Close()
		if werr != nil {
			return "", "", werr
		}
		return "Private vision is on, so the screenshot was read on this computer and not sent anywhere. It gives text and colours only; for layout or pictures, the window's text from read_screen helps most.\n" + ocr.Describe(ctx, name), "this computer (Private vision)", nil
	}
	prompt := "You are looking at a screenshot of the user's screen (downscaled). " + question +
		"\nDescribe only what is relevant: exact visible text that matters (errors, values, labels), where things are, and what state the UI is in. Be concise. Never repeat anything that looks like a password, key or card number."
	// 0.24.3: seeing never depends on the chat model. A model that can't see (or a pick that isn't
	// live) never blocks it: Argus Cloud (or the Custom vision pin) answers first, then any model
	// with a key that can see, then Argus Cloud as the backup for Custom. Only when all of them
	// fail does Describe fail, and then it says what each one said.
	var errs []string
	msgs, cleanup := visionMsgs(jpeg, prompt)
	defer cleanup()
	cloudTried := false
	if msgs != nil {
		res, err, handled := llm.CompleteVision(ctx, cfg, msgs)
		if handled {
			cloudTried = true
			if ans, model, ok := visionAnswer(res, err); ok {
				return ans, model, nil
			}
			errs = append(errs, visionErr("your vision model", res, err))
		}
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	targets := VisionTargets(cfg)
	if ans, model, lerrs := describeLocal(ctx, cfg, targets, jpeg, prompt); model != "" {
		return ans, model, nil
	} else {
		errs = append(errs, lerrs...)
	}
	if msgs != nil && ctx.Err() == nil {
		if res, err, handled := llm.CloudVision(ctx, msgs, cloudTried); handled {
			if ans, model, ok := visionAnswer(res, err); ok {
				return ans, model, nil
			}
			errs = append(errs, visionErr("Argus Cloud", res, err))
		}
	}
	if len(errs) == 0 {
		return "", "", errors.New("no model that can look at images is set up. Sign in to your Argus account (Argus Cloud can see) or add a free Google Gemini key in Settings › Providers")
	}
	return "", "", errors.New("no vision model could look at the screenshot: " + strings.Join(errs, "; "))
}

// visionMsgs is the one-message vision request (the screenshot as an image attachment).
func visionMsgs(jpeg []byte, prompt string) ([]llm.Message, func()) {
	f, err := os.CreateTemp("", "argus-look-*.jpg")
	if err != nil {
		return nil, func() {}
	}
	name := f.Name()
	_, werr := f.Write(jpeg)
	f.Close()
	if werr != nil {
		os.Remove(name)
		return nil, func() {}
	}
	return []llm.Message{{
		Role:    "user",
		Content: prompt,
		Attach:  []llm.Attach{{Kind: "image", Send: name, Mime: "image/jpeg"}},
	}}, func() { os.Remove(name) }
}

func visionAnswer(res *llm.Result, err error) (string, string, bool) {
	if err != nil || res == nil || strings.TrimSpace(res.Text) == "" {
		return "", "", false
	}
	model := res.Route
	if model == "" {
		model = config.Name(res.Provider) + " · " + res.Model
	}
	return strings.TrimSpace(res.Text), model, true
}

func visionErr(who string, res *llm.Result, err error) string {
	if err != nil {
		return who + ": " + err.Error()
	}
	return who + ": empty answer"
}

// describeLocal asks each local vision target in turn (OpenAI-compatible chat/completions).
// model is "" when none answered.
func describeLocal(ctx context.Context, cfg *config.Config, targets []visionTarget, jpeg []byte, prompt string) (ans, model string, errs []string) {
	url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	for _, t := range targets {
		p, ok := config.ProviderByID(t.provider)
		if !ok || p.BaseURL == "" {
			continue
		}
		body := map[string]any{
			"model": t.model, "max_tokens": 900, "stream": false,
			"messages": []map[string]any{{"role": "user", "content": []map[string]any{
				{"type": "text", "text": prompt},
				{"type": "image_url", "image_url": map[string]any{"url": url}},
			}}},
		}
		b, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(p.BaseURL, "/")+"/chat/completions", bytes.NewReader(b))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range llm.AuthHeaders(p.ID, cfg.Key(p.ID)) {
			req.Header.Set(k, v)
		}
		resp, err := vclient.Do(req)
		if err != nil {
			errs = append(errs, p.Name+": "+err.Error())
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			msg := string(raw)
			if len(msg) > 200 {
				msg = msg[:200]
			}
			errs = append(errs, fmt.Sprintf("%s %s: HTTP %d %s", p.Name, t.model, resp.StatusCode, msg))
			continue
		}
		var r struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage *llm.Usage `json:"usage"`
		}
		if json.Unmarshal(raw, &r) != nil || len(r.Choices) == 0 || strings.TrimSpace(r.Choices[0].Message.Content) == "" {
			errs = append(errs, p.Name+": empty answer")
			continue
		}
		text := strings.TrimSpace(r.Choices[0].Message.Content)
		llm.RecordUsage(p.ID, t.model, len(prompt)+len(jpeg)/3, &llm.Result{Text: text, Usage: r.Usage})
		return text, config.Name(p.ID) + " · " + t.model, nil
	}
	return "", "", errs
}
