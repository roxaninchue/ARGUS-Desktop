package media

// The Music Home feed: what Music shows the moment it opens, with nothing typed. Shelves come
// from YouTube Music's own home (InnerTube WEB_REMIX, FEmusic_home and its continuations), then
// its Moods & genres pages two at a time, then music searches on YouTube that never run out
// (the same WEB search the Store uses, kept to music by IsMusicVideo). One opaque cursor carries
// where the feed is, so every page is one call and the view can keep asking while you scroll.
// A song card is a YouTube item (it plays through StoreOpen like any Store result); a playlist
// or album card is a "ytmusic" item whose tracks MusicList reads. Podcasts, episodes, artists'
// channels and shelves that are mostly not music are dropped.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// MusicShelf is one row of cards on Music Home.
type MusicShelf struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Items    []Item `json:"items"`
}

// MusicFeed is one page of Music Home.
type MusicFeed struct {
	Shelves []MusicShelf `json:"shelves"`
	Next    string       `json:"next"`   // where the next page starts (the feed doesn't end)
	From    string       `json:"from"`   // "ytmusic" | "search"
	Error   string       `json:"error"`  // only when nothing could be loaded
	Cached  bool         `json:"cached"` // served from memory
}

// MusicTracks is a playlist or album opened from Music Home.
type MusicTracks struct {
	Title  string `json:"title"`
	Author string `json:"author"`
	Thumb  string `json:"thumb"`
	Items  []Item `json:"items"`
	Error  string `json:"error"`
}

var ytmClient = ytClient{"WEB_REMIX", 67, "1.20251201.01.00", webUA, nil}

// ytmPost is one YouTube Music InnerTube call (a var so tests answer it from fixtures).
var ytmPost = func(endpoint string, body map[string]any, visitor string) (string, error) {
	ctx := ytContext(ytmClient)
	if visitor != "" {
		ctx["client"].(map[string]any)["visitorData"] = visitor
	}
	body["context"] = ctx
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", "https://music.youtube.com/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ytmClient.UA)
	req.Header.Set("X-YouTube-Client-Name", itoa(ytmClient.ID))
	req.Header.Set("X-YouTube-Client-Version", ytmClient.Version)
	req.Header.Set("Origin", "https://music.youtube.com")
	if visitor != "" {
		req.Header.Set("X-Goog-Visitor-Id", visitor)
	}
	r, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if r.StatusCode < 200 || r.StatusCode > 299 {
		return "", &StoreError{Msg: fmt.Sprintf("YouTube Music answered %d", r.StatusCode), Code: r.StatusCode}
	}
	return string(out), nil
}

// musicSearch is the WEB search the fallback shelves use (a var for tests).
var musicSearch = ytSearchRaw

// ---------------------------------------------------------------- parsing (pure)

var reYtmSize = regexp.MustCompile(`=w\d+-h\d+`)

// bigThumb is the largest thumbnail of a thumbnail list, sized up to 544 px when it's a
// googleusercontent cover (they scale on the server).
func bigThumb(v any) string {
	best, bw := "", -1.0
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			if a, ok := t["thumbnails"].([]any); ok {
				for _, e := range a {
					if m, ok := e.(map[string]any); ok && str(m["url"]) != "" {
						w, _ := m["width"].(float64)
						if w > bw {
							best, bw = str(m["url"]), w
						}
					}
				}
				return
			}
			for _, k := range sortedKeys(t) {
				walk(t[k])
			}
		case []any:
			for _, y := range t {
				walk(y)
			}
		}
	}
	walk(v)
	if strings.HasPrefix(best, "//") {
		best = "https:" + best
	}
	if strings.Contains(best, "googleusercontent.com") {
		best = reYtmSize.ReplaceAllString(best, "=w544-h544")
	}
	return best
}

// jdig follows a path of map keys and list indexes ("0") through decoded JSON.
func jdig(v any, path ...string) any {
	for _, p := range path {
		switch t := v.(type) {
		case map[string]any:
			v = t[p]
		case []any:
			i := atoiPos(p)
			if i < 0 || i >= len(t) {
				return nil
			}
			v = t[i]
		default:
			return nil
		}
	}
	return v
}

func atoiPos(s string) int {
	n := 0
	if s == "" {
		return -1
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// runList is the text of each run ("Song", " • ", "Adam Sandler").
func runList(v any) []string {
	a, _ := jdig(v, "runs").([]any)
	out := []string{}
	for _, r := range a {
		out = append(out, str(jdig(r, "text")))
	}
	return out
}

// subtitleParts splits "Song • Adam Sandler • 3:12" into its parts.
func subtitleParts(v any) []string {
	parts := []string{}
	for _, p := range strings.Split(strings.Join(runList(v), ""), "\u2022") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

var nonMusicKinds = map[string]bool{"podcast": true, "episode": true, "profile": true, "artist": true, "channel": true}

var musicKindWords = map[string]string{"song": "song", "single": "album", "ep": "album", "album": "album", "playlist": "playlist", "video": "song"}

// musicTwoRow reads a musicTwoRowItemRenderer: a song, a playlist or an album card.
func musicTwoRow(r map[string]any) (Item, bool) {
	title := runs(r["title"])
	parts := subtitleParts(r["subtitle"])
	author := strings.Join(parts, " \u2022 ")
	if len(parts) > 0 {
		first := strings.ToLower(parts[0])
		if nonMusicKinds[first] {
			return Item{}, false
		}
		if _, ok := musicKindWords[first]; ok {
			author = strings.Join(parts[1:], " \u2022 ")
		}
	}
	thumb := bigThumb(r["thumbnailRenderer"])
	nav, _ := r["navigationEndpoint"].(map[string]any)
	if we, ok := nav["watchEndpoint"].(map[string]any); ok {
		vid := str(we["videoId"])
		vt := str(jdig(we, "watchEndpointMusicSupportedConfigs", "watchEndpointMusicConfig", "musicVideoType"))
		if vid == "" || strings.Contains(vt, "PODCAST") {
			return Item{}, false
		}
		return musicSong(vid, title, author, thumb), true
	}
	if be, ok := nav["browseEndpoint"].(map[string]any); ok {
		id := str(be["browseId"])
		pt := str(jdig(be, "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType"))
		kind := ""
		switch {
		case strings.Contains(pt, "PODCAST") || strings.Contains(pt, "ARTIST") || strings.Contains(pt, "USER_CHANNEL") || strings.Contains(pt, "AUDIOBOOK"):
			return Item{}, false
		case strings.Contains(pt, "ALBUM") || strings.HasPrefix(id, "MPRE"):
			kind = "album"
		case strings.Contains(pt, "PLAYLIST") || strings.HasPrefix(id, "VL"):
			kind = "playlist"
		default:
			return Item{}, false
		}
		if id == "" || title == "" {
			return Item{}, false
		}
		return Item{Source: "ytmusic", ID: id, Title: title, Author: author, Thumb: thumb, Square: true, Licence: "YouTube",
			Extra: map[string]string{"kind": kind}}, true
	}
	return Item{}, false
}

func musicSong(vid, title, author, thumb string) Item {
	if thumb == "" {
		thumb = "https://i.ytimg.com/vi/" + vid + "/hqdefault.jpg"
	}
	return Item{Source: "youtube", ID: vid, Title: title, Author: author, Thumb: thumb, Square: true, Licence: "YouTube",
		Extra: map[string]string{"kind": "song"}}
}

// musicListItem reads a musicResponsiveListItemRenderer row (a song in a shelf, playlist or album).
func musicListItem(r map[string]any, fallbackThumb string) (Item, bool) {
	vid := str(jdig(r, "playlistItemData", "videoId"))
	if vid == "" {
		vid = str(jdig(r, "overlay", "musicItemThumbnailOverlayRenderer", "content", "musicPlayButtonRenderer", "playNavigationEndpoint", "watchEndpoint", "videoId"))
	}
	cols, _ := r["flexColumns"].([]any)
	col := func(i int) any { return jdig(cols, itoa(i), "musicResponsiveListItemFlexColumnRenderer", "text") }
	title := runs(col(0))
	if vid == "" {
		vid = str(jdig(col(0), "runs", "0", "navigationEndpoint", "watchEndpoint", "videoId"))
	}
	if vid == "" || title == "" {
		return Item{}, false
	}
	parts := subtitleParts(col(1))
	if len(parts) > 0 && nonMusicKinds[strings.ToLower(parts[0])] {
		return Item{}, false
	}
	if len(parts) > 0 {
		if _, ok := musicKindWords[strings.ToLower(parts[0])]; ok {
			parts = parts[1:]
		}
	}
	artist, extra := "", ""
	for _, p := range parts {
		if strings.HasSuffix(strings.ToLower(p), "plays") || strings.HasSuffix(strings.ToLower(p), "views") {
			extra = p
			continue
		}
		if artist == "" {
			artist = p
		}
	}
	thumb := bigThumb(r["thumbnail"])
	if thumb == "" {
		thumb = fallbackThumb
	}
	it := musicSong(vid, title, artist, thumb)
	it.Views = extra
	if l := runs(jdig(r, "fixedColumns", "0", "musicResponsiveListItemFixedColumnRenderer", "text")); l != "" {
		if s := ParseClock(l); s > 0 {
			it.DurationSec, it.DurationText = s, l
		}
	}
	return it, true
}

var reNonMusicShelf = regexp.MustCompile(`(?i)podcast|episode|audiobook|\bshows?\b|talk|news`)

// ParseMusicShelves reads a YouTube Music browse reply (home, a continuation or a genre page)
// into shelves of music cards, the next continuation and the reply's visitor id.
func ParseMusicShelves(js string) (shelves []MusicShelf, cont, visitor string) {
	var root any
	if json.Unmarshal([]byte(js), &root) != nil {
		return nil, "", ""
	}
	visitor = str(jdig(root, "responseContext", "visitorData"))
	shelves = []MusicShelf{}
	add := func(title, sub string, contents []any) {
		if title == "" || reNonMusicShelf.MatchString(title) {
			return
		}
		sh := MusicShelf{Title: title, Subtitle: sub, Items: []Item{}}
		seen := map[string]bool{}
		for _, c := range contents {
			var it Item
			ok := false
			if r, isMap := jdig(c, "musicTwoRowItemRenderer").(map[string]any); isMap {
				it, ok = musicTwoRow(r)
			} else if r, isMap := jdig(c, "musicResponsiveListItemRenderer").(map[string]any); isMap {
				it, ok = musicListItem(r, "")
			}
			if ok && !seen[it.Source+it.ID] {
				seen[it.Source+it.ID] = true
				sh.Items = append(sh.Items, it)
			}
		}
		// a shelf that lost most of its cards to the filter wasn't a music shelf
		if len(sh.Items) >= 3 && len(sh.Items)*2 >= len(contents) {
			sh.ID = shelfID(title, sh.Items)
			shelves = append(shelves, sh)
		}
	}
	var walk func(x any)
	walk = func(x any) {
		switch v := x.(type) {
		case map[string]any:
			if s, ok := v["musicCarouselShelfRenderer"].(map[string]any); ok {
				h := jdig(s, "header", "musicCarouselShelfBasicHeaderRenderer")
				contents, _ := s["contents"].([]any)
				add(runs(jdig(h, "title")), runs(jdig(h, "strapline")), contents)
				return
			}
			if s, ok := v["gridRenderer"].(map[string]any); ok {
				contents, _ := s["items"].([]any)
				add(runs(jdig(s, "header", "gridHeaderRenderer", "title")), "", contents)
				return
			}
			if s, ok := v["musicShelfRenderer"].(map[string]any); ok {
				contents, _ := s["contents"].([]any)
				add(runs(s["title"]), "", contents)
				return
			}
			if c, ok := v["nextContinuationData"].(map[string]any); ok && cont == "" {
				cont = str(c["continuation"])
			}
			for _, k := range sortedKeys(v) {
				walk(v[k])
			}
		case []any:
			for _, y := range v {
				walk(y)
			}
		}
	}
	walk(root)
	return shelves, cont, visitor
}

func shelfID(title string, items []Item) string {
	id := strings.ToLower(strings.Join(strings.Fields(title), "-"))
	if len(items) > 0 {
		id += ":" + items[0].ID
	}
	return id
}

// MusicGenre is one Moods & genres button.
type MusicGenre struct {
	Name   string `json:"name"`
	Params string `json:"params"`
}

// ParseMusicGenres reads FEmusic_moods_and_genres into its buttons.
func ParseMusicGenres(js string) []MusicGenre {
	var root any
	_ = json.Unmarshal([]byte(js), &root)
	out := []MusicGenre{}
	var walk func(x any)
	walk = func(x any) {
		switch v := x.(type) {
		case map[string]any:
			if b, ok := v["musicNavigationButtonRenderer"].(map[string]any); ok {
				be := jdig(b, "clickCommand", "browseEndpoint")
				if p := str(jdig(be, "params")); p != "" && str(jdig(be, "browseId")) == "FEmusic_moods_and_genres_category" {
					out = append(out, MusicGenre{Name: runs(b["buttonText"]), Params: p})
				}
				return
			}
			for _, k := range sortedKeys(v) {
				walk(v[k])
			}
		case []any:
			for _, y := range v {
				walk(y)
			}
		}
	}
	walk(root)
	return out
}

// ParseMusicList reads a playlist or album page (browse VL… / MPRE…) into its songs.
func ParseMusicList(js string) MusicTracks {
	var root any
	if json.Unmarshal([]byte(js), &root) != nil {
		return MusicTracks{Error: "YouTube Music answered with something that isn't a playlist.", Items: []Item{}}
	}
	t := MusicTracks{Items: []Item{}}
	// header: title, author line and cover (several header shapes across page types)
	var walkH func(x any) bool
	walkH = func(x any) bool {
		switch v := x.(type) {
		case map[string]any:
			for _, k := range []string{"musicResponsiveHeaderRenderer", "musicDetailHeaderRenderer", "musicEditablePlaylistDetailHeaderRenderer", "musicImmersiveHeaderRenderer"} {
				if h, ok := v[k].(map[string]any); ok && runs(h["title"]) != "" {
					t.Title = runs(h["title"])
					parts := subtitleParts(h["subtitle"])
					if len(parts) > 0 {
						if _, ok := musicKindWords[strings.ToLower(parts[0])]; ok {
							parts = parts[1:]
						}
					}
					t.Author = orStr(runs(h["straplineTextOne"]), strings.Join(parts, " \u2022 "))
					t.Thumb = bigThumb(h["thumbnail"])
					return true
				}
			}
			for _, k := range sortedKeys(v) {
				if walkH(v[k]) {
					return true
				}
			}
		case []any:
			for _, y := range v {
				if walkH(y) {
					return true
				}
			}
		}
		return false
	}
	walkH(root)
	seen := map[string]bool{}
	var walk func(x any)
	walk = func(x any) {
		switch v := x.(type) {
		case map[string]any:
			if r, ok := v["musicResponsiveListItemRenderer"].(map[string]any); ok {
				if it, ok := musicListItem(r, t.Thumb); ok && !seen[it.ID] {
					seen[it.ID] = true
					if it.Author == "" {
						it.Author = t.Author
					}
					t.Items = append(t.Items, it)
				}
				return
			}
			for _, k := range sortedKeys(v) {
				walk(v[k])
			}
		case []any:
			for _, y := range v {
				walk(y)
			}
		}
	}
	walk(root)
	return t
}

// ---------------------------------------------------------------- the music filter (search fallback)

var (
	reNotMusic    = regexp.MustCompile(`(?i)\b(reaction|reacts?|review|tutorial|how to|lesson|interview|podcast|trailer|gameplay|walkthrough|unboxing|explained|vlog|news|documentary|prank|challenge|full movie|episode|behind the scenes|breakdown|analysis|#shorts|asmr|sermon|lecture)\b`)
	reMusicLongOK = regexp.MustCompile(`(?i)\b(mix|playlist|lo-?fi|radio|compilation|hits|album|nonstop|non-stop|megamix|medley|beats|instrumental|songs)\b`)
	reMusicy      = regexp.MustCompile(`(?i)official (music )?(video|audio)|lyrics?|visuali[sz]er|audio|music video|\bft\.?|\bfeat\.?|remix|acoustic|live session|\bmix\b|playlist|songs?`)
)

// IsMusicVideo is true for a search result that is music: a song (1 to 12 minutes) or a mix
// or playlist up to 3 hours, from a music channel or with a music title, and not a reaction,
// review, lesson, podcast or the like.
func IsMusicVideo(it Item) bool {
	t := it.Title
	if reNotMusic.MatchString(t) {
		return false
	}
	d := it.DurationSec
	if d > 0 && d < 60 {
		return false
	}
	if d > 12*60 && !(d <= 3*3600 && reMusicLongOK.MatchString(t)) {
		return false
	}
	a := strings.ToLower(it.Author)
	channel := strings.HasSuffix(a, "vevo") || strings.HasSuffix(a, " - topic") || strings.Contains(a, "records") || strings.Contains(a, "music")
	return channel || reMusicy.MatchString(t) || reMusicLongOK.MatchString(t) || strings.Contains(t, " - ")
}

var (
	reTitleJunk = regexp.MustCompile(`(?i)\s*[\(\[](official[^\)\]]*|lyrics?[^\)\]]*|audio|visuali[sz]er|music video|video oficial|hd|hq|4k|explicit|clean|color coded[^\)\]]*)[\)\]]`)
	reTitleBar  = regexp.MustCompile(`\s*[|｜].*$`)
)

// CleanMusicTitle turns "Burna Boy - Last Last [Official Music Video]" by "BurnaBoyVEVO" into
// ("Last Last", "Burna Boy"): the song and its artist, the way a music app shows them.
func CleanMusicTitle(title, author string) (string, string) {
	t := reTitleBar.ReplaceAllString(title, "")
	t = strings.TrimSpace(reTitleJunk.ReplaceAllString(t, ""))
	a := strings.TrimSpace(author)
	a = strings.TrimSuffix(a, " - Topic")
	if strings.HasSuffix(a, "VEVO") && len(a) > 4 {
		a = strings.TrimSpace(strings.TrimSuffix(a, "VEVO"))
	}
	for _, sep := range []string{" - ", " – ", " — "} {
		if i := strings.Index(t, sep); i > 0 {
			left, right := strings.TrimSpace(t[:i]), strings.TrimSpace(t[i+len(sep):])
			if left != "" && right != "" {
				return right, left
			}
		}
	}
	if t == "" {
		t = title
	}
	return t, a
}

// musicSeeds are the search shelves after YouTube Music's own pages run out (or when they're
// unreachable). Each pass adds a word, so the feed keeps going without repeating itself.
var musicSeeds = []struct{ Title, Query string }{
	{"Top hits right now", "top hits official music video"},
	{"New music this week", "new music official audio this week"},
	{"Afrobeats", "afrobeats official music video"},
	{"Amapiano", "amapiano official audio"},
	{"Hip-hop", "hip hop official music video"},
	{"Pop", "pop official music video"},
	{"R&B and soul", "r&b soul official audio"},
	{"Chill lo-fi", "lofi beats mix"},
	{"Dance and electronic", "edm dance official music video"},
	{"Rock classics", "classic rock official audio"},
	{"Gospel and worship", "gospel worship songs official"},
	{"Latin", "latin hits official video"},
	{"K-pop", "kpop official mv"},
	{"Workout", "workout music mix"},
	{"Jazz", "jazz classics official audio"},
	{"Country", "country hits official music video"},
	{"Throwback 2000s", "2000s hits official music video"},
	{"80s hits", "80s hits official video"},
	{"Acoustic", "acoustic songs official audio"},
	{"Indie", "indie official music video"},
	{"Reggae", "reggae official audio"},
	{"Bollywood", "bollywood songs official audio"},
	{"Classical", "classical music piano official"},
	{"Sad songs", "sad songs official audio"},
	{"Feel good", "feel good songs official video"},
}

var seedPasses = []string{"", "2026", "mix", "best of", "remix", "live session", "playlist", "deep cuts"}

func seedQuery(i int) (string, string) {
	s := musicSeeds[i%len(musicSeeds)]
	pass := seedPasses[(i/len(musicSeeds))%len(seedPasses)]
	if pass == "" {
		return s.Title, s.Query
	}
	return s.Title + " \u00b7 " + pass, s.Query + " " + pass
}

// SearchShelf turns a WEB search reply into a music shelf: music only, titles cleaned, square
// covers.
func SearchShelf(js, title string) MusicShelf {
	p := YtSearchParse(js, "youtube")
	sh := MusicShelf{Title: title, Subtitle: "From YouTube", Items: []Item{}}
	for _, it := range p.Items {
		if !IsMusicVideo(it) {
			continue
		}
		it.Title, it.Author = CleanMusicTitle(it.Title, it.Author)
		it.Thumb = "https://i.ytimg.com/vi/" + it.ID + "/hqdefault.jpg"
		it.Square = true
		it.Extra = map[string]string{"kind": "song"}
		sh.Items = append(sh.Items, it)
	}
	sh.ID = shelfID(title, sh.Items)
	return sh
}

// ---------------------------------------------------------------- the feed

type musicCursor struct {
	S string `json:"s"`           // home | genre | seed
	T string `json:"t,omitempty"` // continuation token
	V string `json:"v,omitempty"` // visitor id
	G int    `json:"g,omitempty"` // next genre / seed index
}

func (c musicCursor) encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) musicCursor {
	var c musicCursor
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.S == "" {
		c.S = "home"
	}
	return c
}

type musicCached struct {
	at   time.Time
	feed MusicFeed
}

var musicCache = struct {
	sync.Mutex
	pages  map[string]musicCached
	lists  map[string]musicListCached
	genres []MusicGenre
	gAt    time.Time
	gVis   string
}{pages: map[string]musicCached{}, lists: map[string]musicListCached{}}

type musicListCached struct {
	at time.Time
	t  MusicTracks
}

const musicTTL = 20 * time.Minute

// How much one page holds: the first fills the screen, a later one is one scroll step.
const (
	MusicFirstShelves  = 5
	MusicPageShelves   = 2
	MusicGenresPerPage = 2
	MusicSeedsPerPage  = 2
)

// MusicHome is one page of Music Home: "" for the first, then the Next of the page before.
func (m *Media) MusicHome(next string) MusicFeed { return MusicHomePage(next) }

// MusicHomePage is MusicHome without the service (pure apart from the network calls).
func MusicHomePage(next string) MusicFeed {
	musicCache.Lock()
	if c, ok := musicCache.pages[next]; ok && time.Since(c.at) < musicTTL {
		musicCache.Unlock()
		f := c.feed
		f.Cached = true
		return f
	}
	musicCache.Unlock()
	cur := decodeCursor(next)
	// The first page fills the screen (YouTube Music hands out two or three shelves a call);
	// a later page is at least one shelf, so a step whose shelves were all filtered moves on.
	want := MusicPageShelves
	if next == "" {
		want = MusicFirstShelves
	}
	f := MusicFeed{Shelves: []MusicShelf{}}
	var firstErr error
	for step := 0; step < 5 && len(f.Shelves) < want; step++ {
		was := cur.S
		p, nc, err := musicStep(cur)
		cur = nc
		if err != nil && firstErr == nil {
			firstErr = err
		}
		f.Shelves = append(f.Shelves, p.Shelves...)
		if p.From != "" {
			f.From = p.From
		}
		if err != nil && was == "seed" {
			break // the search itself is down (the same cursor retries)
		}
	}
	f.Next = cur.encode()
	if len(f.Shelves) == 0 {
		f.Error = "Couldn't load music right now. Check the connection and try again."
		if firstErr != nil {
			f.Error = "Couldn't load music right now: " + firstErr.Error()
		}
		return f
	}
	musicCache.Lock()
	musicCache.pages[next] = musicCached{time.Now(), f}
	musicCache.Unlock()
	return f
}

// musicStep fetches one step of the feed and says where the next one starts.
func musicStep(c musicCursor) (MusicFeed, musicCursor, error) {
	switch c.S {
	case "home":
		body := map[string]any{}
		if c.T != "" {
			body["continuation"] = c.T
		} else {
			body["browseId"] = "FEmusic_home"
		}
		js, err := ytmPost("browse", body, c.V)
		if err != nil {
			return MusicFeed{}, musicCursor{S: "seed", G: 0}, err // YouTube Music unreachable: search shelves
		}
		sh, cont, vis := ParseMusicShelves(js)
		if vis == "" {
			vis = c.V
		}
		nc := musicCursor{S: "genre", V: vis}
		if cont != "" {
			nc = musicCursor{S: "home", T: cont, V: vis}
		}
		return MusicFeed{Shelves: sh, From: "ytmusic"}, nc, nil
	case "genre":
		genres, vis := musicGenres(c.V)
		if c.G >= len(genres) {
			return MusicFeed{}, musicCursor{S: "seed", V: vis}, nil
		}
		end := c.G + MusicGenresPerPage
		if end > len(genres) {
			end = len(genres)
		}
		res := make([][]MusicShelf, end-c.G)
		var wg sync.WaitGroup
		for i := c.G; i < end; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				g := genres[i]
				js, err := ytmPost("browse", map[string]any{"browseId": "FEmusic_moods_and_genres_category", "params": g.Params}, vis)
				if err != nil {
					return
				}
				sh, _, _ := ParseMusicShelves(js)
				for j := range sh {
					sh[j].Subtitle = g.Name
					if j == 0 && !strings.Contains(strings.ToLower(sh[j].Title), strings.ToLower(g.Name)) {
						sh[j].Title = g.Name + ": " + sh[j].Title
					}
				}
				if len(sh) > 3 {
					sh = sh[:3]
				}
				res[i-c.G] = sh
			}(i)
		}
		wg.Wait()
		f := MusicFeed{From: "ytmusic", Shelves: []MusicShelf{}}
		for _, r := range res {
			f.Shelves = append(f.Shelves, r...)
		}
		return f, musicCursor{S: "genre", V: vis, G: end}, nil
	default: // seed
		res := make([]MusicShelf, MusicSeedsPerPage)
		errs := make([]error, MusicSeedsPerPage)
		var wg sync.WaitGroup
		for k := 0; k < MusicSeedsPerPage; k++ {
			wg.Add(1)
			go func(k int) {
				defer wg.Done()
				title, q := seedQuery(c.G + k)
				js, err := musicSearch(q, "")
				if err != nil {
					errs[k] = err
					return
				}
				res[k] = SearchShelf(js, title)
			}(k)
		}
		wg.Wait()
		f := MusicFeed{From: "search", Shelves: []MusicShelf{}}
		var err error
		for k, sh := range res {
			if len(sh.Items) >= 3 {
				f.Shelves = append(f.Shelves, sh)
			}
			if errs[k] != nil && err == nil {
				err = errs[k]
			}
		}
		if err != nil && len(f.Shelves) == 0 {
			// the network is down: the same cursor tries again next time
			return f, c, err
		}
		return f, musicCursor{S: "seed", V: c.V, G: c.G + MusicSeedsPerPage}, nil
	}
}

func musicGenres(vis string) ([]MusicGenre, string) {
	musicCache.Lock()
	if len(musicCache.genres) > 0 && time.Since(musicCache.gAt) < 6*time.Hour {
		g, v := musicCache.genres, orStr(vis, musicCache.gVis)
		musicCache.Unlock()
		return g, v
	}
	musicCache.Unlock()
	js, err := ytmPost("browse", map[string]any{"browseId": "FEmusic_moods_and_genres"}, vis)
	if err != nil {
		return nil, vis
	}
	g := ParseMusicGenres(js)
	if vis == "" {
		_, _, vis = ParseMusicShelves(js)
	}
	musicCache.Lock()
	musicCache.genres, musicCache.gAt, musicCache.gVis = g, time.Now(), vis
	musicCache.Unlock()
	return g, vis
}

// MusicList opens a playlist or album card from Music Home: its songs, in order.
func (m *Media) MusicList(id string) MusicTracks { return MusicListPage(id) }

// MusicListPage is MusicList without the service.
func MusicListPage(id string) MusicTracks {
	id = strings.TrimSpace(id)
	if id == "" {
		return MusicTracks{Error: "Nothing to open.", Items: []Item{}}
	}
	if !strings.HasPrefix(id, "VL") && !strings.HasPrefix(id, "MPRE") {
		id = "VL" + id
	}
	musicCache.Lock()
	if c, ok := musicCache.lists[id]; ok && time.Since(c.at) < musicTTL {
		musicCache.Unlock()
		return c.t
	}
	musicCache.Unlock()
	js, err := ytmPost("browse", map[string]any{"browseId": id}, "")
	if err != nil {
		return MusicTracks{Error: "Couldn't open it: " + err.Error(), Items: []Item{}}
	}
	t := ParseMusicList(js)
	if t.Error == "" && len(t.Items) == 0 {
		t.Error = "This playlist has no songs that play here."
	}
	if t.Error == "" {
		musicCache.Lock()
		musicCache.lists[id] = musicListCached{time.Now(), t}
		musicCache.Unlock()
	}
	return t
}

// resetMusicCache is for tests.
func resetMusicCache() {
	musicCache.Lock()
	musicCache.pages, musicCache.lists, musicCache.genres = map[string]musicCached{}, map[string]musicListCached{}, nil
	musicCache.Unlock()
}
