package vault

import (
	"strings"
	"testing"
)

func TestImportChromeAndFirefoxExports(t *testing.T) {
	chrome := "name,url,username,password,note\n" +
		"gitlab.com,https://gitlab.com/users/sign_in,finn,pass-ONE-test,\n" +
		"app,android://abc@com.example/,finn,pass-X-test,\n" +
		"empty,https://example.com/,finn,,\n"
	rows, skipped, err := ParsePasswordCSV(strings.NewReader(chrome))
	if err != nil || len(rows) != 1 || skipped != 2 || rows[0].Host != "gitlab.com" {
		t.Fatalf("chrome: %v %+v %d", err, rows, skipped)
	}
	firefox := "\ufeff\"url\",\"username\",\"password\",\"httpRealm\"\n\"https://www.github.com\",\"finn\",\"pass-TWO-test\",\"\"\n"
	rows2, _, err := ParsePasswordCSV(strings.NewReader(firefox))
	if err != nil || len(rows2) != 1 || rows2[0].Host != "github.com" {
		t.Fatalf("firefox: %v %+v", err, rows2)
	}
	if _, _, err := ParsePasswordCSV(strings.NewReader("a,b\n1,2\n")); err != ErrNotPasswordCSV {
		t.Fatalf("not an export: %v", err)
	}

	v, _, _ := newVault(t)
	v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "finn", Password: "old-TEST-pass"}, ModeAsk, "")
	v.SaveAccount(AccountInput{Host: "github.com", Username: "finn", Password: "pass-TWO-test"}, ModeAsk, "")
	all := append(rows, rows2...)
	all = append(all, ImportRow{Host: "gitlab.com", Username: "work", Password: "pass-THREE-test"})
	res, err := v.ImportAccounts(all, 2)
	if err != nil || res.Updated != 1 || res.Unchanged != 1 || res.Added != 1 || res.Skipped != 2 {
		t.Fatalf("import: %v %+v", err, res)
	}
	if n := len(v.Accounts("gitlab.com")); n != 2 {
		t.Fatalf("gitlab accounts: %d", n)
	}
	a, _ := v.FindAccount("gitlab.com", "finn")
	if _, p, _ := v.FillAccount(a.ID, "gitlab.com"); p != "pass-ONE-test" {
		t.Fatalf("silent update: %q %+v", p, a)
	}
}
