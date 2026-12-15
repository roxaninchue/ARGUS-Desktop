package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func resetCoop(t *testing.T) {
	t.Helper()
	coop.mu.Lock()
	coop.taken, coop.userAt, coop.pageAt, coop.working, coop.lastAct, coop.actFrom = nil, nil, nil, nil, nil, nil
	coopInit()
	coop.mu.Unlock()
	old := coopIdle
	t.Cleanup(func() { coopIdle = old; coopRouteHook = nil; coopWaitHook = nil })
}

// Take over is per tab: a step in the taken tab waits until Hand back, and goes on at once then.
func TestCoopTakeOverWaitsUntilHandBack(t *testing.T) {
	resetCoop(t)
	coopSetTaken("7", true)
	if in, until := coopUserIn("7"); !in || !until.IsZero() {
		t.Fatal("a taken tab isn't the user's until hand back")
	}
	if coopUserActive("8") {
		t.Fatal("another tab counts as the user's")
	}
	var said []string
	done := make(chan time.Duration, 1)
	go func() {
		d, _ := coopWait(context.Background(), "7", func(s string) { said = append(said, s) })
		done <- d
	}()
	select {
	case <-done:
		t.Fatal("the step went on in a taken tab")
	case <-time.After(150 * time.Millisecond):
	}
	coopSetTaken("7", false)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hand back didn't release the step")
	}
	if len(said) != 1 || !strings.Contains(said[0], "Hand it back") {
		t.Fatalf("status: %q", said)
	}
	// a step in another tab never waited
	if d, err := coopWait(context.Background(), "8", nil); err != nil || d > 50*time.Millisecond {
		t.Fatalf("other tab waited %s %v", d, err)
	}
	// Stop ends a wait
	coopSetTaken("7", true)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := coopWait(ctx, "7", nil); err == nil {
		t.Fatal("a stopped wait returned no error")
	}
}

// Touching a tab pauses Argus in it until the user is done (idle), or switches away.
func TestCoopImplicitPresenceLapses(t *testing.T) {
	resetCoop(t)
	coopIdle = 200 * time.Millisecond
	coopUserTouch("3")
	start := time.Now()
	if _, err := coopWait(context.Background(), "3", nil); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 150*time.Millisecond || d > 1500*time.Millisecond {
		t.Fatalf("waited %s for an idle time of 200ms", d)
	}
	coopIdle = time.Hour
	coopUserTouch("3")
	go func() { time.Sleep(60 * time.Millisecond); coopUserLeft("3") }()
	start = time.Now()
	if _, err := coopWait(context.Background(), "3", nil); err != nil || time.Since(start) > time.Second {
		t.Fatalf("switching away didn't release the step: %s %v", time.Since(start), err)
	}
}

// The page's own trusted input counts as the user's, except input inside one of Argus's steps.
func TestCoopPageInput(t *testing.T) {
	resetCoop(t)
	now := time.Now()
	eval := func(ms int64) func(context.Context, string) (string, error) {
		return func(_ context.Context, js string) (string, error) {
			if !strings.Contains(js, "isTrusted") {
				t.Fatalf("not the listener: %s", js)
			}
			return `"` + itoa64(ms) + `"`, nil
		}
	}
	coopNotePageInput(context.Background(), "5", eval(0))
	if coopUserActive("5") {
		t.Fatal("no input, yet the user is in it")
	}
	end := coopWorking("5")
	coopNotePageInput(context.Background(), "5", eval(time.Now().UnixMilli()))
	end()
	if coopUserActive("5") {
		t.Fatal("Argus's own click counted as the user's")
	}
	coopNotePageInput(context.Background(), "5", eval(now.Add(-time.Hour).UnixMilli()))
	if coopUserActive("5") {
		t.Fatal("an old input counted")
	}
	time.Sleep(coopActGrace + 50*time.Millisecond)
	coopNotePageInput(context.Background(), "5", eval(time.Now().UnixMilli()))
	if !coopUserActive("5") {
		t.Fatal("the user's input in the page didn't count")
	}
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// An open never navigates a tab the user is in, even one Argus opened: it opens a tab of its own.
func TestCoopOpenNeverTakesTheUsersTab(t *testing.T) {
	resetCoop(t)
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newFakeTabs()
	a, err := nativeOpenFor(f, "https://shop.example/", profileReq{Kind: profUnset}, "")
	if err != nil || a == "1" {
		t.Fatalf("first open: %s %v", a, err)
	}
	if again, _ := nativeOpenFor(f, "https://shop.example/b", profileReq{Kind: profUnset}, ""); again != a {
		t.Fatalf("Argus's own tab wasn't reused: %s", again)
	}
	coopUserTouch(a) // the user clicks into Argus's tab and works there
	b, err := nativeOpenFor(f, "https://shop.example/c", profileReq{Kind: profUnset}, "")
	if err != nil || b == a {
		t.Fatalf("the open went into the tab the user is in: %s %v", b, err)
	}
	for _, n := range f.navs {
		if strings.HasPrefix(n, a+" ") && strings.HasSuffix(n, "/c") {
			t.Fatalf("navigated the user's tab: %v", f.navs)
		}
	}
	// in a profile too
	coopUserTouch(b)
	p, err := nativeOpenInProfile(newProfTabs(), "https://mail.example/", profileReq{Kind: profNamed, Key: "work-2"})
	if err != nil || p == "" {
		t.Fatalf("profile open: %s %v", p, err)
	}
}

// browser_close and browser_tabs close leave a tab the user is in; a finished agent leaves it open.
func TestCoopNeverClosesTheUsersTab(t *testing.T) {
	resetCoop(t)
	if coopRefuseClose("4") != "" {
		t.Fatal("refused a free tab")
	}
	coopUserTouch("4")
	if why := coopRefuseClose("4"); why != "the user is using this tab" {
		t.Fatalf("%q", why)
	}
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newFakeTabs()
	withFakeNative(t, f)
	sess := agentSessPrefix + "h1"
	id := f.add("https://agent.example/", false)
	markAgentTab(id)
	setTaskTab(sess, id)
	setHomeTab(sess, id)
	coopUserTouch(id)
	endAgentBrowser("", "h1")
	if len(f.closed) != 0 || taskTabOf(sess) != "" {
		t.Fatalf("closed %v, still the agent's: %q", f.closed, taskTabOf(sess))
	}
}

// The tab strip says whose each tab is.
func TestCoopAnnotate(t *testing.T) {
	resetCoop(t)
	resetAgentTabs(t)
	markAgentTab("2")
	markAgentTab("3")
	end := coopWorking("3")
	defer end()
	coopSetTaken("4", true)
	tabs := coopAnnotate([]BrowserTab{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}})
	if tabs[0].Agent || tabs[0].Working || tabs[0].User {
		t.Fatalf("the user's tab: %+v", tabs[0])
	}
	if !tabs[1].Agent || tabs[1].Working {
		t.Fatalf("Argus's idle tab: %+v", tabs[1])
	}
	if !tabs[2].Agent || !tabs[2].Working {
		t.Fatalf("the tab Argus works in: %+v", tabs[2])
	}
	if !tabs[3].User {
		t.Fatalf("the taken tab: %+v", tabs[3])
	}
}

// The chat's next step goes on in its own tab behind when the user moved to another tab and works there; the
// user's tab isn't read, clicked or navigated.
func TestCoopChatGoesOnInItsOwnTab(t *testing.T) {
	resetCoop(t)
	resetTaskTabs(t)
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newFakeTabs()
	withFakeNative(t, f)
	a, _, _ := agentApp(t, "auto", 3)
	old := theApp
	theApp = a
	t.Cleanup(func() { theApp = old })
	ctx := context.Background()
	out := browserTool(&tools.Env{Ctx: ctx}, map[string]any{"action": "open", "url": "https://shop.example/"})
	mine := ownerTabOf("")
	if mine == "" || mine == "1" || !strings.Contains(out, "page in tab "+mine) {
		t.Fatalf("open: %q (tab %q)", out, mine)
	}
	_ = f.SwitchTab("1") // the user goes back to their inbox and types there
	coopUserTouch("1")
	before := f.evalsOn("1")
	out = browserTool(&tools.Env{Ctx: ctx}, map[string]any{"action": "read"})
	if !strings.Contains(out, "page in tab "+mine) {
		t.Fatalf("the chat's read didn't stay in its tab: %q", out)
	}
	if f.cur != "1" {
		t.Fatalf("the chat pulled its tab to the front: %q", f.cur)
	}
	if n := f.evalsOn("1") - before; n > 1 { // one look for the user's input (coopNoteCallTab) at most
		t.Fatalf("the user's tab was worked in: %d scripts", n)
	}
	// With the user idle on a tab they only looked at, the chat works in front as before.
	coopUserLeft("1")
	if r := coopRoute(ctx); browserTaskOf(r) != "" {
		t.Fatal("routed with no user in front")
	}
}

// The bar under the page said "Clicking… Use the page or take over at any time." long after a run had ended: the
// state was sent once more 2.6s after the last step, while the tab still counted as worked in for 3s, so that last
// state still said Argus was driving and nothing came after it. The settle send has to come after every linger.
func TestBrowserBarClearsAfterTheLastStep(t *testing.T) {
	resetCoop(t)
	if browserSettle <= coopLinger || browserSettle <= browserLinger {
		t.Fatalf("the settle send (%v) comes before a linger ends (coop %v, bar %v)", browserSettle, coopLinger, browserLinger)
	}
	done := time.Now().Add(-browserSettle) // the last step ended exactly one settle ago
	coop.mu.Lock()
	coop.lastAct["7"] = done
	coop.mu.Unlock()
	if coopIsWorking("7") {
		t.Fatal("the tab still counts as worked in when the settle state goes out")
	}
	b := &hostBrowserT{lastAct: done, action: "Clicking"}
	if v := b.view(); v.Driving {
		t.Fatalf("the settle state still says Argus is working: %+v", v)
	}
	// Between steps the bar holds, so it doesn't blink.
	coop.mu.Lock()
	coop.lastAct["7"] = time.Now()
	coop.mu.Unlock()
	if !coopIsWorking("7") {
		t.Fatal("the tab stopped counting as worked in right after a step")
	}
}
