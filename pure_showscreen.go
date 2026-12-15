package main

// show_screen (Dec 2026, the owner: "one show_screen tool that works with any provider. Each cloud PC gives Argus a
// screenshot or a live view link, and chat shows it as a screen card. Argus calls the tool when it decides to, with
// no word triggers"). No provider is built in: the model gets the picture or the link through that provider's own
// API or skill (Orgo, a VNC page, anything), then hands it here.
//
//	image:    a screenshot, by its path on the computer this chat works on (as attach_file takes it) or an https URL,
//	          which is downloaded once so the card loads at once and the page never fetches from the provider.
//	live_url: the provider's live view (http or https). The card's Watch live opens it in Argus's own browser.
//
// The answer is one line the reply puts on its own, ::screen[title](/argus/img/<id>.png)(live url), that md.js draws
// as a screen card. The picture is served like any shown image (imgshow.go); nothing but the title, the picture's
// route and the link is in the line. Read-only, so it runs in every mode, Plan included.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const pureShowScreenName = "show_screen"

// screenFetch downloads an https screenshot; a var so tests swap the network out.
var screenFetch = func(ctx context.Context, raw string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the address answered %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReplyFile+1))
	return data, res.Header.Get("Content-Type"), err
}

var screenTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// screenLine matches what show_screen returns (and md.js draws).
var screenLine = regexp.MustCompile(`^::screen\[([^\]\n]*)\]\((/argus/img/[0-9a-f]{16}\.(?:png|jpe?g|gif|webp))?\)\((https?://[^\s)]+)?\)$`)

func pureShowScreenTool() llm.Tool {
	return pureTool(pureShowScreenName, "Show a computer's screen in the chat as a screen card: a screenshot, a live view link, or both. Works with any cloud PC or remote desktop.",
		map[string]any{
			"title":    str("Card title, e.g. the computer's name"),
			"image":    str("Screenshot: file path on the computer this chat works on, or an https URL"),
			"live_url": str("Live view link (http or https)"),
		}, "title")
}

// screenImage turns the image argument into a shown picture's route (/argus/img/…).
func screenImage(ctx context.Context, env *tools.Env, raw string) (string, error) {
	var line string
	if strings.HasPrefix(strings.ToLower(raw), "https://") {
		data, ctype, err := screenFetch(ctx, raw)
		if err != nil {
			return "", err
		}
		if len(data) == 0 {
			return "", errors.New("it is empty")
		}
		if int64(len(data)) > maxReplyFile {
			return "", fmt.Errorf("it is over the %s limit", humanSize(maxReplyFile))
		}
		ext, ok := screenTypes[strings.ToLower(strings.TrimSpace(strings.SplitN(ctype, ";", 2)[0]))]
		if !ok {
			ext, ok = screenTypes[http.DetectContentType(data)]
		}
		if !ok {
			return "", errors.New("it isn't a png, jpg, gif or webp picture")
		}
		f := filepath.Join(attachDir("screens"), randKey()+ext)
		if err := os.WriteFile(f, data, 0o600); err != nil {
			return "", err
		}
		if line, err = showImage(f); err != nil {
			return "", err
		}
	} else if strings.Contains(raw, "://") {
		return "", errors.New("a web address has to be https")
	} else {
		src, err := replyResolve(env, raw)
		if err != nil {
			return "", err
		}
		if !isImageFile(src.Shown) {
			return "", errors.New("it isn't a png, jpg, gif or webp picture")
		}
		if line, err = replyAttach(env, raw); err != nil {
			return "", err
		}
	}
	i, j := strings.LastIndex(line, "]("), strings.LastIndex(line, ")")
	if i < 0 || j <= i+2 || strings.HasSuffix(line[i+2:j], ".svg") {
		return "", errors.New("it isn't a png, jpg, gif or webp picture")
	}
	return line[i+2 : j], nil
}

// pureShowScreenRun answers show_screen with the line for the card, or why there is none.
func (a *App) pureShowScreenRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := map[string]any{}
	if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
		return "Not run: the arguments weren't valid JSON."
	}
	title, _ := m["title"].(string)
	img, _ := m["image"].(string)
	live, _ := m["live_url"].(string)
	img, live = strings.TrimSpace(img), strings.TrimSpace(live)
	title = strings.Join(strings.Fields(strings.NewReplacer("[", "(", "]", ")").Replace(title)), " ")
	if title == "" {
		title = "Screen"
	}
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	if img == "" && live == "" {
		return "Not run: the call had no image and no live_url. " + pureShowScreenName + " takes a screenshot (path or https URL), a live view link, or both."
	}
	if live != "" {
		u, err := url.Parse(live)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(live, " ()\n") {
			return "Not run: live_url " + live + " isn't an http or https address."
		}
	}
	route := ""
	if img != "" {
		env := *a.tenv(s)
		env.Ctx = ctx
		r, err := screenImage(ctx, &env, img)
		if err != nil {
			if live == "" {
				return "Not run: the screenshot " + img + " couldn't be shown: " + replyErr(err).Error() + "."
			}
			line := "::screen[" + title + "]()(" + live + ")"
			return "Shown with the live link only: the screenshot " + img + " couldn't be shown (" + replyErr(err).Error() + "). Put this line on its own in the reply and the user sees a screen card:\n" + line
		}
		route = r
	}
	line := "::screen[" + title + "](" + route + ")(" + live + ")"
	what := "the screenshot"
	switch {
	case route != "" && live != "":
		what = "the screenshot and a Watch live button"
	case route == "":
		what = "a Watch live button"
	}
	return "Put this line on its own in the reply and the user sees a screen card with " + what + ":\n" + line
}
