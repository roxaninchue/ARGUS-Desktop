package vault

// Importing passwords (account-migration): the "passwords lying around" case. Every browser and password manager
// exports its saved passwords as a CSV file (Chrome, Edge, Brave: Settings › Passwords › Export; Firefox: about:logins
// › Export; Safari: File › Export › Passwords; Bitwarden and 1Password too). The user picks that file in Argus and
// each row becomes a site account in the vault, by SaveAccount's rules: the same host and username updates the
// password silently, another username on a host is added beside it (an import has no one to ask row by row).
// The file is read once and nothing of it is kept; the user is told to delete the export afterwards.

import (
	"bufio"
	"encoding/csv"
	"errors"
	"io"
	"strings"
)

// ImportRow is one login from an export.
type ImportRow struct {
	Host, Username, Password, Note string
}

// importCols are the column names the common exports use, by what they hold.
var importCols = map[string]string{
	"url": "url", "origin": "url", "website": "url", "login_uri": "url", "uri": "url", "site": "url", "hostname": "url",
	"username": "user", "login_username": "user", "login": "user", "email": "user", "user": "user",
	"password": "pass", "login_password": "pass",
	"note": "note", "notes": "note", "extra": "note",
}

// ErrNotPasswordCSV: the file has no url, username and password columns.
var ErrNotPasswordCSV = errors.New("this doesn't look like a password export (it needs url, username and password columns)")

// ParsePasswordCSV reads a browser's or password manager's CSV export. Rows without a site or a password are skipped
// and counted.
func ParsePasswordCSV(r io.Reader) (rows []ImportRow, skipped int, err error) {
	br := bufio.NewReader(r)
	if b, err := br.Peek(3); err == nil && string(b) == "\ufeff" {
		_, _ = br.Discard(3) // Excel and Firefox start the file with a byte order mark
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if err != nil {
		return nil, 0, ErrNotPasswordCSV
	}
	idx := map[string]int{}
	for i, h := range head {
		k := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		k = strings.ReplaceAll(k, " ", "_")
		if c, ok := importCols[k]; ok {
			if _, seen := idx[c]; !seen {
				idx[c] = i
			}
		}
	}
	if _, ok := idx["url"]; !ok {
		return nil, 0, ErrNotPasswordCSV
	}
	if _, ok := idx["pass"]; !ok {
		return nil, 0, ErrNotPasswordCSV
	}
	get := func(rec []string, c string) string {
		i, ok := idx[c]
		if !ok || i >= len(rec) {
			return ""
		}
		return rec[i]
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rows, skipped, err
		}
		host := AccountHost(get(rec, "url"))
		pass := get(rec, "pass")
		if host == "" || pass == "" || strings.HasPrefix(get(rec, "url"), "android://") {
			skipped++
			continue
		}
		rows = append(rows, ImportRow{Host: host, Username: strings.TrimSpace(get(rec, "user")), Password: pass, Note: get(rec, "note")})
	}
	return rows, skipped, nil
}

// ImportResult counts what an import did.
type ImportResult struct {
	Added     int      `json:"added"`
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
	Skipped   int      `json:"skipped"`
	Failed    []string `json:"failed,omitempty"` // hosts that couldn't be saved
}

// ImportAccounts saves rows as accounts. Values go from the rows to the keychain only; the rows are cleared.
func (v *Vault) ImportAccounts(rows []ImportRow, skipped int) (ImportResult, error) {
	if v.locked() {
		return ImportResult{}, ErrLocked
	}
	res := ImportResult{Skipped: skipped}
	for i := range rows {
		r := &rows[i]
		if v.PasswordKnown(r.Host, r.Username, r.Password) {
			res.Unchanged++
		} else if _, outcome, err := v.SaveAccount(AccountInput{Host: r.Host, Username: r.Username, Password: r.Password,
			Extras: map[string]string{"note": r.Note}, From: "import"}, ModeAdd, ""); err != nil {
			res.Failed = append(res.Failed, r.Host)
		} else if outcome == SavedUpdated {
			res.Updated++
		} else {
			res.Added++
		}
		r.Password = ""
	}
	return res, nil
}
