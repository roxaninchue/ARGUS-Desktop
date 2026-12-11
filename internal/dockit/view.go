package dockit

// Views for the in-app file viewer (viewer_app.go): a workbook as a grid of cells and a deck as its slides, so the
// viewer draws a table and slide cards instead of the labelled text Read gives the model.

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
)

// Grid is one sheet of a workbook as rows of cell text (a formula cell shows its value).
type Grid struct {
	Sheets    []string   // every sheet, in workbook order
	Sheet     string     // the sheet shown
	Rows      [][]string // at most maxRows rows of at most maxCols cells, each row padded to Cols
	Cols      int        // columns shown
	TotalRows int        // rows the sheet has
	TotalCols int        // columns the sheet has
}

// XLSXGrid reads one sheet ("" = the active one) as a grid of at most maxRows × maxCols cells.
func XLSXGrid(data []byte, sheet string, maxRows, maxCols int) (*Grid, error) {
	if err := checkMagic(XLSX, data); err != nil {
		return nil, err
	}
	f, err := openXLSX(data)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	list := f.GetSheetList()
	if len(list) == 0 {
		return nil, errors.New("the workbook has no sheets")
	}
	if sheet == "" {
		if sheet = f.GetSheetName(f.GetActiveSheetIndex()); sheet == "" {
			sheet = list[0]
		}
	} else if found := matchSheet(list, sheet); found != "" {
		sheet = found
	} else {
		return nil, fmt.Errorf("no sheet called %q; the sheets are %s", sheet, quoteList(list))
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q couldn't be read: %v", sheet, err)
	}
	g := &Grid{Sheets: list, Sheet: sheet, TotalRows: len(rows)}
	for _, r := range rows {
		g.TotalCols = max(g.TotalCols, len(r))
	}
	if maxRows <= 0 {
		maxRows = 1000
	}
	if maxCols <= 0 {
		maxCols = 100
	}
	g.Cols = min(g.TotalCols, maxCols)
	for i := 0; i < len(rows) && i < maxRows; i++ {
		row := make([]string, g.Cols)
		copy(row, rows[i][:min(len(rows[i]), g.Cols)])
		g.Rows = append(g.Rows, row)
	}
	return g, nil
}

// Slide is one slide's text, a paragraph per line.
type Slide struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

// PPTXSlides returns a deck's slides in order.
func PPTXSlides(data []byte) ([]Slide, error) {
	if err := checkMagic(PPTX, data); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errNotZip("PowerPoint deck")
	}
	type ref struct {
		n    int
		name string
	}
	var refs []ref
	for _, name := range zipNames(zr, "ppt/slides/") {
		if m := slideName.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			refs = append(refs, ref{n, name})
		}
	}
	if len(refs) == 0 {
		return nil, errors.New("not a PowerPoint deck: it has no slides")
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].n < refs[j].n })
	out := make([]Slide, 0, len(refs))
	for i, r := range refs {
		body, err := zipFile(zr, r.name)
		if err != nil {
			return nil, err
		}
		out = append(out, Slide{N: i + 1, Text: slideText(body)})
	}
	return out, nil
}
