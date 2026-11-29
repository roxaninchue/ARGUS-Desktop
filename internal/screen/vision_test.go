package screen

import (
	"context"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

type stubVisionBackend struct {
	handled bool
	res     *llm.Result
	err     error
	gotMsgs []llm.Message
}

func (s *stubVisionBackend) Complete(context.Context, *config.Config, []llm.Message, []llm.Tool, llm.Opts) (*llm.Result, error, bool) {
	return nil, nil, false
}

func (s *stubVisionBackend) Quick(context.Context, *config.Config, []llm.Message, time.Duration) (string, error, bool) {
	return "", nil, false
}

func (s *stubVisionBackend) CompleteVision(_ context.Context, _ *config.Config, msgs []llm.Message) (*llm.Result, error, bool) {
	s.gotMsgs = msgs
	return s.res, s.err, s.handled
}

func TestDescribeUsesVisionBackend(t *testing.T) {
	stub := &stubVisionBackend{
		handled: true,
		res:     &llm.Result{Text: "Chromium sign-in window at 640,360", Route: "Argus Cloud"},
	}
	llm.SetBackend(stub)
	defer llm.SetBackend(nil)

	ans, model, err := Describe(context.Background(), &config.Config{}, []byte{0xff, 0xd8, 0xff}, "what is on screen?")
	if err != nil {
		t.Fatalf("Describe failed: %v", err)
	}
	if ans != "Chromium sign-in window at 640,360" || model != "Argus Cloud" {
		t.Fatalf("got (%q, %q)", ans, model)
	}
	if len(stub.gotMsgs) != 1 || len(stub.gotMsgs[0].Attach) != 1 || stub.gotMsgs[0].Attach[0].Kind != "image" {
		t.Fatalf("expected 1 message with image attachment, got %+v", stub.gotMsgs)
	}
}

func TestDescribeFallsBackToVisionTargetsWhenNotHandled(t *testing.T) {
	cleanKeys(t, nil)
	stub := &stubVisionBackend{handled: false}
	llm.SetBackend(stub)
	defer llm.SetBackend(nil)

	// Empty config has no local vision targets, so Describe returns the standard error.
	_, _, err := Describe(context.Background(), &config.Config{}, []byte{0xff, 0xd8, 0xff}, "what is on screen?")
	if err == nil {
		t.Fatal("expected error when no backend handled and no local vision targets exist")
	}
}
