package main

// Unreleased (Finn, 12 Dec 2026, a screenshot of `perch login github` run by Argus: the CLI couldn't open a browser
// from inside the app, so the turn went digging through the CLI's code for the link). A command Argus starts that
// keeps running as a job and has printed a sign-in page (a CLI login waiting for its callback) gets that page opened in
// Argus's browser, beside the chat, once per job. The callback such a login waits on is on this computer
// (127.0.0.1:<port>), which Argus's browser reaches. run_shell's result says the page is open.

import (
	"net/url"
	"regexp"
	"strings"
	"sync"
)

var linkRe = regexp.MustCompile(`https?://[^\s"'<>()\[\]]+`)

// signInWords: a page whose path or query says it signs in, authorises a device or hands a code back.
var signInWords = regexp.MustCompile(`(?i)(?:^|[/_.?&=-])(?:auth|oauth2?|login|log-in|signin|sign-in|sign_in|authori[sz]e|device|activate|sso|cli-auth|consent)(?:$|[/_.?&=-])`)

// signInURL is the first sign-in page in a command's output ("" if none). A page on this computer is not one: that
// is the callback the CLI listens on, not the page to open.
func signInURL(out string) string {
	for _, raw := range linkRe.FindAllString(out, 20) {
		raw = strings.TrimRight(raw, ".,;:!?")
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		h := strings.ToLower(u.Hostname())
		if h == "localhost" || h == "0.0.0.0" || strings.HasPrefix(h, "127.") || h == "::1" {
			continue
		}
		if signInWords.MatchString(u.EscapedPath()) || signInWords.MatchString(u.RawQuery) {
			return raw
		}
	}
	return ""
}

var signInOpened = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// openSignIn opens a job's sign-in page in Argus's browser, once per job. It returns the page it opened, or "".
func (a *App) openSignIn(owner string, id int, out string) string {
	u := signInURL(out)
	if u == "" {
		return ""
	}
	k := jobKey(owner, id)
	signInOpened.Lock()
	done := signInOpened.m[k]
	signInOpened.m[k] = true
	signInOpened.Unlock()
	if done {
		return ""
	}
	if signInOpenHook != nil {
		signInOpenHook(u)
	} else if a.ctx != nil {
		emit(a.ctx, "browser_open_link", map[string]any{"url": u})
	}
	return u
}

// signInOpenHook lets tests see the page opened; nil in the app.
var signInOpenHook func(u string)
