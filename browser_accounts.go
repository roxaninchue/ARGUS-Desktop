package main

// Site accounts in the built-in browser (account-migration, the owner, 14 Dec 2026). A sign-in made in the browser
// used to live only in its profile's cookies and password store, so a throwaway profile took it along when it went.
// Now the browser notices the sign-in and offers to keep the account in Argus's vault (internal/vault accounts.go):
//
//   - Watching. While the user has the browser (the Browser view is on screen and Argus isn't driving it), a small
//     script in the page notes a sign-in form being submitted: the username and the password, typed or filled by
//     the browser's own password store. A sign-in split over two pages (the email, then the password) is joined.
//     A "Sign in with Google/GitHub/…" round trip that lands back on the site is noted too. Only https pages (or
//     this computer) count, and only the page's own host.
//   - Offering. What was seen waits in memory (vault.Captures, ten minutes) and the bar shows a small key
//     indicator. Nothing is saved until the user clicks it; ignoring it is fine. A password the vault already holds
//     for that host and username is never offered again.
//   - Saving. A click on a sign-in whose host and username are already saved updates the password silently. Anything
//     else opens the secure form with the username filled in and the password already held (nothing to re-type),
//     plus the 2FA method and an account name; when the site has an account under another username, the form asks
//     update it, keep the old one, or save both. Writes only happen here, from the user.
//   - Filling. The key menu lists the saved accounts for the page's host; picking one types it into the page's
//     sign-in form. The browser reads an account only for its own host (vault.FillAccount) and never writes one.
//   - Profiles. The account is in the vault, not the profile: deleting a profile, throwaway or named, leaves it.
//
// Values never reach the model, a trace or a log: the page's answer is read here and handed straight to the vault.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// accountCaps are the sign-ins waiting for the user's click.
var accountCaps = &vault.Captures{}

// accountKey names the page's watcher (fresh each run, so a page can't guess it ahead of time).
var accountKey = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "__argus_acct_" + hex.EncodeToString(b)
}()

// accountWatchJS installs the watcher once per document and hands over (and forgets) the last sign-in it saw. It
// keeps that in sessionStorage for a minute so a form that navigates away on submit is still read on the next page of
// the same site. Nothing on the page changes.
func accountWatchJS() string {
	return fmt.Sprintf(`(() => {
 const K = %q, SK = K + "_s";
 if (!window[K]) {
  const vis = el => { const r = el.getBoundingClientRect(), cs = getComputedStyle(el); return r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none"; };
  const typed = new WeakSet();
  const userField = (scope, pw) => {
   const ins = [...scope.querySelectorAll("input")].filter(el => !el.disabled && vis(el) && ["text", "email", "tel"].includes((el.getAttribute("type") || "text").toLowerCase()));
   const ac = ins.find(el => /username|email/.test((el.getAttribute("autocomplete") || "").toLowerCase()));
   if (ac) return ac;
   let best = null;
   for (const el of ins) if (!pw || (el.compareDocumentPosition(pw) & Node.DOCUMENT_POSITION_FOLLOWING)) best = el;
   return best;
  };
  const put = r => { try { sessionStorage.setItem(SK, JSON.stringify(r)); } catch (e) {} };
  const grab = form => {
   const scope = form || document;
   const pws = [...scope.querySelectorAll("input[type=password]")].filter(el => !el.disabled && vis(el) && el.value);
   const uf = userField(scope, pws[0]);
   const u = uf && uf.value ? uf.value.trim().slice(0, 200) : "";
   if (!pws.length) { if (u) put({ u, p: "", step: "user", host: location.host, at: Date.now() }); return; }
   const pw = pws.find(el => /new-password/.test(el.getAttribute("autocomplete") || "")) || pws[0];
   put({ u, p: pw.value, step: "submit", auto: !typed.has(pw), host: location.host, at: Date.now() });
  };
  document.addEventListener("input", e => { if (e.isTrusted && e.target && e.target.type === "password") typed.add(e.target); }, true);
  document.addEventListener("submit", e => grab(e.target), true);
  document.addEventListener("click", e => { const b = e.target && e.target.closest && e.target.closest("button, input[type=submit], [role=button]"); if (b) grab(b.form || b.closest("form")); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Enter" && e.target && e.target.tagName === "INPUT") grab(e.target.form); }, true);
  Object.defineProperty(window, K, { value: true, enumerable: false, configurable: false });
 }
 let r = null;
 try { r = JSON.parse(sessionStorage.getItem(SK) || "null"); if (r) sessionStorage.removeItem(SK); } catch (e) {}
 if (r && !(Date.now() - r.at < 60000)) r = null;
 return { url: location.href, r };
})()`, accountKey)
}

// accountSeen is what the watcher hands over.
type accountSeen struct {
	URL string `json:"url"`
	R   *struct {
		U    string `json:"u"`
		P    string `json:"p"`
		Step string `json:"step"`
		Auto bool   `json:"auto"`
		Host string `json:"host"`
	} `json:"r"`
}

// accountWatch is the watcher's memory between ticks.
var accountWatch = struct {
	sync.Mutex
	started  bool
	lastURL  map[string]string // tab id -> the URL it showed last tick
	user     map[string]accountUser
	lastSent string
}{lastURL: map[string]string{}, user: map[string]accountUser{}}

type accountUser struct {
	name string
	at   time.Time
}

// Hooks for tests.
var (
	accountEvalHook func(js string) (accountSeen, error)
	accountPageHook func() (tab, url, profile string, userHas bool)
	accountFillHook func(js string) error
)

// accountTick is how often the watcher looks.
var accountTick = 1200 * time.Millisecond

// startAccountWatch starts the watcher once (the Browser view opened).
func (a *App) startAccountWatch() {
	accountWatch.Lock()
	if accountWatch.started {
		accountWatch.Unlock()
		return
	}
	accountWatch.started = true
	accountWatch.Unlock()
	go func() {
		t := time.NewTicker(accountTick)
		defer t.Stop()
		for range t.C {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			a.accountStep(ctx)
			cancel()
		}
	}()
}

// accountPage is the tab in front, its URL and profile, and whether the user has the browser (the view is on
// screen and Argus isn't driving it).
func accountPage() (tab, u, profile string, userHas bool) {
	if accountPageHook != nil {
		return accountPageHook()
	}
	b := hostBrowser
	b.mu.Lock()
	viewing := b.viewing
	b.mu.Unlock()
	if !viewing {
		return "", "", "", false
	}
	v := b.view()
	if v.Driving && !v.Taken {
		return "", "", "", false
	}
	for _, t := range v.Tabs {
		if t.ID == v.Current {
			return t.ID, firstNonEmpty(v.URL, t.URL), t.Profile, true
		}
	}
	return v.Current, v.URL, "", true
}

// accountEval runs js in the tab in front.
func accountEval(ctx context.Context, js string, out any) error {
	if nb := activeNativeBrowser(); nb != nil {
		return nativeEvalJSON(ctx, nb, js, out)
	}
	c := hostBrowser.castConn()
	if c == nil {
		return fmt.Errorf("no page")
	}
	return c.eval(ctx, js, out)
}

// accountStep is one look at the page.
func (a *App) accountStep(ctx context.Context) {
	tab, pageURL, profile, userHas := accountPage()
	if !userHas || pageURL == "" {
		return
	}
	v := a.secrets()
	if v.Locked != nil && v.Locked() {
		return
	}
	// A "Sign in with …" round trip: the tab was on the provider and is back on a site.
	accountWatch.Lock()
	prev := accountWatch.lastURL[tab]
	accountWatch.lastURL[tab] = pageURL
	accountWatch.Unlock()
	changed := false
	if host, provider, ok := oauthReturn(prev, pageURL); ok {
		if _, ok := accountCaps.Offer(v, vault.Capture{Kind: vault.CaptureOAuth, Host: host, Provider: provider, Profile: profile}, ""); ok {
			changed = true
		}
	}
	if vault.SecureOrigin(pageURL) {
		var seen accountSeen
		var err error
		if accountEvalHook != nil {
			seen, err = accountEvalHook(accountWatchJS())
		} else {
			err = accountEval(ctx, accountWatchJS(), &seen)
		}
		if err == nil && seen.R != nil {
			if a.accountSeenOne(v, seen, profile) {
				changed = true
			}
		}
		if seen.R != nil {
			seen.R.P = "" // the copy is dropped as soon as the vault has what it needs
		}
	}
	a.emitAccountCaptures(pageURL, changed)
}

// accountSeenOne turns what the page saw into a capture. A username alone (the first page of a two-page sign-in) is
// kept for five minutes to join the password that follows.
func (a *App) accountSeenOne(v *vault.Vault, seen accountSeen, profile string) bool {
	r := seen.R
	host := vault.AccountHost(seen.URL)
	if host == "" || vault.AccountHost(r.Host) != host || !vault.SecureOrigin(seen.URL) {
		return false // only the page's own host, on a secure page
	}
	now := time.Now()
	accountWatch.Lock()
	defer accountWatch.Unlock()
	if r.Step == "user" || r.P == "" {
		if r.U != "" {
			accountWatch.user[host] = accountUser{name: r.U, at: now}
		}
		return false
	}
	user := r.U
	if pu, ok := accountWatch.user[host]; ok && now.Sub(pu.at) < 5*time.Minute {
		if user == "" {
			user = pu.name
		}
		delete(accountWatch.user, host)
	}
	_, ok := accountCaps.Offer(v, vault.Capture{Kind: vault.CapturePassword, Host: host, Username: user, Profile: profile, Autofilled: r.Auto}, r.P)
	return ok
}

// emitAccountCaptures tells the Browser view what waits for the page's host (only when that changed).
func (a *App) emitAccountCaptures(pageURL string, force bool) {
	host := vault.AccountHost(pageURL)
	list := accountCaps.List(host)
	ids := make([]string, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	key := host + "|" + strings.Join(ids, ",")
	accountWatch.Lock()
	same := key == accountWatch.lastSent
	accountWatch.lastSent = key
	accountWatch.Unlock()
	if same && !force {
		return
	}
	if a != nil && a.ctx != nil {
		emit(a.ctx, "account_captures", map[string]any{"host": host, "captures": list})
	}
}

// oauthProviders: a sign-in page of a provider, by host, and the path it must have when the host is also an
// ordinary site (github.com is both).
var oauthProviders = []struct {
	host, path, name string
}{
	{"accounts.google.com", "", "google"},
	{"github.com", "/login", "github"},
	{"gitlab.com", "/oauth", "gitlab"},
	{"login.microsoftonline.com", "", "microsoft"},
	{"login.live.com", "", "microsoft"},
	{"appleid.apple.com", "", "apple"},
	{"www.facebook.com", "/dialog/oauth", "facebook"},
	{"facebook.com", "/dialog/oauth", "facebook"},
	{"discord.com", "/oauth2", "discord"},
	{"slack.com", "/openid", "slack"},
	{"auth.atlassian.com", "", "atlassian"},
}

func oauthProviderOf(u *url.URL) string {
	h := strings.ToLower(u.Hostname())
	for _, p := range oauthProviders {
		if h != p.host {
			continue
		}
		if p.path == "" || strings.HasPrefix(u.Path, p.path) || strings.Contains(u.Path, p.path) {
			return p.name
		}
	}
	return ""
}

// oauthReturn reports a "Sign in with <provider>" round trip: the tab was on a provider's sign-in page and now shows
// another site, on a secure page. It returns that site's host and the provider.
func oauthReturn(prev, cur string) (host, provider string, ok bool) {
	if prev == "" || cur == "" || prev == cur {
		return "", "", false
	}
	pu, err1 := url.Parse(prev)
	cu, err2 := url.Parse(cur)
	if err1 != nil || err2 != nil || !vault.SecureOrigin(cur) {
		return "", "", false
	}
	provider = oauthProviderOf(pu)
	if provider == "" || oauthProviderOf(cu) != "" {
		return "", "", false
	}
	host = vault.AccountHost(cur)
	ph := vault.AccountHost(prev)
	if host == "" || host == ph || strings.HasSuffix(host, "."+ph) || strings.HasSuffix(ph, "."+host) {
		return "", "", false // still on the provider (github.com/login -> github.com)
	}
	switch provider { // the provider's own family signing in to itself (YouTube via Google) is not a site account
	case "google":
		if strings.HasSuffix(host, "google.com") || strings.HasSuffix(host, "youtube.com") || strings.HasSuffix(host, "gmail.com") {
			return "", "", false
		}
	case "microsoft":
		if strings.HasSuffix(host, "microsoft.com") || strings.HasSuffix(host, "live.com") || strings.HasSuffix(host, "office.com") {
			return "", "", false
		}
	}
	return host, provider, true
}

// ---------------- Wails bindings: the Browser view's key indicator ----------------

// AccountCaptures is what waits for host ("" = every site).
func (a *App) AccountCaptures(host string) []vault.Capture { return accountCaps.List(host) }

// AccountCaptureDismiss drops a waiting sign-in (the user closed it).
func (a *App) AccountCaptureDismiss(id string) {
	accountCaps.Dismiss(id)
	_, u, _, _ := accountPage()
	a.emitAccountCaptures(u, true)
}

// AccountSaveResult is what a click on the indicator did: the account was updated silently, or here is the secure
// form to show.
type AccountSaveResult struct {
	Outcome string         `json:"outcome,omitempty"` // updated
	Account *vault.Account `json:"account,omitempty"`
	Form    *vault.Form    `json:"form,omitempty"`
	Error   string         `json:"error,omitempty"`
}

// AccountCaptureSave is the user's click on a waiting sign-in.
func (a *App) AccountCaptureSave(id string) AccountSaveResult {
	v := a.secrets()
	if v.Locked != nil && v.Locked() {
		return AccountSaveResult{Error: vault.ErrLocked.Error() + "."}
	}
	c, ok := accountCaps.Get(id)
	if !ok {
		return AccountSaveResult{Error: vault.ErrCaptureGone.Error()}
	}
	defer func() { _, u, _, _ := accountPage(); a.emitAccountCaptures(u, true) }()
	if c.Kind == vault.CapturePassword && c.Known == vault.KnownSame {
		acct, outcome, err := accountCaps.SaveCapture(v, id, vault.ModeAsk, "", nil)
		if err == nil {
			return AccountSaveResult{Outcome: outcome, Account: &acct}
		}
		// fall through to the form (the account changed meanwhile)
	}
	f, err := a.forms().NewCaptureForm(accountCaps, id)
	if err != nil {
		return AccountSaveResult{Error: err.Error()}
	}
	f.Agent = "user"
	a.forms().Open(f)
	return AccountSaveResult{Form: &f}
}

// AccountsForPage is the accounts saved for the host of the page in front.
func (a *App) AccountsForPage() []vault.Account {
	_, u, _, _ := accountPage()
	if u == "" {
		u = "https://" + browserHost()
	}
	out := a.secrets().Accounts(vault.AccountHost(u))
	if out == nil {
		out = []vault.Account{}
	}
	return out
}

// Accounts is every saved site account (Settings).
func (a *App) Accounts() []vault.Account {
	out := a.secrets().AllAccounts()
	if out == nil {
		out = []vault.Account{}
	}
	return out
}

// accountFillJS types user and pass into the page's visible sign-in fields (the username one only when the page
// has it) and tells the page they changed.
func accountFillJS(user, pass string) string {
	uj, _ := json.Marshal(user)
	pj, _ := json.Marshal(pass)
	return `(() => {
 const U = ` + string(uj) + `, P = ` + string(pj) + `;
 const vis = el => { const r = el.getBoundingClientRect(), cs = getComputedStyle(el); return r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none"; };
 const set = (el, v) => { const d = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value"); d.set.call(el, v); el.dispatchEvent(new Event("input", { bubbles: true })); el.dispatchEvent(new Event("change", { bubbles: true })); };
 const pw = [...document.querySelectorAll("input[type=password]")].find(el => !el.disabled && vis(el));
 const scope = (pw && pw.form) || document;
 const ins = [...scope.querySelectorAll("input")].filter(el => !el.disabled && vis(el) && ["text", "email", "tel"].includes((el.getAttribute("type") || "text").toLowerCase()));
 const uf = ins.find(el => /username|email/.test((el.getAttribute("autocomplete") || "").toLowerCase())) || ins.find(el => !pw || (el.compareDocumentPosition(pw) & Node.DOCUMENT_POSITION_FOLLOWING));
 let n = 0;
 if (uf && U) { set(uf, U); n++; }
 if (pw && P) { set(pw, P); n++; }
 return n;
})()`
}

// AccountFill types a saved account into the sign-in form of the page in front ("" = done). Only on that
// account's own host, on a secure page, while the user has the browser.
func (a *App) AccountFill(id string) string {
	_, u, _, userHas := accountPage()
	if !userHas {
		return "Argus is using the browser. Take over first."
	}
	if !vault.SecureOrigin(u) {
		return "Saved accounts are only filled in on secure (https) pages."
	}
	host := vault.AccountHost(u)
	pu, _ := url.Parse(u)
	if pu != nil {
		host = strings.ToLower(pu.Hostname())
	}
	user, pass, err := a.secrets().FillAccount(id, host)
	if err != nil {
		return errText(err)
	}
	js := accountFillJS(user, pass)
	user, pass = "", ""
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var n int
	if accountFillHook != nil {
		err = accountFillHook(js)
		n = 1
	} else {
		err = accountEval(ctx, js, &n)
	}
	if err != nil {
		return "Couldn't fill this page: " + a.scrubSecrets(err.Error())
	}
	if n == 0 {
		return "This page has no sign-in form to fill."
	}
	return ""
}

// ---------------- importing a password export (Settings › Secrets) ----------------

// AccountImportResult is what an import did, or why it didn't run.
type AccountImportResult struct {
	vault.ImportResult
	Cancelled bool   `json:"cancelled,omitempty"`
	Error     string `json:"error,omitempty"`
}

// accountImportPick replaces the file picker in tests.
var accountImportPick func() string

// AccountImport asks for a browser's or password manager's CSV export and keeps every login in it as a site account
// (vault.ImportAccounts). The file is read once; nothing of it is kept.
func (a *App) AccountImport() AccountImportResult {
	v := a.secrets()
	if v.Locked != nil && v.Locked() {
		return AccountImportResult{Error: vault.ErrLocked.Error() + "."}
	}
	var p string
	if accountImportPick != nil {
		p = accountImportPick()
	} else {
		var err error
		p, err = wr.OpenFileDialog(a.ctx, wr.OpenDialogOptions{Title: "Import passwords (a CSV export from your browser or password manager)",
			Filters: []wr.FileFilter{{DisplayName: "Password export (csv)", Pattern: "*.csv"}}})
		if err != nil {
			return AccountImportResult{Error: err.Error()}
		}
	}
	if p == "" {
		return AccountImportResult{Cancelled: true}
	}
	f, err := os.Open(p)
	if err != nil {
		return AccountImportResult{Error: "Couldn't open that file: " + err.Error()}
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 16<<20 {
		return AccountImportResult{Error: "That file is too big to be a password export."}
	}
	rows, skipped, err := vault.ParsePasswordCSV(f)
	if err != nil {
		return AccountImportResult{Error: err.Error()}
	}
	res, err := v.ImportAccounts(rows, skipped)
	if err != nil {
		return AccountImportResult{Error: err.Error()}
	}
	return AccountImportResult{ImportResult: res}
}
