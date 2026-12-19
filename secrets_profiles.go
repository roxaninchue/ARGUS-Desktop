package main

// Logins across browser profiles (2026-12-19, the owner: "cross-profile secret/password entering. This way Argus can
// still ask which profile password it should use or a new one if the user is in a new profile with no saved password
// on that site"). internal/vault/profiles.go keeps, on each login, the browser profiles it was saved or typed in.
//
//   - request_secret for a login on a page in a profile none of the site's logins was used in yet shows no form: its
//     result lists the site's logins with their profiles, so Argus asks the user which one to use here, or saves a new
//     one with another true. A login already used in this profile is the one it uses, as before.
//   - A login saved from a form, or typed with browser_type, is noted as that profile's.
//   - list_secrets and the sign-in page hint name each login's profiles.
// Throwaway profiles are never noted: they are deleted with their last tab.

import (
	"context"
	"fmt"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// pageProfileHook replaces pageProfile in tests.
var pageProfileHook func() (string, bool)

// pageProfile is the browser profile of the tab the call works in (the task's own tab, or the tab in front), and
// whether it is known: only the built-in native browser names its tabs' profiles.
func pageProfile(ctx context.Context) (string, bool) {
	if pageProfileHook != nil {
		return pageProfileHook()
	}
	nb, err := nativeFor(ctx)
	if err != nil || nb == nil {
		return "", false
	}
	pt, ok := nb.(profileTabber)
	if !ok {
		return "", false
	}
	_, cur, _ := nb.Tabs()
	if cur == "" {
		return "", false
	}
	p, open := pt.TabProfile(cur)
	return p, open
}

// notableProfile is the page's profile when a login used there is worth noting (not a throwaway profile).
func notableProfile(ctx context.Context) (string, bool) {
	p, ok := pageProfile(ctx)
	if !ok || isEphemeralKey(p) {
		return "", false
	}
	return p, true
}

// loginsForProfile splits list for a login request in browser profile key: list without the site's logins that
// weren't used in key (so vault.Existing finds only this profile's), and those other logins.
func loginsForProfile(list []vault.Secret, spec vault.Secret, key string) (mine []vault.Secret, others []vault.Secret) {
	site := map[string]bool{}
	for _, l := range vault.SiteLogins(list, spec) {
		site[l.ID] = true
	}
	for _, s := range list {
		if site[s.ID] && !vault.UsedIn(s, key) {
			others = append(others, s)
			continue
		}
		mine = append(mine, s)
	}
	return mine, others
}

// profileChoice is request_secret's answer when the site has logins, none of them used in this profile yet.
func profileChoice(key string, spec vault.Secret, others []vault.Secret) string {
	site := firstNonEmpty(firstNonEmpty(strings.Join(spec.Hosts, ", "), spec.Service), "this site")
	var b strings.Builder
	fmt.Fprintf(&b, "No form shown: %s has %s saved, none used in browser profile %q yet:", site, fmt.Sprintf("%d login%s", len(others), plural(len(others))), vault.ProfileName(key))
	for _, s := range others {
		fmt.Fprintf(&b, "\n- %s · id %s", s.Title, s.ID)
		if s.Preview != "" {
			b.WriteString(" · " + s.Preview)
		}
		b.WriteString(" · used in " + strings.Join(vault.ProfilesOf(s), ", "))
	}
	b.WriteString("\nThe user decides which account this profile signs in with: one of these (typed with {{secret:<id>.<field>}}, it becomes this profile's too), " +
		"or a new login for this profile (" + pureReqSecretName + " again with another true).")
	return b.String()
}

// noteLoginProfile marks login id as used in the page's profile, when that is known and worth keeping.
func (a *App) noteLoginProfile(ctx context.Context, id string) {
	if id == "" {
		return
	}
	if p, ok := notableProfile(ctx); ok {
		_ = a.secrets().NoteProfile(id, p)
	}
}

// noteTypedProfiles marks every login a browser_type call typed as used in the page's profile.
func (a *App) noteTypedProfiles(ctx context.Context, args string) {
	p, ok := notableProfile(ctx)
	if !ok {
		return
	}
	v := a.secrets()
	seen := map[string]bool{}
	for _, m := range vault.Ref.FindAllStringSubmatch(args, -1) {
		if id := m[1]; !seen[id] {
			seen[id] = true
			_ = v.NoteProfile(id, p) // not a login: nothing to note
		}
	}
}

// profilesLine names a login's browser profiles for list_secrets ("" for anything else).
func profilesLine(s vault.Secret) string {
	if s.Kind != vault.KindLogin {
		return ""
	}
	return " Used in browser profiles: " + strings.Join(vault.ProfilesOf(s), ", ") + "."
}
