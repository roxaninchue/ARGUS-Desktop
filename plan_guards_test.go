package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Plan changes nothing: tools that delete, overwrite or hand work to another program refuse in Plan, as the file
// and memory tools do.
func TestPlanRefusesWritesInOtherTools(t *testing.T) {
	a, s, opened := selfSourceApp(t)
	a.prefs.Composer.WorkMode = "plan"
	ctx := withDeclines(t.Context())
	for _, c := range []struct{ tool, args, want string }{
		{pureToCLIName, `{"task":"rebuild and restart"}`, "Not handed off: Plan mode."},
		{pureRmSecretName, `{"id":"sec-none"}`, "Not removed: Plan mode."},
		{pureUpdSecretName, `{"id":"sec-none","title":"x"}`, "Not saved: Plan mode."},
		{pureExtrasName, `{"action":"restore","id":"abc"}`, "Not restored: Plan mode."},
	} {
		if res := a.pureRun(ctx, s, fileCall("p", c.tool, c.args)); !strings.HasPrefix(res, c.want) {
			t.Errorf("%s in Plan: %s", c.tool, res)
		}
	}
	if len(*opened) != 0 {
		t.Errorf("a terminal opened in Plan: %v", *opened)
	}
	if res := a.tabsForgetProfile("work-2"); res != "Not deleted: Plan mode." {
		t.Errorf("forget_profile in Plan: %s", res)
	}
}

// hand_to_cli runs a program outside the app that can change its code and restart it, so outside Full access it
// asks first, like a command.
func TestHandoffAsksOutsideFullAccess(t *testing.T) {
	a, s, opened := selfSourceApp(t)
	a.prefs.Composer.Approval = "ask"
	old := pureConfirmHook
	t.Cleanup(func() { pureConfirmHook = old })
	asked := ""
	pureConfirmHook = func(d string) bool { asked = d; return false }
	res := a.pureRun(withDeclines(t.Context()), s, fileCall("h", pureToCLIName, `{"task":"Fix the crash and restart"}`))
	if asked == "" || !strings.HasPrefix(res, "Not handed off: the user declined") || len(*opened) != 0 {
		t.Fatalf("asked %q, result %q, opened %v", asked, res, *opened)
	}
}

// browser_swipe's distance is a share from 0.1 to 1, so its schema type must allow fractions.
func TestSwipeDistanceIsANumber(t *testing.T) {
	for _, tl := range pureBGestureTools() {
		if tl.Function.Name != pureBSwipeName {
			continue
		}
		b, _ := json.Marshal(tl.Function.Parameters)
		var p struct {
			Properties map[string]map[string]any `json:"properties"`
		}
		_ = json.Unmarshal(b, &p)
		if typ := p.Properties["distance"]["type"]; typ != "number" {
			t.Fatalf("distance type %v", typ)
		}
		return
	}
	t.Fatal("no browser_swipe tool")
}
