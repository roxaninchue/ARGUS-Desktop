package media

// Live check of Music Home against YouTube Music. Off unless ARGUS_LIVE_MUSIC=1:
//   ARGUS_LIVE_MUSIC=1 go test -run TestMusicHomeLive -v ./internal/media

import (
	"os"
	"testing"
)

func TestMusicHomeLive(t *testing.T) {
	if os.Getenv("ARGUS_LIVE_MUSIC") != "1" {
		t.Skip("set ARGUS_LIVE_MUSIC=1 to call YouTube Music")
	}
	resetMusicCache()
	next, shelves, songs, lists := "", 0, 0, 0
	listID := ""
	for page := 0; page < 8; page++ {
		f := MusicHomePage(next)
		if f.Error != "" {
			t.Fatalf("page %d: %s", page, f.Error)
		}
		for _, s := range f.Shelves {
			shelves++
			t.Logf("page %d [%s] %s (%d) e.g. %s / %s", page, f.From, s.Title, len(s.Items), s.Items[0].Title, s.Items[0].Author)
			for _, it := range s.Items {
				if it.Source == "youtube" {
					songs++
				} else {
					lists++
					if listID == "" {
						listID = it.ID
					}
				}
			}
		}
		if f.Next == "" {
			t.Fatal("the feed ended")
		}
		next = f.Next
	}
	if shelves < 5 || songs+lists < 30 {
		t.Fatalf("too little: %d shelves, %d songs, %d playlists", shelves, songs, lists)
	}
	if listID != "" {
		tr := MusicListPage(listID)
		if tr.Error != "" || len(tr.Items) == 0 {
			t.Fatalf("list %s: %q, %d songs", listID, tr.Error, len(tr.Items))
		}
		t.Logf("list %s: %s by %s, %d songs, first %s / %s", listID, tr.Title, tr.Author, len(tr.Items), tr.Items[0].Title, tr.Items[0].Author)
	}
}

func TestMusicSeedsLive(t *testing.T) {
	if os.Getenv("ARGUS_LIVE_MUSIC") != "1" {
		t.Skip("set ARGUS_LIVE_MUSIC=1 to call YouTube")
	}
	f, nc, err := musicStep(musicCursor{S: "seed"})
	if err != nil || len(f.Shelves) == 0 || nc.G != MusicSeedsPerPage {
		t.Fatalf("seeds: %v, %d shelves, next %+v", err, len(f.Shelves), nc)
	}
	for _, s := range f.Shelves {
		for _, it := range s.Items {
			t.Logf("%s | %s | %s | %ds", s.Title, it.Title, it.Author, it.DurationSec)
		}
	}
}
