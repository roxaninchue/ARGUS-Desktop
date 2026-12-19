package vault

import "testing"

func TestLoginProfiles(t *testing.T) {
	if ProfileName("") != "default" || ProfileName(" work ") != "work" {
		t.Fatal("ProfileName")
	}
	old := Secret{Kind: KindLogin}
	if !UsedIn(old, "") || UsedIn(old, "work") {
		t.Fatal("a login with no profiles is the default profile's")
	}
	s := Secret{Kind: KindLogin, Profiles: []string{"work"}}
	if UsedIn(s, "") || !UsedIn(s, "work") || len(ProfilesOf(old)) != 1 || ProfilesOf(old)[0] != "default" {
		t.Fatal("UsedIn / ProfilesOf")
	}
	list := []Secret{{ID: "a", Kind: KindLogin, Hosts: []string{"gitlab.com"}}, {ID: "b", Kind: KindAPIKey, Hosts: []string{"gitlab.com"}}, {ID: "c", Kind: KindLogin, Hosts: []string{"github.com"}}}
	got := SiteLogins(list, Secret{Kind: KindLogin, Title: "x", Hosts: []string{"gitlab.com"}})
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("SiteLogins: %v", got)
	}
}
