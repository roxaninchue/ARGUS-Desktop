package tools

import (
	"context"
	"sync"
)

// Pictures a tool hands to the turn (v0.24.3). A turn whose chat model can see puts an
// ImageSink in the tool's context; a tool that took a screenshot (distro_desktop) gives it
// the picture instead of paying for a separate vision call, and the turn sends it to the
// model right after the tool results. No sink (a model that can't see, Private vision, a
// Cloud run, a specialist) means the tool describes the picture itself, as before.

// Image is one picture for the model: a JPEG on disk, with a line saying what it shows.
type Image struct {
	Path    string
	Mime    string
	Caption string
}

// ImageSink collects the pictures of one step's tool calls.
type ImageSink struct {
	mu   sync.Mutex
	imgs []Image
}

// Add keeps a picture for the model.
func (s *ImageSink) Add(img Image) {
	if s == nil || img.Path == "" {
		return
	}
	if img.Mime == "" {
		img.Mime = "image/jpeg"
	}
	s.mu.Lock()
	s.imgs = append(s.imgs, img)
	s.mu.Unlock()
}

// Take returns the pictures collected so far and empties the sink.
func (s *ImageSink) Take() []Image {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.imgs
	s.imgs = nil
	return out
}

type sinkKey struct{}

// WithImageSink says this turn's model can see the pictures tools hand it.
func WithImageSink(ctx context.Context, s *ImageSink) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, sinkKey{}, s)
}

// SinkOf is the turn's sink, or nil when the model can't take pictures.
func SinkOf(ctx context.Context) *ImageSink {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(sinkKey{}).(*ImageSink)
	return s
}
