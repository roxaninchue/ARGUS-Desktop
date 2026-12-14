package vault

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func sealedRef(t *testing.T, args string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(args), &m); err != nil {
		t.Fatalf("sealed args don't parse: %v", err)
	}
	ref, _ := m["values"].(string)
	if !strings.HasPrefix(ref, SealPrefix) {
		t.Fatalf("no ref in %s", args)
	}
	return ref
}

// Values come back once, to the call and turn they were sealed for.
func TestSealTakeOnce(t *testing.T) {
	owner := NewSealOwner("chat:t")
	defer DropSeals(owner)
	args := SealFor(owner, "c1", SaveToolName, `{"label":"X","kind":"login","host":"x.io","values":{"username":"u","password":"TESTONLY-pw"}}`)
	if strings.Contains(args, "TESTONLY") {
		t.Fatalf("value left in %s", args)
	}
	ref := sealedRef(t, args)
	vals, ok := TakeSealed(ref, owner, "c1")
	if !ok || vals["password"] != "TESTONLY-pw" || vals["username"] != "u" {
		t.Fatalf("%v %v", ok, vals)
	}
	if _, ok := TakeSealed(ref, owner, "c1"); ok {
		t.Fatal("given twice")
	}
}

// A ref from another session, agent or call is refused, and doesn't spend the seal; a turn's end drops its seals.
func TestSealCrossSessionRefused(t *testing.T) {
	owner, other := NewSealOwner("chat:a"), NewSealOwner("agent:b")
	defer DropSeals(owner)
	ref := sealedRef(t, SealFor(owner, "c1", SaveToolName, `{"values":{"key":"TESTONLY-k"}}`))
	for _, try := range []struct{ owner, call string }{{other, "c1"}, {owner, "c2"}, {"", "c1"}, {"", ""}} {
		if _, ok := TakeSealed(ref, try.owner, try.call); ok {
			t.Fatalf("taken by %q/%q", try.owner, try.call)
		}
	}
	ctx := WithSealCall(context.Background(), owner, "c1")
	o, c := SealCallFrom(ctx)
	if _, ok := TakeSealed(ref, o, c); !ok {
		t.Fatal("its own call couldn't take it")
	}
	// A model that copies a ref into its own call doesn't get the values either.
	ref2 := sealedRef(t, SealFor(owner, "c3", SaveToolName, `{"values":{"key":"TESTONLY-k"}}`))
	copied := SealFor(other, "x1", SaveToolName, `{"label":"Y","values":"`+ref2+`","password":"TESTONLY-extra"}`)
	if strings.Contains(copied, "TESTONLY") {
		t.Fatalf("value beside a copied ref stayed: %s", copied)
	}
	if _, ok := TakeSealed(sealedRef(t, copied), other, "x1"); ok {
		t.Fatal("a copied ref was usable in another turn")
	}
	DropSeals(owner)
	if _, ok := TakeSealed(ref2, owner, "c3"); ok {
		t.Fatal("a turn's seals outlived it")
	}
}

// Seals expire after sealTTL, and TakeSealed prunes too.
func TestSealTTL(t *testing.T) {
	old := sealTTL
	sealTTL = 20 * time.Millisecond
	defer func() { sealTTL = old }()
	owner := NewSealOwner("chat:ttl")
	defer DropSeals(owner)
	ref := sealedRef(t, SealFor(owner, "c1", SaveToolName, `{"values":{"key":"TESTONLY-k"}}`))
	ref2 := sealedRef(t, SealFor(owner, "c2", SaveToolName, `{"values":{"key":"TESTONLY-k2"}}`))
	time.Sleep(40 * time.Millisecond)
	if _, ok := TakeSealed(ref, owner, "c1"); ok {
		t.Fatal("expired values were given")
	}
	sealMu.Lock()
	_, left := seals[strings.TrimPrefix(ref2, SealPrefix)]
	sealMu.Unlock()
	if left {
		t.Fatal("TakeSealed didn't prune an expired seal")
	}
	if old < 10*time.Minute {
		t.Fatalf("sealTTL %v is shorter than the floor card's wait", old)
	}
}

// S2: every argument that isn't a known non-value key is sealed, the top-level password beside an already-sealed
// "values" included, and the tool name matches however it is written.
func TestSealEverythingButPlainKeys(t *testing.T) {
	owner := NewSealOwner("chat:s2")
	defer DropSeals(owner)
	out := SealFor(owner, "c1", SaveToolName, `{"label":"X","kind":"login","host":"x.io","values":{"username":"u","password":"p"},"pin":"PINLEAK","totp":"TOTPLEAK","Password":"CAPLEAK","extra":{"deep":"DEEPLEAK"}}`)
	if strings.Contains(out, "LEAK") {
		t.Fatalf("unsealed: %s", out)
	}
	vals, ok := TakeSealed(sealedRef(t, out), owner, "c1")
	if !ok || vals["pin"] != "PINLEAK" || vals["totp"] != "TOTPLEAK" || vals["Password"] != "CAPLEAK" || vals["password"] != "p" {
		t.Fatalf("%v %v", ok, vals)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(out), &m)
	if m["label"] != "X" || m["kind"] != "login" || m["host"] != "x.io" {
		t.Fatalf("a plain key was sealed: %s", out)
	}
	// Already sealed, with a password beside it: the password leaves too, and joins this call's own seal.
	pre := SealFor(owner, "c2", SaveToolName, `{"label":"X","values":{"username":"u"}}`)
	ref := sealedRef(t, pre)
	again := SealFor(owner, "c2", SaveToolName, `{"label":"X","values":"`+ref+`","password":"PWLEAK"}`)
	if strings.Contains(again, "LEAK") || sealedRef(t, again) != ref {
		t.Fatalf("unsealed when values pre-sealed: %s", again)
	}
	if vals, ok := TakeSealed(ref, owner, "c2"); !ok || vals["password"] != "PWLEAK" || vals["username"] != "u" {
		t.Fatalf("%v %v", ok, vals)
	}
	if SealFor(owner, "c3", SaveToolName, `{"label":"X","values":"sealed:sv_x"}`) != `{"label":"X","values":"sealed:sv_x"}` {
		t.Fatal("a sealed call with nothing to take changed")
	}
	for _, name := range []string{"Save_Secret", "SAVE-SECRET", "saveSecret", " save secret", "store_secret"} {
		if out := SealFor(owner, "c4", name, `{"values":{"password":"CASELEAK"},"token":"TOKLEAK"}`); strings.Contains(out, "LEAK") {
			t.Fatalf("%q unsealed: %s", name, out)
		}
	}
	for _, name := range []string{"run_shell", "list_secrets", "request_secret", "secret"} {
		if IsSaveTool(name) {
			t.Fatalf("%q matched", name)
		}
	}
	if SealFor(owner, "c5", "run_shell", `{"command":"ls"}`) != `{"command":"ls"}` {
		t.Fatal("another tool's call changed")
	}
	if SealFor(owner, "c6", SaveToolName, `{"password": "TESTONLY`) != "{}" {
		t.Fatal("an unreadable call kept its text")
	}
}

// Seal and Take from many goroutines at once (run with -race): each call gets exactly its own values, once.
func TestSealConcurrent(t *testing.T) {
	owner := NewSealOwner("chat:race")
	defer DropSeals(owner)
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			call := fmt.Sprintf("c%d", i)
			want := fmt.Sprintf("v%d", i)
			ref := ""
			{
				out := SealFor(owner, call, SaveToolName, `{"values":{"key":"`+want+`"}}`)
				var m map[string]any
				_ = json.Unmarshal([]byte(out), &m)
				ref, _ = m["values"].(string)
			}
			var got int
			var inner sync.WaitGroup
			var mu sync.Mutex
			for j := 0; j < 4; j++ {
				inner.Add(1)
				go func() {
					defer inner.Done()
					if vals, ok := TakeSealed(ref, owner, call); ok {
						mu.Lock()
						got++
						mu.Unlock()
						if vals["key"] != want {
							errs <- call + " got " + vals["key"]
						}
					}
				}()
			}
			inner.Wait()
			if got != 1 {
				errs <- fmt.Sprintf("%s taken %d times", call, got)
			}
			DropSeals(NewSealOwner("other")) // a different turn ending meanwhile
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}
