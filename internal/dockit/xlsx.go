package dockit

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Excel workbooks (.xlsx, .xlsm): read as rows with their cell addresses, written from rows of values, and edited
// cell by cell. Edits go through excelize, which keeps the workbook's styles, other sheets, charts and macros.
// Every workbook written or edited here is marked to recalculate when it is next opened, so formulas never show a
// stale value.

// Sheet is one sheet to write: its name and its rows, top to bottom. A value is a number, a bool, a string (one that
// starts with "=" is a formula), or nil for an empty cell.
type Sheet struct {
	Name string
	Rows [][]any
}

const (
	xlsxRowsPerRead = 200 // rows read returns when the call names no limit
	xlsxMaxCols     = 60  // columns shown per row; the rest are counted
)

func openXLSX(data []byte) (*excelize.File, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "zip"):
			return nil, errNotZip("Excel workbook")
		case strings.Contains(strings.ToLower(msg), "password") || strings.Contains(strings.ToLower(msg), "encrypt"):
			return nil, errors.New("the workbook is password-protected, so it can't be read")
		}
		return nil, fmt.Errorf("the workbook couldn't be read: %s", msg)
	}
	return f, nil
}

// readXLSX returns the rows of one sheet (the active one when sheet is ""), from row offset (1-based) for limit
// rows, with a header naming every sheet. A cell with a formula shows its value, then the formula in {=…}.
func readXLSX(data []byte, sheet string, offset, limit int) (text string, err error) {
	f, err := openXLSX(data)
	if err != nil {
		return "", err
	}
	defer f.Close()
	list := f.GetSheetList()
	if len(list) == 0 {
		return "", errors.New("the workbook has no sheets")
	}
	if sheet == "" {
		sheet = f.GetSheetName(f.GetActiveSheetIndex())
		if sheet == "" {
			sheet = list[0]
		}
	} else if found := matchSheet(list, sheet); found != "" {
		sheet = found
	} else {
		return "", fmt.Errorf("no sheet called %q; the sheets are %s", sheet, quoteList(list))
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		return "", fmt.Errorf("sheet %q couldn't be read: %v", sheet, err)
	}
	if offset < 1 {
		offset = 1
	}
	if limit <= 0 {
		limit = xlsxRowsPerRead
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Workbook sheets: %s.\n", quoteList(list))
	if len(rows) == 0 {
		fmt.Fprintf(&b, "Sheet %q is empty.", sheet)
		return b.String(), nil
	}
	// The range is worked out from the rows: the dimension a file stores can be stale.
	lastCell, _ := excelize.CoordinatesToCellName(max(cols, 1), len(rows))
	fmt.Fprintf(&b, "Sheet %q: %d row%s, %d column%s (range A1:%s)", sheet, len(rows), plural(len(rows)), cols, plural(cols), lastCell)
	b.WriteString(". Cells are \"|\"-separated; a formula cell shows its value, then {=formula}.\n")
	if offset > len(rows) {
		fmt.Fprintf(&b, "There are no rows from row %d on.", offset)
		return b.String(), nil
	}
	end := min(len(rows), offset+limit-1)
	shown := min(cols, xlsxMaxCols)
	head := []string{"row"}
	for c := 1; c <= shown; c++ {
		name, _ := excelize.ColumnNumberToName(c)
		head = append(head, name)
	}
	b.WriteString(strings.Join(head, " | ") + "\n")
	for r := offset; r <= end; r++ {
		row := rows[r-1]
		cells := []string{strconv.Itoa(r)}
		for c := 1; c <= shown; c++ {
			v := ""
			if c <= len(row) {
				v = row[c-1]
			}
			ref, _ := excelize.CoordinatesToCellName(c, r)
			if fm, _ := f.GetCellFormula(sheet, ref); fm != "" {
				if calc, err := f.CalcCellValue(sheet, ref); err == nil && calc != "" {
					v = calc
				}
				v += " {=" + strings.TrimPrefix(fm, "=") + "}"
			}
			cells = append(cells, cellText(v))
		}
		line := strings.Join(cells, " | ")
		if len(row) > shown {
			line += fmt.Sprintf(" | … %d more columns", len(row)-shown)
		}
		b.WriteString(strings.TrimRight(line, " |") + "\n")
	}
	if end < len(rows) {
		fmt.Fprintf(&b, "Rows %d-%d of %d shown; offset %d reads on.", offset, end, len(rows), end+1)
	} else if offset > 1 {
		fmt.Fprintf(&b, "Rows %d-%d of %d shown.", offset, end, len(rows))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// cellText keeps a cell on one line of the listing.
func cellText(v string) string {
	v = strings.ReplaceAll(v, "\r\n", "\n")
	v = strings.ReplaceAll(v, "\n", "\\n")
	return strings.ReplaceAll(v, "|", "\\|")
}

func matchSheet(list []string, name string) string {
	for _, s := range list {
		if s == name {
			return s
		}
	}
	for _, s := range list {
		if strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(name)) {
			return s
		}
	}
	return ""
}

func quoteList(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}

// numberRe is a plain decimal number written as text ("12", "-3.5"), with no leading zero that would be lost
// ("007" stays text).
var numberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]+)?$`)

// setCell writes one value: numbers as numbers, "=…" as a formula, nil or "" as an empty cell.
func setCell(f *excelize.File, sheet, ref string, v any) error {
	switch x := v.(type) {
	case nil:
		if err := f.SetCellFormula(sheet, ref, ""); err != nil {
			return err
		}
		return f.SetCellValue(sheet, ref, nil)
	case string:
		t := x
		switch {
		case strings.HasPrefix(t, "=") && len(strings.TrimSpace(t)) > 1:
			if err := f.SetCellValue(sheet, ref, nil); err != nil {
				return err
			}
			return f.SetCellFormula(sheet, ref, strings.TrimPrefix(strings.TrimSpace(t), "="))
		case t == "":
			if err := f.SetCellFormula(sheet, ref, ""); err != nil {
				return err
			}
			return f.SetCellValue(sheet, ref, nil)
		case numberRe.MatchString(t):
			n, err := strconv.ParseFloat(t, 64)
			if err == nil {
				if err := f.SetCellFormula(sheet, ref, ""); err != nil {
					return err
				}
				return f.SetCellValue(sheet, ref, n)
			}
		}
		if err := f.SetCellFormula(sheet, ref, ""); err != nil {
			return err
		}
		return f.SetCellStr(sheet, ref, t)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("%s: %v is not a number a spreadsheet can hold", ref, x)
		}
		if err := f.SetCellFormula(sheet, ref, ""); err != nil {
			return err
		}
		return f.SetCellValue(sheet, ref, x)
	case bool, int, int64:
		if err := f.SetCellFormula(sheet, ref, ""); err != nil {
			return err
		}
		return f.SetCellValue(sheet, ref, x)
	default:
		if err := f.SetCellFormula(sheet, ref, ""); err != nil {
			return err
		}
		return f.SetCellStr(sheet, ref, fmt.Sprint(x))
	}
}

func recalcOnOpen(f *excelize.File) error {
	on := true
	return f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &on})
}

// BuildXLSX writes a new workbook. A sheet's first row is set in bold and frozen when every cell in it is text and the
// sheet has more rows below it. Columns are sized to their content.
func BuildXLSX(sheets []Sheet) ([]byte, error) {
	if len(sheets) == 0 {
		return nil, errors.New("there are no sheets to write")
	}
	f := excelize.NewFile()
	defer f.Close()
	seen := map[string]bool{}
	for i, sh := range sheets {
		name := strings.TrimSpace(sh.Name)
		if name == "" {
			name = fmt.Sprintf("Sheet%d", i+1)
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("two sheets are called %q", name)
		}
		seen[strings.ToLower(name)] = true
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return nil, fmt.Errorf("sheet name %q: %v", name, err)
			}
		} else if _, err := f.NewSheet(name); err != nil {
			return nil, fmt.Errorf("sheet name %q: %v", name, err)
		}
		if err := fillSheet(f, name, sh.Rows, 1); err != nil {
			return nil, err
		}
		if headerRow(sh.Rows) {
			style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true},
				Border: []excelize.Border{{Type: "bottom", Color: "808080", Style: 1}}})
			if err != nil {
				return nil, err
			}
			last, _ := excelize.CoordinatesToCellName(len(sh.Rows[0]), 1)
			if err := f.SetCellStyle(name, "A1", last, style); err != nil {
				return nil, err
			}
			if err := f.SetPanes(name, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
				return nil, err
			}
		}
		if err := fitColumns(f, name, sh.Rows); err != nil {
			return nil, err
		}
	}
	f.SetActiveSheet(0)
	if err := recalcOnOpen(f); err != nil {
		return nil, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func fillSheet(f *excelize.File, sheet string, rows [][]any, startRow int) error {
	for ri, row := range rows {
		for ci, v := range row {
			if v == nil {
				continue
			}
			ref, err := excelize.CoordinatesToCellName(ci+1, startRow+ri)
			if err != nil {
				return err
			}
			if err := setCell(f, sheet, ref, v); err != nil {
				return fmt.Errorf("%s!%s: %v", sheet, ref, err)
			}
		}
	}
	return nil
}

func headerRow(rows [][]any) bool {
	if len(rows) < 2 || len(rows[0]) == 0 {
		return false
	}
	for _, v := range rows[0] {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" || strings.HasPrefix(s, "=") || numberRe.MatchString(s) {
			return false
		}
	}
	return true
}

func fitColumns(f *excelize.File, sheet string, rows [][]any) error {
	widths := map[int]int{}
	for _, row := range rows {
		for ci, v := range row {
			if v == nil {
				continue
			}
			s := fmt.Sprint(v)
			if strings.HasPrefix(s, "=") {
				s = "0000000000" // a formula's value, not its text
			}
			widths[ci] = max(widths[ci], len([]rune(s)))
		}
	}
	for ci, w := range widths {
		col, err := excelize.ColumnNumberToName(ci + 1)
		if err != nil {
			return err
		}
		if err := f.SetColWidth(sheet, col, col, float64(min(60, max(8, w+2)))); err != nil {
			return err
		}
	}
	return nil
}

// CellEdit is one change to a workbook's cells.
type CellEdit struct {
	Sheet      string         // the sheet the edit is on ("" = the active sheet); created when missing
	Cells      map[string]any // address ("B2", or "Sheet!B2") to value; "" or nil empties the cell
	AppendRows [][]any        // rows added below the sheet's last row
}

var sheetRef = regexp.MustCompile(`^(?:'((?:[^']|'')+)'|([^!]+))!([A-Za-z]{1,3}[0-9]{1,7})$`)

// EditXLSX applies an edit and returns the new workbook and a summary of what changed.
func EditXLSX(data []byte, e CellEdit) ([]byte, string, error) {
	f, err := openXLSX(data)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	if len(e.Cells) == 0 && len(e.AppendRows) == 0 {
		return nil, "", errors.New("the edit changes nothing: give cells or append_rows")
	}
	list := f.GetSheetList()
	base := strings.TrimSpace(e.Sheet)
	created := []string{}
	resolve := func(name string) (string, error) {
		if name == "" {
			n := f.GetSheetName(f.GetActiveSheetIndex())
			if n == "" && len(list) > 0 {
				n = list[0]
			}
			return n, nil
		}
		if s := matchSheet(f.GetSheetList(), name); s != "" {
			return s, nil
		}
		if _, err := f.NewSheet(name); err != nil {
			return "", fmt.Errorf("sheet name %q: %v", name, err)
		}
		created = append(created, name)
		return name, nil
	}
	baseSheet, err := resolve(base)
	if err != nil {
		return nil, "", err
	}
	// cells, in a fixed order so the summary and any error are the same every time
	type cell struct{ sheet, ref string }
	keys := make([]string, 0, len(e.Cells))
	for k := range e.Cells {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	perSheet := map[string][]string{}
	var sheetOrder []string
	for _, k := range keys {
		addr := strings.TrimSpace(k)
		sheet, ref := baseSheet, addr
		if m := sheetRef.FindStringSubmatch(addr); m != nil {
			name := m[2]
			if m[1] != "" {
				name = strings.ReplaceAll(m[1], "''", "'")
			}
			if sheet, err = resolve(strings.TrimSpace(name)); err != nil {
				return nil, "", err
			}
			ref = m[3]
		}
		ref = strings.ToUpper(strings.ReplaceAll(ref, "$", ""))
		if _, _, err := excelize.CellNameToCoordinates(ref); err != nil {
			return nil, "", fmt.Errorf("%q is not a cell address (like B2 or Sheet1!B2)", k)
		}
		if err := setCell(f, sheet, ref, e.Cells[k]); err != nil {
			return nil, "", fmt.Errorf("%s!%s: %v", sheet, ref, err)
		}
		if _, ok := perSheet[sheet]; !ok {
			sheetOrder = append(sheetOrder, sheet)
		}
		perSheet[sheet] = append(perSheet[sheet], ref)
	}
	var parts []string
	for _, s := range sheetOrder {
		refs := perSheet[s]
		sort.Slice(refs, func(i, j int) bool {
			ci, ri, _ := excelize.CellNameToCoordinates(refs[i])
			cj, rj, _ := excelize.CellNameToCoordinates(refs[j])
			if ri != rj {
				return ri < rj
			}
			return ci < cj
		})
		show := refs
		if len(show) > 12 {
			show = append(append([]string{}, refs[:12]...), fmt.Sprintf("… %d more", len(refs)-12))
		}
		parts = append(parts, fmt.Sprintf("set %d cell%s in %q (%s)", len(refs), plural(len(refs)), s, strings.Join(show, ", ")))
	}
	if len(e.AppendRows) > 0 {
		rows, err := f.GetRows(baseSheet)
		if err != nil {
			return nil, "", err
		}
		start := len(rows) + 1
		if err := fillSheet(f, baseSheet, e.AppendRows, start); err != nil {
			return nil, "", err
		}
		end := start + len(e.AppendRows) - 1
		parts = append(parts, fmt.Sprintf("added %d row%s to %q (rows %d-%d)", len(e.AppendRows), plural(len(e.AppendRows)), baseSheet, start, end))
	}
	if len(created) > 0 {
		parts = append([]string{"created sheet " + quoteList(created)}, parts...)
	}
	if err := recalcOnOpen(f); err != nil {
		return nil, "", err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", err
	}
	return buf.Bytes(), strings.Join(parts, "; "), nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
