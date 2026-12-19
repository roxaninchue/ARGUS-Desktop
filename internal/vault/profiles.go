package vault

import "strings"

// Browser profiles and logins (2026-12-19, the owner: "cross-profile secret/password entering. This way Argus can
// still ask which profile password it should use or a new one if the user is in a new profile with no saved password
// on that site"). A login remembers the profiles it was saved or typed in. A sign-in in a profile none of a site's
// logins was used in yet lists them with their profiles, so the user picks one (it is then that profile's too) or
// saves a new one for it.

// DefaultProfile is how the browser's main profile is named on a login.
const DefaultProfile = "default"

// ProfileName is a browser profile key as a login keeps it: the main profile ("") is "default".
func ProfileName(key string) string {
	if k := strings.TrimSpace(key); k != "" {
		return k
	}
	return DefaultProfile
}

// UsedIn says whether login s was saved or typed in browser profile key. A login with no profiles noted is the
// default profile's.
func UsedIn(s Secret, key string) bool {
	p := ProfileName(key)
	if len(s.Profiles) == 0 {
		return p == DefaultProfile
	}
	return contains(s.Profiles, p)
}

// ProfilesOf names the profiles login s is used in, "default" when none were noted.
func ProfilesOf(s Secret) []string {
	if len(s.Profiles) == 0 {
		return []string{DefaultProfile}
	}
	return s.Profiles
}

// SiteLogins are the saved logins for spec's site, oldest first.
func SiteLogins(list []Secret, spec Secret) []Secret {
	n, err := Normalize(spec)
	if err != nil {
		return nil
	}
	var out []Secret
	for _, o := range list {
		if o.Kind == KindLogin && sameSite(n, o) {
			out = append(out, o)
		}
	}
	return out
}

// NoteProfile records that login id was saved or typed in browser profile key. A login saved before profiles were
// noted keeps the default profile it had, so using it in a second profile makes it both profiles'.
func (v *Vault) NoteProfile(id, key string) error {
	p := ProfileName(key)
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	for i := range l {
		if l[i].ID != id {
			continue
		}
		if l[i].Kind != KindLogin || UsedIn(l[i], p) && len(l[i].Profiles) > 0 {
			return nil
		}
		if len(l[i].Profiles) == 0 && p != DefaultProfile && l[i].Uses > 0 {
			l[i].Profiles = []string{DefaultProfile}
		}
		if !contains(l[i].Profiles, p) {
			l[i].Profiles = append(l[i].Profiles, p)
		}
		if err := v.store(l); err != nil {
			return err
		}
		go v.changed()
		return nil
	}
	return ErrNotFound
}
