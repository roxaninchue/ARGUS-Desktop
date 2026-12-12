package llm

// Helpers other packages use to talk to a provider the way the router does.

import (
	"encoding/json"
)

// Wire is the request "messages" array for a provider (images as image_url parts when
// vision is true; Private images only ever as their local description unless local).
func Wire(msgs []Message, vision, local bool) json.RawMessage {
	b, _ := json.Marshal(wire(KeepRecentImages(msgs, 3), vision, local))
	return b
}

// CleanErr pulls the human message out of an OpenAI-shaped error body.
func CleanErr(body string) string { return cleanErr(body) }

// RateHeaders keeps the x-ratelimit-* headers of a reply.
var RateHeaders = rateHeaders

// Plainer is an error that already knows the one line the chat shows (Plain uses it as is).
type Plainer interface {
	error
	PlainLine() string
}
