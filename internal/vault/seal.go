package vault

// Sealed calls (save_secret, Unreleased): the agent saves a secret it already holds (a login it signed in with, a
// client id and secret it was given) without the user typing it again. The values arrive in the call's arguments,
// so SealFor takes them out the moment the model's reply is read: the history, the tool events, the trace and every
// later request to the model keep only "sealed:<ref>" and the field names. The runner takes the values back with
// TakeSealed, once, and hands them to Save.
//
//   - Every argument that is not a known non-value key (label, kind, host, …) is a value and is sealed, whatever
//     its name, and also when "values" already holds a ref (a model that copied one from the history).
//   - A seal belongs to the turn that made it (its owner, NewSealOwner) and to the call it came from: TakeSealed
//     refuses it for any other turn, agent, bot or call, so a ref seen in a shared or handed-off history is useless.
//   - A turn's seals go when the turn ends (DropSeals), and any seal goes after sealTTL.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// SaveToolName is the tool whose arguments carry values.
const SaveToolName = "save_secret"

// SealPrefix marks a sealed values reference in a call's arguments.
const SealPrefix = "sealed:"

// sealTTL is how long sealed values wait for their call to run: the floor card's 10-minute wait (an earlier
// save_secret in the same batch can hold the next one that long) plus a margin.
var sealTTL = 15 * time.Minute

type sealedVals struct {
	vals   map[string]string
	owner  string
	callID string
	at     time.Time
}

var (
	sealMu sync.Mutex
	seals  = map[string]sealedVals{}
)

// sealPlain are the argument names that hold no value: everything else in a save_secret call ("values" aside) is
// sealed.
var sealPlain = map[string]bool{
	"label": true, "name": true, "title": true, "kind": true, "type": true, "host": true, "hosts": true,
	"plain": true, "purpose": true, "service": true, "fields": true,
}

// sealNames are the normalised names a call carrying values can arrive under (pureFixCalls can't resolve an alias
// whose tool group isn't loaded, so the aliases are listed too).
var sealNames = map[string]bool{"savesecret": true, "secretsave": true, "storesecret": true, "savesecrets": true, "keepsecret": true}

// IsSaveTool reports whether a tool name is save_secret, compared case- and punctuation-insensitively.
func IsSaveTool(name string) bool {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return sealNames[b.String()]
}

// NewSealOwner names one turn (a chat turn, an agent's run, a bot's turn) for SealFor and DropSeals.
func NewSealOwner(who string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return who + "#" + hex.EncodeToString(b)
}

type sealCallKey struct{}

type sealCall struct{ owner, callID string }

// WithSealCall marks ctx as running call callID of the turn owner: the only context TakeSealed gives its values to.
func WithSealCall(ctx context.Context, owner, callID string) context.Context {
	return context.WithValue(ctx, sealCallKey{}, sealCall{owner, callID})
}

// SealCallFrom is the turn and call a context runs (WithSealCall), "" when none.
func SealCallFrom(ctx context.Context) (owner, callID string) {
	if ctx == nil {
		return "", ""
	}
	c, _ := ctx.Value(sealCallKey{}).(sealCall)
	return c.owner, c.callID
}

// SplitValues takes a save_secret call's values out of its arguments: the rest (the non-value keys, with "fields"
// naming the values) and the values. A "values" that is already a sealed ref comes back in rest as it is, and the
// other values are still taken out. ok=false: the arguments can't be read.
func SplitValues(args string) (rest map[string]any, vals map[string]string, ok bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(args), &m); err != nil || m == nil {
		return nil, nil, false
	}
	vals = map[string]string{}
	rest = map[string]any{}
	switch v := m["values"].(type) {
	case map[string]any:
		for k, x := range v {
			vals[k] = valueText(x)
		}
	case []any: // [{name, value}]
		for _, it := range v {
			if o, ok := it.(map[string]any); ok {
				if n, _ := o["name"].(string); n != "" {
					vals[n] = valueText(o["value"])
				}
			}
		}
	case string:
		if strings.HasPrefix(v, SealPrefix) {
			rest["values"] = v
		} else {
			vals["value"] = v
		}
	case nil:
	default:
		vals["value"] = valueText(v)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "values" {
			continue
		}
		if sealPlain[k] { // exact names only: "Values" or "PASSWORD" is sealed
			rest[k] = m[k]
			continue
		}
		if _, has := vals[k]; !has {
			vals[k] = valueText(m[k])
		}
	}
	return rest, vals, true
}

// SealFor returns a save_secret call's arguments with its values taken out (any other call comes back as it is),
// held for call callID of the turn owner. Arguments that can't be read come back as "{}": nothing unread is kept.
// A call already sealed with nothing left to take comes back unchanged.
func SealFor(owner, callID, name, args string) string {
	if !IsSaveTool(name) {
		return args
	}
	rest, vals, ok := SplitValues(args)
	if !ok {
		return "{}"
	}
	prior, _ := rest["values"].(string)
	if prior != "" && len(vals) == 0 {
		return args // already sealed
	}
	names := make([]string, 0, len(vals))
	for k := range vals {
		names = append(names, k)
	}
	sort.Strings(names)
	now := time.Now()
	sealMu.Lock()
	pruneLocked(now)
	ref := ""
	if p := strings.TrimPrefix(prior, SealPrefix); p != "" {
		// Values beside a ref: they join that seal when it is this call's own, and are dropped otherwise.
		if s, ok := seals[p]; ok && s.owner == owner && s.callID == callID {
			for k, x := range vals {
				if _, has := s.vals[k]; !has {
					s.vals[k] = x
				}
			}
			names = names[:0]
			for k := range s.vals {
				names = append(names, k)
			}
			sort.Strings(names)
		}
		ref = p
	} else {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		ref = "sv_" + hex.EncodeToString(b)
		seals[ref] = sealedVals{vals: vals, owner: owner, callID: callID, at: now}
	}
	sealMu.Unlock()
	rest["values"] = SealPrefix + ref
	rest["fields"] = names
	out, _ := json.Marshal(rest)
	return string(out)
}

// TakeSealed returns the values a sealed reference holds for call callID of the turn owner, and forgets them
// (false: unknown, used, expired, or sealed for another turn or call; a ref tried from elsewhere is not spent).
func TakeSealed(ref, owner, callID string) (map[string]string, bool) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), SealPrefix)
	sealMu.Lock()
	defer sealMu.Unlock()
	pruneLocked(time.Now())
	s, ok := seals[ref]
	if !ok || owner == "" || s.owner != owner || s.callID != callID {
		return nil, false
	}
	delete(seals, ref)
	return s.vals, true
}

// DropSeals forgets every seal a turn made: its calls that never ran (Stop, an error, a dropped call).
func DropSeals(owner string) {
	sealMu.Lock()
	defer sealMu.Unlock()
	for k, s := range seals {
		if s.owner == owner {
			delete(seals, k)
		}
	}
}

func pruneLocked(now time.Time) {
	for k, s := range seals {
		if now.Sub(s.at) > sealTTL {
			delete(seals, k)
		}
	}
}

func valueText(x any) string {
	switch v := x.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64, bool:
		return fmt.Sprint(v)
	}
	b, _ := json.Marshal(x)
	return string(b)
}
