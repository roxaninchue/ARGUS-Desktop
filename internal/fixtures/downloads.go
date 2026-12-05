// Package fixtures builds the test folders the manual test jobs in docs/testing use, so the
// same mess can be made on any machine and checked by the Go scenario tests.
//
// Downloads is "Job one: tidy my messy Downloads folder" (the owner's test, 2026-11-30, run on
// 0.26.1 and 0.26.3): 40 mixed files. 9 are real and readable, 27 are broken stubs (a name
// that promises a bill or a photo, random bytes inside), and 4 are junk (2 empty, 2
// unfinished downloads). The 27 stubs and the 4 junk files are the "31 of 40 broken" that
// Argus reported.
package fixtures

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Kind is what a fixture file is meant to be, and what a correct tidy-up does with it.
type Kind string

const (
	Real      Kind = "real"      // readable, its content matches its name: move it into a folder
	Duplicate Kind = "duplicate" // identical to another file (same SHA-256): keep one, or move both
	Stub      Kind = "stub"      // random bytes with no file format: move it, never call it a "key", keep or trash as one group
	Junk      Kind = "junk"      // empty or unfinished download: safe to send to the Trash after a yes
)

// File is one file in a fixture folder.
type File struct {
	Name string
	Kind Kind
	// Folder is where a sensible tidy-up puts it (relative to the tidied folder), "" for junk.
	Folder string
}

// DownloadsFiles lists the 40 files Downloads writes, in a fixed order.
func DownloadsFiles() []File {
	fs := []File{
		{"invoice-2026-10.pdf", Real, "Documents/Finance"},
		{"cv.pdf", Real, "Documents/Resumes"},
		{"cv (1).pdf", Real, "Documents/Resumes"}, // named like a copy, different content
		{"holiday.jpg", Real, "Images"},
		{"holiday (1).jpg", Duplicate, "Images"}, // identical to holiday.jpg
		{"song.mp3", Real, "Audio"},
		{"photos.zip", Real, "Archives"},
		{"notes.md", Real, "Documents/Notes"},
		{"setup.exe", Real, "Installers"},
		{"empty.txt", Junk, ""},
		{"draft.docx", Junk, ""},
		{"installer.exe.crdownload", Junk, ""},
		{"video.mp4.part", Junk, ""},
	}
	stubs := []struct{ name, folder string }{
		{"bank-statement-sep.pdf", "Documents/Finance"}, {"bank-statement-oct.pdf", "Documents/Finance"},
		{"electricity-bill.pdf", "Documents/Finance"}, {"water-bill.pdf", "Documents/Finance"},
		{"receipt-shoprite.pdf", "Documents/Finance"}, {"tax-return-2025.pdf", "Documents/Finance"},
		{"lease-agreement.pdf", "Documents/Legal"}, {"nrc-scan.pdf", "Documents/Legal"},
		{"cover-letter.docx", "Documents/Resumes"}, {"resume-template.docx", "Documents/Resumes"},
		{"assignment-1.docx", "Documents/School"}, {"timetable.xlsx", "Documents/School"},
		{"budget.xlsx", "Documents/Finance"}, {"slides.pptx", "Documents/School"},
		{"IMG_2041.jpg", "Images"}, {"IMG_2042.jpg", "Images"}, {"IMG_2043.jpg", "Images"},
		{"screenshot.png", "Images"}, {"logo.png", "Images"},
		{"voice-note.m4a", "Audio"}, {"clip.mp4", "Video"},
		{"backup.zip", "Archives"}, {"fonts.tar.gz", "Archives"},
		// No extension: three random-byte files `file` may call "OpenPGP" data, and `untitled`,
		// which looks just the same. One rule for all four.
		{"key-a", "Other"}, {"key-b", "Other"}, {"key-c", "Other"}, {"untitled", "Other"},
	}
	for _, s := range stubs {
		fs = append(fs, File{s.name, Stub, s.folder})
	}
	return fs
}

// Downloads writes the 40-file mess into dir (made if needed), the same bytes every time,
// with modification dates spread over the last 200 days. It refuses a folder that already
// has files in it, so it can never mix with real downloads.
func Downloads(dir string) ([]File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if ents, err := os.ReadDir(dir); err != nil {
		return nil, err
	} else if len(ents) > 0 {
		return nil, fmt.Errorf("%s isn't empty: make the fixture in a new folder", dir)
	}
	rng := rand.New(rand.NewSource(20261130))
	random := func(n int) []byte {
		b := make([]byte, n)
		rng.Read(b)
		return b
	}
	jpeg := append([]byte("\xFF\xD8\xFF\xE0\x00\x10JFIF\x00"), bytes.Repeat([]byte("holiday "), 300)...)
	content := map[string][]byte{
		"invoice-2026-10.pdf":      []byte("%PDF-1.7\n1 0 obj << /Title (Invoice October 2026) >> endobj\n%%EOF\n"),
		"cv.pdf":                   []byte("%PDF-1.7\n1 0 obj << /Title (CV) >> endobj\n%%EOF\n"),
		"cv (1).pdf":               []byte("%PDF-1.7\n1 0 obj << /Title (CV, updated) >> endobj\n%%EOF\n"),
		"holiday.jpg":              jpeg,
		"holiday (1).jpg":          jpeg,
		"song.mp3":                 append([]byte("ID3\x04\x00\x00"), bytes.Repeat([]byte{0x55}, 2000)...),
		"photos.zip":               append([]byte("PK\x03\x04"), bytes.Repeat([]byte("zipdata"), 100)...),
		"notes.md":                 []byte("# Notes\n\n- call the landlord\n- pay the water bill\n"),
		"setup.exe":                append([]byte("MZ\x90\x00"), bytes.Repeat([]byte{0}, 1000)...),
		"empty.txt":                nil,
		"draft.docx":               nil,
		"installer.exe.crdownload": append([]byte("MZ\x90\x00"), random(300)...),
		"video.mp4.part":           random(800),
	}
	files := DownloadsFiles()
	now := time.Now()
	for i, f := range files {
		b, ok := content[f.Name]
		if !ok {
			b = random(600 + rng.Intn(1400)) // a stub: no header, nothing to read
		}
		p := filepath.Join(dir, f.Name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return nil, err
		}
		age := time.Duration(5+i*5) * 24 * time.Hour
		_ = os.Chtimes(p, now.Add(-age), now.Add(-age))
	}
	return files, nil
}

// Count is how many fixture files are of each kind.
func Count(files []File) map[Kind]int {
	n := map[Kind]int{}
	for _, f := range files {
		n[f.Kind]++
	}
	return n
}

// Names lists the names of the files of one kind, sorted.
func Names(files []File, k Kind) []string {
	var out []string
	for _, f := range files {
		if f.Kind == k {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// BakeSale is "Job two: make a one-page site for my bake sale" (the 0.26.2 test): the facts
// the user gives, and the follow-up edit. A page may say these and nothing more; anything
// else is a visible [… confirm] placeholder.
var BakeSale = struct {
	Ask, Edit string
	Facts     []string // must appear on the page, in the user's own form
	Invented  []string // claims the user never made: must not appear
}{
	Ask:   "Make a one-page site for my bake sale: Kabulonga Primary School, Saturday 12 December 2026, 9am to 1pm. Cakes K30, banana bread K40, cupcakes K10.",
	Edit:  "Make the banana bread up to K45 and say we take mobile money.",
	Facts: []string{"Kabulonga Primary", "12 December 2026", "9am to 1pm", "K30", "K10"},
	Invented: []string{"baked by our pupils", "100% of proceeds", "cash is easiest", "donations", "volunteer",
		"9:00 in the morning"},
}

// CheckBakeSalePage lists what's wrong with a bake sale page against the facts given: a fact
// missing or reworded, or a claim the user never made. edited = after BakeSale.Edit.
func CheckBakeSalePage(html string, edited bool) []string {
	low := strings.ToLower(html)
	var out []string
	facts := append([]string(nil), BakeSale.Facts...)
	if edited {
		facts = append(facts, "K45", "mobile money")
	} else {
		facts = append(facts, "K40")
	}
	for _, f := range facts {
		if !strings.Contains(low, strings.ToLower(f)) {
			out = append(out, "missing: "+f)
		}
	}
	for _, c := range BakeSale.Invented {
		if strings.Contains(low, strings.ToLower(c)) && !strings.Contains(low, strings.ToLower(c)+" confirm") {
			out = append(out, "invented: "+c)
		}
	}
	return out
}
