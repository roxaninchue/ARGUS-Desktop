package main

// A live server for checking the viewer in real browser engines (ci/viewer_live.py): the real Go side (ViewerOpen,
// ViewerDoc, ViewerArchive and the /argus/view/ route) behind plain HTTP, with frontend/dist as the page. The Wails
// bridge is the only part replaced: the page's App calls come in as POST /__api/<Method> with the arguments as a JSON
// array. Runs only when ARGUS_VIEWER_LIVE names an address; it serves until the process is killed.

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestViewerLiveServer(t *testing.T) {
	addr := os.Getenv("ARGUS_VIEWER_LIVE")
	if addr == "" {
		t.Skip("set ARGUS_VIEWER_LIVE=127.0.0.1:port to serve the viewer for ci/viewer_live.py")
	}
	a := &App{}
	api := func(w http.ResponseWriter, r *http.Request) {
		var args []string
		_ = json.NewDecoder(r.Body).Decode(&args)
		arg := func(i int) string {
			if i < len(args) {
				return args[i]
			}
			return ""
		}
		var out any
		switch strings.TrimPrefix(r.URL.Path, "/__api/") {
		case "ViewerOpen":
			out = a.ViewerOpen(arg(0))
		case "ViewerOpenReply":
			out = a.ViewerOpenReply(arg(0))
		case "ViewerDoc":
			out = a.ViewerDoc(arg(0), arg(1))
		case "ViewerArchive":
			out = a.ViewerArchive(arg(0))
		case "ViewerPlayable":
			out = a.ViewerPlayable(arg(0))
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/__api/", api)
	mux.Handle("/", viewHandler(http.FileServer(http.Dir("frontend/dist"))))
	t.Logf("viewer live on http://%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		t.Fatal(err)
	}
}
