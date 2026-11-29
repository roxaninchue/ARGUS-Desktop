package cloudai

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func setLive(t *testing.T, members []LiveMember) {
	t.Helper()
	liveCache.mu.Lock()
	old, oldAt := liveCache.members, liveCache.goodAt
	liveCache.members, liveCache.goodAt = members, time.Now()
	if members == nil {
		liveCache.goodAt = time.Time{}
	}
	liveCache.mu.Unlock()
	t.Cleanup(func() {
		liveCache.mu.Lock()
		liveCache.members, liveCache.goodAt = old, oldAt
		liveCache.mu.Unlock()
	})
}

// 0.24.3: a text-only Cloud pick never rides on a vision request; the gateway's vision route answers.
func TestVisionPickOnlyWhenModelSees(t *testing.T) {
	setLive(t, []LiveMember{{Key: "deepseek/deepseek-chat", Tools: true}, {Key: "google/gemini-3.8-flash", Tools: true, Vision: true}})
	ch := Choice{Mode: ModeCloud, ModelPick: "deepseek/deepseek-chat"}
	if p := ManualPickFrom(visionPickCtx(context.Background(), ch)); p.Prefer != "" {
		t.Fatalf("text-only pick kept for vision: %+v", p)
	}
	ch.ModelPick = "google/gemini-3.8-flash"
	if p := ManualPickFrom(visionPickCtx(context.Background(), ch)); p.Prefer != "google/gemini-3.8-flash" {
		t.Fatalf("vision pick dropped: %+v", p)
	}
	// No live list yet (cold start): nothing is known about the pick, so it isn't forced.
	setLive(t, nil)
	if p := ManualPickFrom(visionPickCtx(context.Background(), ch)); p.Prefer != "" {
		t.Fatalf("unverified pick forced on vision: %+v", p)
	}
}

func TestCompleteVisionCloudTextPickSendsNoPrefer(t *testing.T) {
	setLive(t, []LiveMember{{Key: "deepseek/deepseek-chat", Tools: true}})
	gwf := &fakeGateway{reply: func(n int, w http.ResponseWriter, b map[string]any) {
		sse(w, "google", "gemini-3.8-flash", "a desktop")
	}}
	gw, stop := newGW(t, gwf, goodToken)
	defer stop()
	ch := LoadChoice(t.TempDir(), false)
	ch.Mode, ch.ModelPick = ModeCloud, "deepseek/deepseek-chat"
	rt := NewRouter(ch, gw)
	img := filepath.Join(t.TempDir(), "shot.jpg")
	if err := os.WriteFile(img, []byte{0xff, 0xd8, 0xff, 0xd9}, 0o600); err != nil {
		t.Fatal(err)
	}
	msgs := []llm.Message{{Role: "user", Content: "describe", Attach: []llm.Attach{{Kind: "image", Send: img, Mime: "image/jpeg"}}}}
	res, err, handled := rt.CompleteVision(context.Background(), &config.Config{}, msgs)
	if !handled || err != nil || res == nil || res.Text != "a desktop" {
		t.Fatalf("handled=%v err=%v res=%+v", handled, err, res)
	}
	if len(gwf.prefer) != 1 || gwf.prefer[0] != "" {
		t.Fatalf("a text-only pick went with the vision request: %q", gwf.prefer)
	}
	if task, _ := gwf.bodies[0]["blaze_task"].(string); task != "vision" {
		t.Fatalf("blaze_task = %q, want vision", task)
	}
	if raw, _ := json.Marshal(gwf.bodies[0]["messages"]); !strings.Contains(string(raw), "image_url") {
		t.Fatalf("the screenshot didn't go with the request: %s", raw)
	}
}

func TestCloudVisionBackupRules(t *testing.T) {
	gwf := &fakeGateway{reply: func(n int, w http.ResponseWriter, b map[string]any) {
		sse(w, "google", "gemini-3.8-flash", "from cloud")
	}}
	gw, stop := newGW(t, gwf, goodToken)
	defer stop()
	ch := LoadChoice(t.TempDir(), false)
	ch.Mode, ch.FallbackToCloud = ModeCustom, true
	rt := NewRouter(ch, gw)

	if res, err, ok := rt.CloudVision(context.Background(), user("d"), false); !ok || err != nil || res.Text != "from cloud" {
		t.Fatalf("custom backup: ok=%v err=%v res=%+v", ok, err, res)
	}
	if _, _, ok := rt.CloudVision(context.Background(), user("d"), true); ok {
		t.Fatal("Cloud asked twice for one look")
	}
	_ = rt.Update(func(c *Choice) { c.FallbackToCloud = false })
	if _, _, ok := rt.CloudVision(context.Background(), user("d"), false); ok {
		t.Fatal("Cloud used though the backup is off")
	}
	_ = rt.Update(func(c *Choice) { c.FallbackToCloud = true })
	gw.Token = func() string { return "" }
	if _, _, ok := rt.CloudVision(context.Background(), user("d"), false); ok {
		t.Fatal("Cloud used while signed out")
	}
	_ = rt.Update(func(c *Choice) { c.Mode = ModeCloud })
	gw.Token = func() string { return goodToken }
	if _, _, ok := rt.CloudVision(context.Background(), user("d"), false); ok {
		t.Fatal("Cloud mode already answered through CompleteVision")
	}
}
