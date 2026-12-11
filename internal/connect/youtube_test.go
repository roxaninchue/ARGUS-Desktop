package connect

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestVideoID(t *testing.T) {
	for in, want := range map[string]string{
		"dQw4w9WgXcQ": "dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":   "dQw4w9WgXcQ",
		"youtube.com/watch?v=dQw4w9WgXcQ&t=42s":         "dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":     "dQw4w9WgXcQ",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ": "dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=abc":           "dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":    "dQw4w9WgXcQ",
		"https://www.youtube.com/embed/dQw4w9WgXcQ":     "dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ":      "dQw4w9WgXcQ",
		" dQw4w9WgXcQ ":                         "dQw4w9WgXcQ",
		"":                                      "",
		"dQw4w9WgXc":                            "", // 10 chars
		"https://www.youtube.com/watch?v=short": "", // bad id
		"https://evil.example/watch?v=dQw4w9WgXcQ":             "", // not YouTube
		"https://www.youtube.com/channel/UCabc":                "", // a channel, not a video
		"https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ": "",
		"dQw4w9WgXcQ/../x":                                     "",
	} {
		if got := videoID(in); got != want {
			t.Errorf("videoID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlaylistID(t *testing.T) {
	for in, want := range map[string]string{
		"PLx0sYbCqOb8TBPRdmBHs5Iftvv9TPboYG":                                       "PLx0sYbCqOb8TBPRdmBHs5Iftvv9TPboYG",
		"https://www.youtube.com/playlist?list=PLx0sYbCqOb8TBPRdmBHs5Iftvv9TPboYG": "PLx0sYbCqOb8TBPRdmBHs5Iftvv9TPboYG",
		"youtube.com/watch?v=dQw4w9WgXcQ&list=PLabc123":                            "PLabc123",
		"https://www.youtube.com/playlist?list=bad id":                             "",
		"PL/../../x": "",
		"":           "",
	} {
		if got := playlistID(in); got != want {
			t.Errorf("playlistID(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeYouTube answers like the Data API v3 for the calls the tools make, and records writes.
type fakeYouTube struct {
	mu     sync.Mutex
	writes []string
	bodies []map[string]any
	auth   []string
}

func (f *fakeYouTube) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.mu.Unlock()
	qv := r.URL.Query()
	if r.Method == "POST" {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.writes = append(f.writes, r.URL.Path+"?"+r.URL.RawQuery)
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		switch r.URL.Path {
		case "/yt/videos/rate":
			w.WriteHeader(204)
		case "/yt/playlistItems":
			io.WriteString(w, `{"id":"pi1"}`)
		case "/yt/subscriptions":
			rid, _ := body["snippet"].(map[string]any)["resourceId"].(map[string]any)
			if rid["channelId"] == "UCdupdupdupdupdupdupdupd" {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"errors":[{"reason":"subscriptionDuplicate"}]}}`)
				return
			}
			io.WriteString(w, `{"id":"s1"}`)
		default:
			w.WriteHeader(404)
		}
		return
	}
	switch r.URL.Path {
	case "/yt/channels":
		if qv.Get("mine") == "true" {
			io.WriteString(w, `{"items":[{"id":"UCmine0000000000000000ab","snippet":{"title":"My Channel","customUrl":"@mychannel"},"statistics":{"subscriberCount":"12","videoCount":"3","viewCount":"456"}}]}`)
			return
		}
		if qv.Get("forHandle") == "@argusdev" {
			io.WriteString(w, `{"items":[{"id":"UCargus00000000000000000"}]}`)
			return
		}
		io.WriteString(w, `{"items":[]}`)
	case "/yt/subscriptions":
		if qv.Get("mine") != "true" || qv.Get("order") != "alphabetical" || qv.Get("maxResults") != "50" {
			w.WriteHeader(400)
			return
		}
		io.WriteString(w, `{"items":[{"snippet":{"title":"Go Talks","resourceId":{"kind":"youtube#channel","channelId":"UCgotalks000000000000000"}}}]}`)
	case "/yt/playlists":
		io.WriteString(w, `{"items":[{"id":"PLlater","snippet":{"title":"Later"},"contentDetails":{"itemCount":7}}]}`)
	case "/yt/playlistItems":
		if qv.Get("playlistId") != "PLlater" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"items":[{"snippet":{"title":"Intro to Go","channelTitle":"Go Talks","publishedAt":"2026-03-04T10:00:00Z","resourceId":{"kind":"youtube#video","videoId":"aaaaaaaaaaa"}}},{"snippet":{"title":"Deleted video","resourceId":{}}}]}`)
	case "/yt/videos":
		if qv.Get("myRating") != "like" {
			w.WriteHeader(400)
			return
		}
		io.WriteString(w, `{"items":[{"id":"bbbbbbbbbbb","snippet":{"title":"Liked one","channelTitle":"Someone","publishedAt":"2025-12-01T00:00:00Z"}}]}`)
	case "/yt/search":
		if qv.Get("type") != "video" || qv.Get("q") != "go generics & you" {
			w.WriteHeader(400)
			return
		}
		io.WriteString(w, `{"items":[{"id":{"kind":"youtube#video","videoId":"ccccccccccc"},"snippet":{"title":"Generics","channelTitle":"Go Talks","publishedAt":"2026-01-02T00:00:00Z"}},{"id":{"kind":"youtube#channel","channelId":"UCx"},"snippet":{"title":"not a video"}}]}`)
	default:
		w.WriteHeader(404)
	}
}

func youtubeManager(t *testing.T, f *fakeYouTube, scopes ...string) (*Manager, *recorder) {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(api.Close)
	old := youtubeAPI
	youtubeAPI = api.URL + "/yt"
	t.Cleanup(func() { youtubeAPI = old })
	rec := &recorder{}
	m := NewWith(t.TempDir(), &MemSecrets{}, rec.host(), Catalog, BuiltinTools())
	_ = m.Store().SetToken("google", &Token{AccessToken: "tok-yt"})
	_ = m.Store().Update("google", func(s *ConnState) { s.Connected = true; s.Scopes = scopes })
	return m, rec
}

func TestYouTubeRegistered(t *testing.T) {
	g := byID("google")
	found := false
	for _, x := range g.Groups {
		found = found || x == "youtube"
	}
	if !found || GroupNames["youtube"] != "YouTube" {
		t.Fatal("youtube group missing from the Google connector")
	}
	n := 0
	for _, tl := range BuiltinTools() {
		if tl.Group != "youtube" {
			continue
		}
		n++
		if tl.Connector != "google" || !tl.OnDemand || len(tl.Scopes) == 0 {
			t.Fatalf("%s: connector %q, on demand %v, scopes %v", tl.Name, tl.Connector, tl.OnDemand, tl.Scopes)
		}
		// Anything that changes the account asks first and needs the manage scope.
		write := tl.Name == "youtube_rate" || tl.Name == "youtube_playlist_add" || tl.Name == "youtube_subscribe"
		if write != (tl.Risk == Write) || (write && (tl.Ask == nil || tl.Scopes[0] != scopeYouTubeManage)) || (!write && tl.Scopes[0] != scopeYouTubeRead) {
			t.Fatalf("%s: risk %s, scopes %v", tl.Name, tl.Risk, tl.Scopes)
		}
		if strings.Contains(ScopeLabel(tl.Scopes[0]), "googleapis") {
			t.Fatalf("%s: scope has no words", tl.Name)
		}
	}
	if n != 8 {
		t.Fatalf("want 8 youtube tools, got %d", n)
	}
	// Connecting Google for Gmail never asks for YouTube.
	m, _ := youtubeManager(t, &fakeYouTube{})
	for _, s := range m.wantScopes(g, ConnState{}, nil) {
		if strings.Contains(s, "youtube") {
			t.Fatal("first sign-in should not ask for YouTube:", s)
		}
	}
}

func TestYouTubeNeedsConsentFirst(t *testing.T) {
	f := &fakeYouTube{}
	m, rec := youtubeManager(t, f, gScope+"gmail.readonly")
	out := m.Run(context.Background(), "youtube_channel", `{}`)
	if !strings.Contains(out, "permission") || !strings.Contains(out, "YouTube") || !rec.has("connector_consent") {
		t.Fatalf("missing scope should ask for consent: %q", out)
	}
	// Read-only grant: writes still ask for the manage scope, and nothing is sent.
	_ = m.Store().Update("google", func(s *ConnState) { s.Scopes = append(s.Scopes, scopeYouTubeRead) })
	rec.answer = func(string) (bool, bool) { return true, false }
	out = m.Run(context.Background(), "youtube_rate", `{"video":"aaaaaaaaaaa","rating":"like"}`)
	if !strings.Contains(out, "permission") || len(f.writes) != 0 {
		t.Fatalf("rate with read scope: %q, writes %v", out, f.writes)
	}
}

func TestYouTubeNotConnected(t *testing.T) {
	rec := &recorder{}
	m := NewWith(t.TempDir(), &MemSecrets{}, rec.host(), Catalog, BuiltinTools())
	out := m.Run(context.Background(), "youtube_liked", `{}`)
	if !strings.Contains(out, "isn't connected") || !rec.has("connector_suggest") {
		t.Fatalf("%q", out)
	}
}

func TestYouTubeReads(t *testing.T) {
	f := &fakeYouTube{}
	m, _ := youtubeManager(t, f, scopeYouTubeRead)
	ctx := context.Background()
	check := func(tool, in string, want ...string) string {
		t.Helper()
		out := m.Run(ctx, tool, in)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Fatalf("%s %s: want %q in %q", tool, in, w, out)
			}
		}
		return out
	}
	check("youtube_channel", `{}`, "My Channel @mychannel [UCmine0000000000000000ab]", "12 subscribers", "3 videos", "456 views")
	check("youtube_subscriptions", `{"limit":500}`, "Go Talks [UCgotalks000000000000000] https://www.youtube.com/channel/UCgotalks000000000000000")
	check("youtube_playlists", `{}`, "Later · 7 videos [PLlater] https://www.youtube.com/playlist?list=PLlater")
	out := check("youtube_playlists", `{"playlist":"https://www.youtube.com/playlist?list=PLlater"}`, "Intro to Go · Go Talks · 2026-03-04 [aaaaaaaaaaa] https://www.youtube.com/watch?v=aaaaaaaaaaa")
	if strings.Contains(out, "Deleted video") {
		t.Fatal("an item without a video id should be skipped:", out)
	}
	if out := m.Run(ctx, "youtube_playlists", `{"playlist":"bad id!"}`); !strings.Contains(out, "Error") {
		t.Fatal("bad playlist should be an error:", out)
	}
	check("youtube_liked", `{}`, "Liked one · Someone · 2025-12-01 [bbbbbbbbbbb]")
	out = check("youtube_search", `{"query":"go generics & you"}`, "Generics · Go Talks · 2026-01-02 [ccccccccccc] https://www.youtube.com/watch?v=ccccccccccc")
	if strings.Contains(out, "not a video") {
		t.Fatal("search should list videos only:", out)
	}
	if out := m.Run(ctx, "youtube_search", `{"query":"  "}`); !strings.Contains(out, "Error") {
		t.Fatal("empty query should be an error:", out)
	}
	// The manage scope implies read.
	_ = m.Store().Update("google", func(s *ConnState) { s.Scopes = []string{scopeYouTubeManage} })
	check("youtube_channel", `{}`, "My Channel")
	for _, a := range f.auth {
		if a != "Bearer tok-yt" {
			t.Fatal("every call carries the Google token:", a)
		}
	}
	if len(f.writes) != 0 {
		t.Fatal("reads must not write:", f.writes)
	}
}

func TestYouTubeWritesAskFirst(t *testing.T) {
	f := &fakeYouTube{}
	m, rec := youtubeManager(t, f, scopeYouTubeManage)
	ctx := context.Background()

	// Declined: nothing is sent.
	var titles []string
	rec.answer = func(title string) (bool, bool) { titles = append(titles, title); return false, false }
	if out := m.Run(ctx, "youtube_rate", `{"video":"https://youtu.be/aaaaaaaaaaa","rating":"like"}`); !strings.Contains(out, "declined") || len(f.writes) != 0 {
		t.Fatalf("declined like: %q %v", out, f.writes)
	}
	if len(titles) != 1 || titles[0] != "Like this YouTube video?" {
		t.Fatalf("approval card: %v", titles)
	}

	rec.answer = func(title string) (bool, bool) { titles = append(titles, title); return true, false }
	if out := m.Run(ctx, "youtube_rate", `{"video":"https://youtu.be/aaaaaaaaaaa","rating":"like"}`); !strings.Contains(out, "Rated https://www.youtube.com/watch?v=aaaaaaaaaaa as like") {
		t.Fatal(out)
	}
	if f.writes[0] != "/yt/videos/rate?id=aaaaaaaaaaa&rating=like" {
		t.Fatal(f.writes)
	}
	if out := m.Run(ctx, "youtube_rate", `{"video":"aaaaaaaaaaa","rating":"love"}`); !strings.Contains(out, "Error") || len(f.writes) != 1 {
		t.Fatalf("bad rating must not be sent: %q", out)
	}
	if out := m.Run(ctx, "youtube_rate", `{"video":"https://evil.example/watch?v=aaaaaaaaaaa","rating":"like"}`); !strings.Contains(out, "Error") || len(f.writes) != 1 {
		t.Fatalf("non-YouTube link must not be sent: %q", out)
	}

	if out := m.Run(ctx, "youtube_playlist_add", `{"video":"aaaaaaaaaaa","playlist":"https://www.youtube.com/playlist?list=PLlater"}`); !strings.Contains(out, "Added https://www.youtube.com/watch?v=aaaaaaaaaaa") {
		t.Fatal(out)
	}
	sn := f.bodies[len(f.bodies)-1]["snippet"].(map[string]any)
	if sn["playlistId"] != "PLlater" || sn["resourceId"].(map[string]any)["videoId"] != "aaaaaaaaaaa" {
		t.Fatal("playlist body:", sn)
	}

	if out := m.Run(ctx, "youtube_subscribe", `{"channel":"https://www.youtube.com/@argusdev"}`); !strings.Contains(out, "Subscribed to https://www.youtube.com/channel/UCargus00000000000000000") {
		t.Fatal(out)
	}
	if out := m.Run(ctx, "youtube_subscribe", `{"channel":"argusdev"}`); !strings.Contains(out, "Subscribed") {
		t.Fatal("bare handle:", out)
	}
	if out := m.Run(ctx, "youtube_subscribe", `{"channel":"UCdupdupdupdupdupdupdupd"}`); !strings.Contains(out, "Already subscribed") {
		t.Fatal("duplicate:", out)
	}
	before := len(f.writes)
	if out := m.Run(ctx, "youtube_subscribe", `{"channel":"@nobodyhere"}`); !strings.Contains(out, "no YouTube channel has the handle @nobodyhere") || len(f.writes) != before {
		t.Fatalf("unknown handle: %q", out)
	}
	if out := m.Run(ctx, "youtube_subscribe", `{"channel":"a b"}`); !strings.Contains(out, "Error") || len(f.writes) != before {
		t.Fatalf("junk channel: %q", out)
	}
	for _, tt := range titles {
		if tt == "" {
			t.Fatal("every write shows a titled card")
		}
	}
}

func TestYouTubeNoChannel(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"items":[]}`) }))
	defer api.Close()
	old := youtubeAPI
	youtubeAPI = api.URL
	defer func() { youtubeAPI = old }()
	rec := &recorder{}
	m := NewWith(t.TempDir(), &MemSecrets{}, rec.host(), Catalog, BuiltinTools())
	_ = m.Store().SetToken("google", &Token{AccessToken: "x"})
	_ = m.Store().Update("google", func(s *ConnState) { s.Connected = true; s.Scopes = []string{scopeYouTubeRead} })
	if out := m.Run(context.Background(), "youtube_channel", `{}`); !strings.Contains(out, "no YouTube channel yet") {
		t.Fatal(out)
	}
}

// The browser's note on Google's sign-in (pure_secrets.go, googleSignInNote) names these two tools and the
// youtube group; renaming either breaks that note.
func TestToolNamesTheSignInNoteUses(t *testing.T) {
	if metaLoad != "connector_tools" || metaSuggest != "suggest_connector" || byID("google") == nil {
		t.Fatal("update googleSignInNote in pure_secrets.go")
	}
}
