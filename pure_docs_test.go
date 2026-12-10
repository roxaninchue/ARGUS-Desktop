package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/dockit"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureDocApp is pureWriteApp with the document tools sent beside the readers and writers.
func pureDocApp(t *testing.T, mode string) (*App, *session) {
	t.Helper()
	a, s, _ := pureWriteApp(t, mode)
	pureToolsHook = func() []llm.Tool { return append(pureWriteSet(), pureDocTools()...) }
	return a, s
}

// docTurn runs one turn where the model makes call, then answers; it returns the call's result.
func docTurn(t *testing.T, a *App, s *session, user string, call llm.ToolCall) string {
	t.Helper()
	n := 0
	var result string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			result = last.Content
		}
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{call}, Finish: "tool_calls"}, nil
		}
		o.OnText("Done.")
		return &llm.Result{Text: "Done.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: user})
	a.run(context.Background(), s)
	return result
}

func writeDoc(t *testing.T, dir, name string, c dockit.Content) string {
	t.Helper()
	b, err := dockit.Build(name, c)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b.Data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func docText(t *testing.T, p string, opt dockit.ReadOptions) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	d, err := dockit.Read(p, b, opt)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return d.Text
}

// A PDF the user asked for: the card shows its text as a diff, a yes writes a real PDF, and the result is a fact.
func TestDocWriteCreatesPDFWithCard(t *testing.T) {
	a, s := pureDocApp(t, "ask")
	var cards []cardSeen
	pureWriteHook = func(p, d string) bool { cards = append(cards, cardSeen{p, d}); return true }
	args, _ := json.Marshal(map[string]any{"path": "out/report.pdf", "content": "# Trip Plan\n\n- Day 1: Lusaka\n- Day 2: Livingstone\n\n| Item | Cost |\n|---|---|\n| Bus | 350 |"})
	res := docTurn(t, a, s, "make me a PDF of the trip plan", fileCall("d1", "doc_write", string(args)))
	if !strings.HasPrefix(res, "Wrote out/report.pdf (new file): 1 page, 1 heading, 1 list, 1 table.") {
		t.Fatalf("result: %q", res)
	}
	if len(cards) != 1 || cards[0].path != filepath.Join("out", "report.pdf") {
		t.Fatalf("cards: %+v", cards)
	}
	for _, want := range []string{"--- /dev/null", "+++ b/out/report.pdf", "+Trip Plan", "+• Day 1: Lusaka", "+Bus 350"} {
		if !strings.Contains(cards[0].diff, want) {
			t.Fatalf("diff lacks %q:\n%s", want, cards[0].diff)
		}
	}
	got := docText(t, filepath.Join(a.prefs.Folder, "out", "report.pdf"), dockit.ReadOptions{})
	if !strings.Contains(got, "Day 2: Livingstone") || !strings.Contains(got, "Bus 350") {
		t.Fatalf("pdf text: %q", got)
	}
	if w := s.writtenFiles(); len(w) != 1 {
		t.Fatalf("Changes lists %d files", len(w))
	}
}

// A declined card writes nothing; Plan mode writes nothing and shows no card; a write nobody asked for is held.
func TestDocWriteHeldDeclinedAndPlan(t *testing.T) {
	a, s := pureDocApp(t, "ask")
	pureWriteHook = func(string, string) bool { return false }
	res := docTurn(t, a, s, "write the budget as an excel workbook", fileCall("d1", "doc_write", `{"path":"b.xlsx","sheets":[{"name":"B","rows":[["a","1"]]}]}`))
	if res != "Not written: the user declined this change." {
		t.Fatalf("declined: %q", res)
	}
	if _, err := os.Stat(filepath.Join(a.prefs.Folder, "b.xlsx")); err == nil {
		t.Fatal("a declined workbook was written")
	}

	a2, s2 := pureDocApp(t, "ask")
	shown := false
	pureWriteHook = func(string, string) bool { shown = true; return true }
	res = docTurn(t, a2, s2, "what's the capital of Zambia?", fileCall("d1", "doc_write", `{"path":"x.pdf","content":"Lusaka"}`))
	if !strings.HasPrefix(res, "Not written: the user didn't ask for a file") || shown {
		t.Fatalf("unasked: %q (card %v)", res, shown)
	}

	a3, s3 := pureDocApp(t, "autopilot")
	a3.prefs.Composer.WorkMode = "plan"
	res = a3.pureRun(withDeclines(context.Background()), s3, fileCall("d", "doc_write", `{"path":"p.docx","content":"x"}`))
	if res != "Not written: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	res = a3.pureRun(withDeclines(context.Background()), s3, fileCall("d", "doc_edit", `{"path":"p.docx","append":"x"}`))
	if res != "Not written: Plan mode." {
		t.Fatalf("plan edit: %q", res)
	}
}

// file_write on a .docx path writes a real Word document, not Markdown text in a file named .docx.
func TestFileWriteOnDocxBecomesDocWrite(t *testing.T) {
	a, s := pureDocApp(t, "autopilot")
	res := docTurn(t, a, s, "save this as notes.docx", fileCall("w", "write_file", `{"file_path":"notes.docx","contents":"# Notes\n\nBring the **contract**."}`))
	if !strings.HasPrefix(res, "Wrote notes.docx (new file)") {
		t.Fatalf("result: %q", res)
	}
	p := filepath.Join(a.prefs.Folder, "notes.docx")
	if got := docText(t, p, dockit.ReadOptions{}); got != "# Notes\nBring the contract." {
		t.Fatalf("docx text: %q", got)
	}
	// called straight through the write handler (bots and agents do), the same holds
	res = a.pureWriteRun(withDeclines(context.Background()), s, fileCall("w", "file_write", `{"path":"direct.xlsx","content":"| a | b |\n|---|---|\n| 1 | 2 |"}`))
	if !strings.HasPrefix(res, "Wrote direct.xlsx (new file): 1 sheet") {
		t.Fatalf("direct: %q", res)
	}
	if got := docText(t, filepath.Join(a.prefs.Folder, "direct.xlsx"), dockit.ReadOptions{}); !strings.Contains(got, "2 | 1 | 2") {
		t.Fatalf("xlsx text: %q", got)
	}
}

// Reading: doc_read, its aliases and file_read on a document all return its text; reads never ask.
func TestDocReadAndAliases(t *testing.T) {
	a, s := pureDocApp(t, "ask")
	pureWriteHook = func(string, string) bool { t.Fatal("a read showed a card"); return false }
	var md strings.Builder
	for i := 1; i <= 3; i++ {
		md.WriteString("# Section " + string(rune('0'+i)) + "\n\n" + strings.Repeat("Words on this page. ", 400) + "\n\n")
	}
	writeDoc(t, a.prefs.Folder, "big.pdf", dockit.Content{Markdown: md.String()})
	writeDoc(t, a.prefs.Folder, "t.xlsx", dockit.Content{Sheets: []dockit.Sheet{{Name: "S", Rows: [][]any{{"k", "v"}, {"x", 2.0}}}}})

	res := docTurn(t, a, s, "what's in big.pdf?", fileCall("r", "read_pdf", `{"file_path":"big.pdf","page":"2"}`))
	if !strings.HasPrefix(res, "big.pdf (PDF, ") || !strings.Contains(res, "--- Page 2 ---") || strings.Contains(res, "--- Page 1 ---") {
		t.Fatalf("read_pdf page 2: %q", res[:min(200, len(res))])
	}
	res = docTurn(t, a, s, "and the workbook?", fileCall("r", "file_read", `{"path":"t.xlsx"}`))
	if !strings.HasPrefix(res, "t.xlsx (Excel workbook):\n") || !strings.Contains(res, "2 | x | 2") {
		t.Fatalf("file_read on xlsx: %q", res)
	}
	res = a.pureRun(withDeclines(context.Background()), s, fileCall("r", "doc_read", `{"path":"big.pdf"}`))
	if len(res) > pureFileCap+400 || !strings.Contains(res, "reads on.]") {
		t.Fatalf("a long PDF isn't cut with how to read on (%d chars): %q", len(res), res[len(res)-min(300, len(res)):])
	}
	for _, c := range []struct{ args, want string }{
		{`{"path":"missing.pdf"}`, "Not read: missing.pdf doesn't exist."},
		{`{"path":"old.doc"}`, "Not read: old.doc: the old Word format (.doc) isn't supported; save it as .docx."},
		{`{}`, "Not run: the call had no path."},
	} {
		if got := a.pureRun(withDeclines(context.Background()), s, fileCall("r", "doc_read", c.args)); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want %q", c.args, got, c.want)
		}
	}
	os.WriteFile(filepath.Join(a.prefs.Folder, "fake.pdf"), []byte("just text"), 0o644)
	if got := a.pureRun(withDeclines(context.Background()), s, fileCall("r", "doc_read", `{"path":"fake.pdf"}`)); !strings.HasPrefix(got, "Not read: fake.pdf: not a PDF") {
		t.Errorf("fake pdf: %q", got)
	}
	// several files at once, one of them a document
	os.WriteFile(filepath.Join(a.prefs.Folder, "a.txt"), []byte("plain\n"), 0o644)
	res = a.pureRun(withDeclines(context.Background()), s, fileCall("r", "file_read", `{"paths":["a.txt","t.xlsx"]}`))
	if !strings.Contains(res, "== a.txt ==") || !strings.Contains(res, "plain") || !strings.Contains(res, "2 | x | 2") {
		t.Fatalf("many: %q", res)
	}
}

// doc_edit changes a workbook's cells and a Word document's text, with the card's diff showing just that change.
func TestDocEditWorkbookAndWord(t *testing.T) {
	a, s := pureDocApp(t, "ask")
	var cards []cardSeen
	pureWriteHook = func(p, d string) bool { cards = append(cards, cardSeen{p, d}); return true }
	x := writeDoc(t, a.prefs.Folder, "budget.xlsx", dockit.Content{Sheets: []dockit.Sheet{
		{Name: "Budget", Rows: [][]any{{"Item", "Cost"}, {"Rent", 5000.0}, {"Total", "=SUM(B2:B2)"}}},
		{Name: "Other", Rows: [][]any{{"keep"}}},
	}})
	res := docTurn(t, a, s, "set rent to 5500 in budget.xlsx and add water", fileCall("e", "update_cells",
		`{"path":"budget.xlsx","cells":{"B2":5500},"append_rows":[["Water","300"]]}`))
	if res != `Edited budget.xlsx: set 1 cell in "Budget" (B2); added 1 row to "Budget" (rows 4-4).` {
		t.Fatalf("result: %q", res)
	}
	if len(cards) != 1 || !strings.Contains(cards[0].diff, "-2 | Rent | 5000") || !strings.Contains(cards[0].diff, "+2 | Rent | 5500") ||
		!strings.Contains(cards[0].diff, "+4 | Water | 300") || strings.Contains(cards[0].diff, "-1 | keep") || strings.Contains(cards[0].diff, "+1 | keep") {
		t.Fatalf("card: %+v", cards)
	}
	if got := docText(t, x, dockit.ReadOptions{}); !strings.Contains(got, "3 | Total | 5500 {=SUM(B2:B2)}") {
		t.Fatalf("after: %q", got)
	}
	if got := docText(t, x, dockit.ReadOptions{Sheet: "Other"}); !strings.Contains(got, "1 | keep") {
		t.Fatalf("other sheet: %q", got)
	}

	w := writeDoc(t, a.prefs.Folder, "letter.docx", dockit.Content{Markdown: "# Letter\n\nDear Mr **Phiri**,\n\nThanks."})
	res = docTurn(t, a, s, "change Phiri to Banda in letter.docx", fileCall("e", "doc_edit", `{"path":"letter.docx","old_str":"Mr Phiri","new_str":"Ms Banda"}`))
	if res != "Edited letter.docx: replaced 1 passage." {
		t.Fatalf("docx: %q", res)
	}
	if got := docText(t, w, dockit.ReadOptions{}); got != "# Letter\nDear Ms Banda,\nThanks." {
		t.Fatalf("docx text: %q", got)
	}
	for _, c := range []struct{ args, want string }{
		{`{"path":"letter.docx","old_text":"nobody","new_text":"x"}`, "Not written: old_text not found in letter.docx. doc_read shows its text as it is now."},
		{`{"path":"letter.docx"}`, "Not written: the call changes nothing."},
		{`{"path":"letter.docx","new_text":"x"}`, "Not written: the call had new_text but no old_text"},
		{`{"path":"nope.docx","append":"x"}`, "Not written: nope.docx doesn't exist. doc_write creates a new document."},
		{`{"path":"budget.xlsx","old_text":"Rent","new_text":"Lease"}`, "Not written: budget.xlsx: a workbook is edited by cell"},
		{`{"path":"budget.xlsx","cells":{"Q0":"1"}}`, `Not written: budget.xlsx: "Q0" is not a cell address`},
		{`{"path":"deck.pptx","append":"x"}`, "Not written: deck.pptx: PowerPoint decks can be read but not written or edited"},
	} {
		if got := a.pureRun(withDeclines(context.Background()), s, fileCall("e", "doc_edit", c.args)); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.args, got, c.want)
		}
	}
}

// Rewriting a document with the same text writes nothing and shows no card.
func TestDocWriteSameContent(t *testing.T) {
	a, s := pureDocApp(t, "ask")
	writeDoc(t, a.prefs.Folder, "same.docx", dockit.Content{Markdown: "# A\n\nB"})
	shown := false
	pureWriteHook = func(string, string) bool { shown = true; return true }
	res := docTurn(t, a, s, "write same.docx", fileCall("w", "doc_write", `{"path":"same.docx","content":"# A\n\nB"}`))
	if res != "Not written: same.docx already has this content." || shown {
		t.Fatalf("%q (card %v)", res, shown)
	}
}

// The model's names and argument keys for documents reach the three tools; a text tool on a document path is
// answered by the document tool when it is sent.
func TestDocFixCalls(t *testing.T) {
	sent := []string{pureShellName, pureReadName, pureListName, pureSearchName, pureWriteName, pureEditName, pureDocReadName, pureDocWriteName, pureDocEditName}
	cases := []struct{ name, args, wantName, wantArgs string }{
		{"read_pdf", `{"file_path":"a.pdf","page_range":"1-2"}`, "doc_read", `{"pages":"1-2","path":"a.pdf"}`},
		{"readExcel", `{"filename":"b.xlsx","sheet_name":"S","start_line":5,"max_lines":10}`, "doc_read", `{"limit":10,"offset":5,"path":"b.xlsx","sheet":"S"}`},
		{"create_pdf", `{"file_path":"c.pdf","markdown":"# Hi"}`, "doc_write", `{"content":"# Hi","path":"c.pdf"}`},
		{"create_spreadsheet", `{"path":"d.xlsx","rows":[["a",1]]}`, "doc_write", `{"path":"d.xlsx","sheets":[{"name":"","rows":[["a",1]]}]}`},
		{"edit_excel", `{"path":"e.xlsx","values":{"A1":"x"},"sheet":"S"}`, "doc_edit", `{"cells":{"A1":"x"},"path":"e.xlsx","sheet":"S"}`},
		{"file_read", `{"path":"f.docx"}`, "doc_read", `{"path":"f.docx"}`},
		{"cat", `{"command":"cat g.pptx"}`, "doc_read", `{"path":"g.pptx"}`},
		{"write_file", `{"file_path":"h.pdf","contents":"x"}`, "doc_write", `{"content":"x","path":"h.pdf"}`},
		{"str_replace", `{"path":"i.docx","old_str":"a","new_str":"b"}`, "doc_edit", `{"new_text":"b","old_text":"a","path":"i.docx"}`},
		{"file_write", `{"path":"j.md","content":"x"}`, "file_write", `{"path":"j.md","content":"x"}`},
		{"file_read", `{"path":"k.txt"}`, "file_read", `{"path":"k.txt"}`},
	}
	for _, c := range cases {
		out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", c.name, c.args)}, sent...)
		got := out[0]
		if got.Function.Name != c.wantName {
			t.Errorf("%s %s → %s, want %s", c.name, c.args, got.Function.Name, c.wantName)
			continue
		}
		var g, w any
		json.Unmarshal([]byte(got.Function.Arguments), &g)
		json.Unmarshal([]byte(c.wantArgs), &w)
		gb, _ := json.Marshal(g)
		wb, _ := json.Marshal(w)
		if string(gb) != string(wb) {
			t.Errorf("%s args = %s, want %s", c.name, gb, wb)
		}
	}
	// without the document tools sent, a text tool keeps its own name
	out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", "file_read", `{"path":"a.pdf"}`)}, pureShellName, pureReadName)
	if out[0].Function.Name != pureReadName {
		t.Errorf("no doc tools: %s", out[0].Function.Name)
	}
}

// The three schemas are valid for strict validators, give no instructions, and stay small.
func TestDocToolSchemas(t *testing.T) {
	for _, tl := range pureDocTools() {
		checkToolSchema(t, tl)
		b, _ := json.Marshal(tl)
		d := strings.ToLower(string(b))
		for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "prefer"} {
			if strings.Contains(d, x) {
				t.Errorf("%s gives an instruction (%q)", tl.Function.Name, x)
			}
		}
	}
	if b, _ := json.Marshal(pureDocTools()); len(b) > 3200 {
		t.Errorf("document schemas are %d bytes", len(b))
	}
	names := []string{}
	for _, tl := range pureSet() {
		names = append(names, tl.Function.Name)
	}
	if j := strings.Join(names, ","); !strings.Contains(j, ",doc_read,doc_write,doc_edit,") && !strings.HasSuffix(j, ",doc_read,doc_write,doc_edit") {
		t.Errorf("pureSet: %s", j)
	}
	pureDocsOn = false
	for _, tl := range pureSet() {
		if isPureDoc(tl.Function.Name) {
			t.Error("pureDocsOn=false still sends " + tl.Function.Name)
		}
	}
	pureDocsOn = true
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureShellName, pureDocReadName, pureDocWriteName, pureDocEditName)
	for _, want := range []string{"doc_read, which reads a PDF, Word, Excel or PowerPoint file as text", "doc_write, which creates or replaces a PDF, Word, Excel or Markdown file", "doc_edit, which changes a Word, Excel or Markdown file in place"} {
		if !strings.Contains(line, want) {
			t.Errorf("tools line lacks %q: %s", want, line)
		}
	}
}

// A document attached to a message travels as its text.
func TestAttachedDocumentIsInlined(t *testing.T) {
	dir := t.TempDir()
	p := writeDoc(t, dir, "brief.docx", dockit.Content{Markdown: "# Brief\n\nLaunch on the 25th."})
	var b strings.Builder
	out := inlineAttach(&b, []llm.Attach{{Path: p, Kind: "file", Size: 100}})
	if !strings.Contains(b.String(), `kind="document"`) || !strings.Contains(b.String(), "# Brief\nLaunch on the 25th.") || out[0].Note != "inlined" {
		t.Fatalf("attached: %q (%+v)", b.String(), out)
	}
	bad := filepath.Join(dir, "broken.pdf")
	os.WriteFile(bad, []byte("%PDF-1.4\n\x00\x01\x02\xff\xfe garbage \x00"), 0o644)
	b.Reset()
	out = inlineAttach(&b, []llm.Attach{{Path: bad, Kind: "file", Size: 15}})
	if !strings.Contains(b.String(), "doc_read says why") || out[0].Note != "path only" {
		t.Fatalf("broken: %q", b.String())
	}
}

// The receipt check counts the document tools: a reply saying it created a file is backed by doc_write.
func TestDocToolsBackClaims(t *testing.T) {
	if !writes[pureDocWriteName] || !writes[pureDocEditName] {
		t.Fatal("doc_write and doc_edit don't back a claim of a changed file")
	}
	if pureChanges(pureDocReadName, `{"path":"a.pdf"}`) || !pureChanges(pureDocWriteName, `{"path":"a.pdf"}`) {
		t.Fatal("pureChanges")
	}
	if !botRunsPure(pureDocReadName) || !botFileTool(pureDocEditName) {
		t.Fatal("bots don't run the document tools")
	}
}
