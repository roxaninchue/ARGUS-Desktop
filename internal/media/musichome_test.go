package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// ---- tiny InnerTube builders (the shapes YouTube Music answers with, trimmed)

func tRuns(parts ...string) map[string]any {
	a := []any{}
	for _, p := range parts {
		a = append(a, map[string]any{"text": p})
	}
	return map[string]any{"runs": a}
}

func tThumb(url string) map[string]any {
	return map[string]any{"musicThumbnailRenderer": map[string]any{"thumbnail": map[string]any{"thumbnails": []any{
		map[string]any{"url": url + "=w60-h60-l90-rj", "width": 60.0}, map[string]any{"url": url + "=w226-h226-l90-rj", "width": 226.0}}}}}
}

func tSong(id, title, artist string) map[string]any {
	return map[string]any{"musicTwoRowItemRenderer": map[string]any{
		"title": tRuns(title), "subtitle": tRuns("Song", " \u2022 ", artist), "thumbnailRenderer": tThumb("https://lh3.googleusercontent.com/" + id),
		"navigationEndpoint": map[string]any{"watchEndpoint": map[string]any{"videoId": id,
			"watchEndpointMusicSupportedConfigs": map[string]any{"watchEndpointMusicConfig": map[string]any{"musicVideoType": "MUSIC_VIDEO_TYPE_ATV"}}}}}}
}

func tBrowse(id, title, sub, pageType string) map[string]any {
	return map[string]any{"musicTwoRowItemRenderer": map[string]any{
		"title": tRuns(title), "subtitle": tRuns(sub), "thumbnailRenderer": tThumb("https://lh3.googleusercontent.com/" + id),
		"navigationEndpoint": map[string]any{"browseEndpoint": map[string]any{"browseId": id,
			"browseEndpointContextSupportedConfigs": map[string]any{"browseEndpointContextMusicConfig": map[string]any{"pageType": pageType}}}}}}
}

func tRow(id, title, artist, plays string) map[string]any {
	col := func(r map[string]any) any {
		return map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": r}}
	}
	cols := []any{col(tRuns(title)), col(tRuns(artist, " \u2022 ", plays))}
	r := map[string]any{"flexColumns": cols, "playlistItemData": map[string]any{"videoId": id}}
	if plays == "" {
		cols[1] = col(tRuns(artist))
	}
	return map[string]any{"musicResponsiveListItemRenderer": r}
}

func tShelf(title string, items ...map[string]any) map[string]any {
	c := []any{}
	for _, i := range items {
		c = append(c, i)
	}
	return map[string]any{"musicCarouselShelfRenderer": map[string]any{
		"header":   map[string]any{"musicCarouselShelfBasicHeaderRenderer": map[string]any{"title": tRuns(title)}},
		"contents": c}}
}

func tPage(visitor, cont string, shelves ...map[string]any) string {
	c := []any{}
	for _, s := range shelves {
		c = append(c, s)
	}
	sl := map[string]any{"contents": c}
	if cont != "" {
		sl["continuations"] = []any{map[string]any{"nextContinuationData": map[string]any{"continuation": cont}}}
	}
	root := map[string]any{"responseContext": map[string]any{"visitorData": visitor},
		"contents": map[string]any{"singleColumnBrowseResultsRenderer": map[string]any{"tabs": []any{map[string]any{"tabRenderer": map[string]any{
			"content": map[string]any{"sectionListRenderer": sl}}}}}}}
	b, _ := json.Marshal(root)
	return string(b)
}

func tSongs(prefix string, n int) []map[string]any {
	out := []map[string]any{}
	for i := 0; i < n; i++ {
		out = append(out, tSong(fmt.Sprintf("%s%09d", prefix, i), fmt.Sprintf("%s song %d", prefix, i), "Artist "+prefix))
	}
	return out
}

// ---- parsing

func TestParseMusicShelvesKeepsMusicDropsTheRest(t *testing.T) {
	js := tPage("VIS1", "CONT1",
		tShelf("Today's biggest hits",
			tSong("aaaaaaaaaaa", "Last Last", "Burna Boy"),
			tSong("bbbbbbbbbbb", "Calm Down", "Rema"),
			tSong("aaaaaaaaaaa", "Last Last", "Burna Boy"), // duplicate
			tBrowse("VLRDCLAK5uy_x", "Afro Hits", "Playlist \u2022 YouTube Music", "MUSIC_PAGE_TYPE_PLAYLIST"),
			tBrowse("MPREb_abc", "Love, Damini", "Album \u2022 Burna Boy", "MUSIC_PAGE_TYPE_ALBUM"),
			tBrowse("MPSPxyz", "A podcast", "Podcast \u2022 Someone", "MUSIC_PAGE_TYPE_PODCAST_SHOW_DETAIL_PAGE"),
		),
		tShelf("Podcasts to get you started", tSongs("p", 4)...),
		tShelf("Artists you may like", // mostly artists: not a music shelf
			tBrowse("UC1", "A", "Artist", "MUSIC_PAGE_TYPE_ARTIST"), tBrowse("UC2", "B", "Artist", "MUSIC_PAGE_TYPE_ARTIST"),
			tBrowse("UC3", "C", "Artist", "MUSIC_PAGE_TYPE_ARTIST"), tBrowse("UC4", "D", "Artist", "MUSIC_PAGE_TYPE_ARTIST"),
			tSong("ccccccccccc", "x", "y")),
		tShelf("Trending songs for you", tRow("ddddddddddd", "Choosin' Texas", "Ella Langley", "404M plays"),
			tRow("eeeeeeeeeee", "Ordinary", "Alex Warren", "1B plays"), tRow("fffffffffff", "Golden", "HUNTR/X", "")),
	)
	sh, cont, vis := ParseMusicShelves(js)
	if cont != "CONT1" || vis != "VIS1" {
		t.Fatalf("cont %q vis %q", cont, vis)
	}
	if len(sh) != 2 {
		t.Fatalf("want 2 shelves (hits, trending), got %d: %+v", len(sh), sh)
	}
	hits := sh[0]
	if hits.Title != "Today's biggest hits" || len(hits.Items) != 4 {
		t.Fatalf("hits: %q %d items %+v", hits.Title, len(hits.Items), hits.Items)
	}
	s0 := hits.Items[0]
	if s0.Source != "youtube" || s0.ID != "aaaaaaaaaaa" || s0.Author != "Burna Boy" || !s0.Square || s0.Extra["kind"] != "song" {
		t.Fatalf("song card: %+v", s0)
	}
	if !strings.HasSuffix(s0.Thumb, "=w544-h544-l90-rj") {
		t.Fatalf("cover not sized up: %s", s0.Thumb)
	}
	pl, al := hits.Items[2], hits.Items[3]
	if pl.Source != "ytmusic" || pl.Extra["kind"] != "playlist" || pl.Author != "YouTube Music" || al.Extra["kind"] != "album" || al.Author != "Burna Boy" {
		t.Fatalf("playlist / album cards: %+v %+v", pl, al)
	}
	tr := sh[1]
	if len(tr.Items) != 3 || tr.Items[0].Author != "Ella Langley" || tr.Items[0].Views != "404M plays" || tr.Items[2].Author != "HUNTR/X" {
		t.Fatalf("list rows: %+v", tr.Items)
	}
	if !strings.Contains(tr.Items[0].Thumb, "i.ytimg.com/vi/ddddddddddd") {
		t.Fatalf("row without art falls back to the video cover: %s", tr.Items[0].Thumb)
	}
	if hits.ID == "" || hits.ID == tr.ID {
		t.Fatalf("shelf ids: %q %q", hits.ID, tr.ID)
	}
}

func TestParseMusicGenresAndList(t *testing.T) {
	btn := func(name, params string) map[string]any {
		return map[string]any{"musicNavigationButtonRenderer": map[string]any{"buttonText": tRuns(name),
			"clickCommand": map[string]any{"browseEndpoint": map[string]any{"browseId": "FEmusic_moods_and_genres_category", "params": params}}}}
	}
	b, _ := json.Marshal(map[string]any{"grid": []any{btn("Chill", "p1"), btn("African", "p2"),
		map[string]any{"musicNavigationButtonRenderer": map[string]any{"buttonText": tRuns("Elsewhere"), "clickCommand": map[string]any{"browseEndpoint": map[string]any{"browseId": "FEother"}}}}}})
	g := ParseMusicGenres(string(b))
	if len(g) != 2 || g[0].Name != "Chill" || g[1].Params != "p2" {
		t.Fatalf("genres: %+v", g)
	}

	head := map[string]any{"musicResponsiveHeaderRenderer": map[string]any{"title": tRuns("Love, Damini"), "subtitle": tRuns("Album", " \u2022 ", "2022"),
		"straplineTextOne": tRuns("Burna Boy"), "thumbnail": tThumb("https://lh3.googleusercontent.com/album")}}
	rows := []any{head, tRow("11111111111", "Last Last", "", ""), tRow("22222222222", "Kilometre", "Burna Boy", ""), tRow("11111111111", "Last Last", "", "")}
	b, _ = json.Marshal(map[string]any{"contents": rows})
	l := ParseMusicList(string(b))
	if l.Title != "Love, Damini" || l.Author != "Burna Boy" || len(l.Items) != 2 {
		t.Fatalf("list: %+v", l)
	}
	if l.Items[0].Author != "Burna Boy" || !strings.Contains(l.Items[0].Thumb, "album=w544") {
		t.Fatalf("album track takes the album's artist and cover: %+v", l.Items[0])
	}
	if ParseMusicList("not json").Error == "" {
		t.Fatal("bad reply should say so")
	}
}

// ---- the music filter

func TestIsMusicVideo(t *testing.T) {
	cases := []struct {
		it   Item
		want bool
	}{
		{Item{Title: "Burna Boy - Last Last [Official Music Video]", Author: "Burna Boy", DurationSec: 172}, true},
		{Item{Title: "Calm Down", Author: "RemaVEVO", DurationSec: 239}, true},
		{Item{Title: "Kilometre", Author: "Burna Boy - Topic", DurationSec: 200}, true},
		{Item{Title: "Amapiano Mix 2026 | Kabza De Small", Author: "Piano Hub", DurationSec: 3492}, true},
		{Item{Title: "Lofi beats to study to", Author: "Chill Room", DurationSec: 10800}, true},
		{Item{Title: "Rema - Calm Down REACTION", Author: "Reacts", DurationSec: 600}, false},
		{Item{Title: "How to play Calm Down on piano (tutorial)", Author: "Keys", DurationSec: 500}, false},
		{Item{Title: "Burna Boy interview", Author: "Radio", DurationSec: 1500}, false},
		{Item{Title: "Calm Down #shorts", Author: "x", DurationSec: 30}, false},
		{Item{Title: "My week in Lusaka", Author: "Vlogs", DurationSec: 900}, false},
		{Item{Title: "Random 4 hour stream", Author: "Music Live", DurationSec: 4 * 3600}, false},
		{Item{Title: "Untitled", Author: "Someone", DurationSec: 200}, false},
	}
	for _, c := range cases {
		if got := IsMusicVideo(c.it); got != c.want {
			t.Errorf("IsMusicVideo(%q by %q, %ds) = %v, want %v", c.it.Title, c.it.Author, c.it.DurationSec, got, c.want)
		}
	}
}

func TestCleanMusicTitle(t *testing.T) {
	cases := [][4]string{
		{"Burna Boy - Last Last [Official Music Video]", "BurnaBoyVEVO", "Last Last", "Burna Boy"},
		{"Rema, Selena Gomez - Calm Down (Official Music Video)", "RemaVEVO", "Calm Down", "Rema, Selena Gomez"},
		{"Kilometre", "Burna Boy - Topic", "Kilometre", "Burna Boy"},
		{"Free Mind (Lyrics) | Tems", "Tems", "Free Mind", "Tems"},
		{"Sunday Worship (Official Audio)", "Yo Maps", "Sunday Worship", "Yo Maps"},
		{"Song (Visualizer)", "AdeleVEVO", "Song", "Adele"},
	}
	for _, c := range cases {
		s, a := CleanMusicTitle(c[0], c[1])
		if s != c[2] || a != c[3] {
			t.Errorf("CleanMusicTitle(%q, %q) = (%q, %q), want (%q, %q)", c[0], c[1], s, a, c[2], c[3])
		}
	}
}

func TestSearchShelfIsMusicOnly(t *testing.T) {
	vr := func(id, title, owner, length string) any {
		return map[string]any{"videoRenderer": map[string]any{"videoId": id, "title": tRuns(title), "ownerText": tRuns(owner), "lengthText": map[string]any{"simpleText": length}}}
	}
	b, _ := json.Marshal(map[string]any{"contents": []any{
		vr("aaaaaaaaaaa", "Burna Boy - Last Last [Official Music Video]", "BurnaBoyVEVO", "2:52"),
		vr("bbbbbbbbbbb", "Last Last REACTION", "React TV", "11:00"),
		vr("ccccccccccc", "Rema - Calm Down (Official Audio)", "Rema", "3:59"),
	}})
	sh := SearchShelf(string(b), "Afrobeats")
	if len(sh.Items) != 2 || sh.Items[0].Title != "Last Last" || sh.Items[0].Author != "Burna Boy" || !sh.Items[1].Square || sh.Items[1].Extra["kind"] != "song" {
		t.Fatalf("search shelf: %+v", sh.Items)
	}
	if !strings.HasSuffix(sh.Items[0].Thumb, "/aaaaaaaaaaa/hqdefault.jpg") {
		t.Fatalf("thumb %s", sh.Items[0].Thumb)
	}
}

// ---- paging

type fakeYT struct {
	mu       sync.Mutex
	calls    []string
	ytmFail  bool
	srchFail bool
}

func (f *fakeYT) install(t *testing.T) {
	resetMusicCache()
	oldP, oldS := ytmPost, musicSearch
	t.Cleanup(func() { ytmPost, musicSearch = oldP, oldS; resetMusicCache() })
	ytmPost = func(endpoint string, body map[string]any, visitor string) (string, error) {
		f.mu.Lock()
		key := fmt.Sprint(body["browseId"], "|", body["continuation"], "|", body["params"], "|", visitor)
		f.calls = append(f.calls, key)
		fail := f.ytmFail
		f.mu.Unlock()
		if fail {
			return "", errors.New("YouTube Music answered 403")
		}
		switch {
		case body["browseId"] == "FEmusic_home":
			return tPage("VIS", "C1", tShelf("Hits", tSongs("h", 6)...), tShelf("Throwbacks", tSongs("t", 5)...)), nil
		case body["continuation"] == "C1":
			return tPage("", "C2", tShelf("Song mixes", tSongs("m", 8)...), tShelf("Podcast picks", tSongs("x", 4)...)), nil
		case body["continuation"] == "C2":
			return tPage("", "", tShelf("New releases", tSongs("n", 4)...), tShelf("Pump it up", tSongs("u", 4)...)), nil
		case body["browseId"] == "FEmusic_moods_and_genres":
			btn := func(name string) any {
				return map[string]any{"musicNavigationButtonRenderer": map[string]any{"buttonText": tRuns(name),
					"clickCommand": map[string]any{"browseEndpoint": map[string]any{"browseId": "FEmusic_moods_and_genres_category", "params": "g-" + name}}}}
			}
			b, _ := json.Marshal(map[string]any{"x": []any{btn("Chill"), btn("African"), btn("Jazz")}})
			return string(b), nil
		case body["browseId"] == "FEmusic_moods_and_genres_category":
			g := strings.TrimPrefix(fmt.Sprint(body["params"]), "g-")
			return tPage("", "", tShelf("Featured playlists", tSongs(g[:1], 5)...), tShelf(g+" classics", tSongs(g[:2], 5)...)), nil
		}
		return "", fmt.Errorf("unexpected call %s", key)
	}
	musicSearch = func(q, cont string) (string, error) {
		f.mu.Lock()
		f.calls = append(f.calls, "search|"+q)
		fail := f.srchFail
		f.mu.Unlock()
		if fail {
			return "", errors.New("offline")
		}
		c := []any{}
		for i := 0; i < 5; i++ {
			c = append(c, map[string]any{"videoRenderer": map[string]any{"videoId": fmt.Sprintf("s%010d", i), "title": tRuns(fmt.Sprintf("Artist - %s %d (Official Audio)", q, i)),
				"ownerText": tRuns("ArtistVEVO"), "lengthText": map[string]any{"simpleText": "3:30"}}})
		}
		c = append(c, map[string]any{"videoRenderer": map[string]any{"videoId": "rrrrrrrrrrr", "title": tRuns("reaction video"), "ownerText": tRuns("x"), "lengthText": map[string]any{"simpleText": "9:00"}}})
		b, _ := json.Marshal(map[string]any{"contents": c})
		return string(b), nil
	}
}

func (f *fakeYT) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

func titles(f MusicFeed) string {
	t := []string{}
	for _, s := range f.Shelves {
		t = append(t, s.Title)
	}
	return strings.Join(t, ", ")
}

func TestMusicHomePagesThroughHomeGenresThenSearch(t *testing.T) {
	fy := &fakeYT{}
	fy.install(t)

	p1 := MusicHomePage("")
	if p1.Error != "" || p1.From != "ytmusic" {
		t.Fatalf("first page: %+v", p1)
	}
	// the first page fills the screen: home + its continuations until 5 shelves (podcasts dropped)
	if got := titles(p1); got != "Hits, Throwbacks, Song mixes, New releases, Pump it up" {
		t.Fatalf("first page shelves: %s", got)
	}
	if p1.Next == "" {
		t.Fatal("no next page")
	}
	if c := decodeCursor(p1.Next); c.S != "genre" || c.V != "VIS" || c.G != 0 {
		t.Fatalf("after home comes Moods & genres with the visitor id: %+v", c)
	}
	// the continuation carried the visitor id
	for _, c := range fy.calls {
		if strings.Contains(c, "|C1|") && !strings.HasSuffix(c, "|VIS") {
			t.Fatalf("continuation without visitor id: %s", c)
		}
	}

	// cached: same answer, no calls
	before := fy.n()
	if again := MusicHomePage(""); !again.Cached || titles(again) != titles(p1) || fy.n() != before {
		t.Fatalf("first page should come from memory the second time (calls %d→%d)", before, fy.n())
	}

	p2 := MusicHomePage(p1.Next)
	if got := titles(p2); got != "Chill: Featured playlists, Chill classics, African: Featured playlists, African classics" {
		t.Fatalf("genre page: %s", got)
	}
	if p2.Shelves[1].Subtitle != "Chill" {
		t.Fatalf("genre shelves say their genre: %+v", p2.Shelves[1])
	}
	p3 := MusicHomePage(p2.Next)
	if got := titles(p3); !strings.HasPrefix(got, "Jazz: Featured playlists, Jazz classics") {
		t.Fatalf("last genre page: %s", got)
	}
	// genres run out → music searches, which never end
	next := p3.Next
	if strings.Contains(titles(p3), "Top hits") {
		next = p3.Next
	} else {
		p4 := MusicHomePage(next)
		if p4.From != "search" || !strings.Contains(titles(p4), "Top hits right now") {
			t.Fatalf("after the genres: %s (%s)", titles(p4), p4.From)
		}
		for _, it := range p4.Shelves[0].Items {
			if it.ID == "rrrrrrrrrrr" {
				t.Fatal("a non-music search result got through")
			}
		}
		next = p4.Next
	}
	seenTitles := map[string]bool{}
	for i := 0; i < len(musicSeeds); i++ { // well past one pass over the seeds
		p := MusicHomePage(next)
		if p.Error != "" || len(p.Shelves) == 0 || p.Next == "" || p.Next == next {
			t.Fatalf("search page %d: %+v", i, p)
		}
		for _, s := range p.Shelves {
			if seenTitles[s.Title] {
				t.Fatalf("shelf %q repeated: later passes should add a word", s.Title)
			}
			seenTitles[s.Title] = true
		}
		next = p.Next
	}
}

func TestMusicHomeFallsBackToSearchAndRetriesWhenOffline(t *testing.T) {
	fy := &fakeYT{ytmFail: true}
	fy.install(t)
	p := MusicHomePage("")
	if p.Error != "" || p.From != "search" || len(p.Shelves) < MusicFirstShelves {
		t.Fatalf("YouTube Music down → search shelves: %+v", titles(p))
	}

	fy2 := &fakeYT{ytmFail: true, srchFail: true}
	fy2.install(t)
	p = MusicHomePage("")
	if p.Error == "" || len(p.Shelves) != 0 {
		t.Fatalf("all down should say so: %+v", p)
	}
	if c := decodeCursor(p.Next); c.S != "seed" || c.G != 0 {
		t.Fatalf("offline keeps the cursor so a retry starts where it failed: %+v", c)
	}
	if fy2.n() > 4 {
		t.Fatalf("offline shouldn't spin through every seed: %d calls", fy2.n())
	}
	// errors aren't cached: back online, the same call works
	fy2.mu.Lock()
	fy2.ytmFail, fy2.srchFail = false, false
	fy2.mu.Unlock()
	if p = MusicHomePage(""); p.Error != "" || p.Cached {
		t.Fatalf("after reconnect: %+v", p)
	}
}

func TestMusicCursorAndSeeds(t *testing.T) {
	c := musicCursor{S: "home", T: "tok/+=", V: "vis", G: 3}
	if d := decodeCursor(c.encode()); d != c {
		t.Fatalf("round trip: %+v", d)
	}
	if d := decodeCursor("%%%garbage"); d.S != "home" {
		t.Fatalf("garbage cursor starts over: %+v", d)
	}
	t0, q0 := seedQuery(0)
	t1, q1 := seedQuery(len(musicSeeds))
	if t0 == t1 || q0 == q1 || !strings.HasPrefix(t1, t0) {
		t.Fatalf("second pass differs: %q/%q vs %q/%q", t0, q0, t1, q1)
	}
}

func TestMusicListPage(t *testing.T) {
	resetMusicCache()
	old := ytmPost
	t.Cleanup(func() { ytmPost = old; resetMusicCache() })
	var got []string
	ytmPost = func(endpoint string, body map[string]any, visitor string) (string, error) {
		got = append(got, fmt.Sprint(body["browseId"]))
		b, _ := json.Marshal(map[string]any{"c": []any{tRow("11111111111", "One", "A", ""), tRow("22222222222", "Two", "B", "")}})
		return string(b), nil
	}
	l := MusicListPage("RDCLAK5uy_x")
	if l.Error != "" || len(l.Items) != 2 || got[0] != "VLRDCLAK5uy_x" {
		t.Fatalf("list: %+v (calls %v)", l, got)
	}
	MusicListPage("VLRDCLAK5uy_x")
	if len(got) != 1 {
		t.Fatalf("second open should be cached: %v", got)
	}
	if MusicListPage(" ").Error == "" {
		t.Fatal("empty id")
	}
}
