package dockit

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PowerPoint decks (.pptx) are read only: each slide's text, paragraph by paragraph, under a "--- Slide N ---" line,
// in the order the slides are numbered in the file.

var slideName = regexp.MustCompile(`^ppt/slides/slide([0-9]+)\.xml$`)

func readPPTX(data []byte) (string, int, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", 0, errNotZip("PowerPoint deck")
	}
	type slide struct {
		n    int
		name string
	}
	var slides []slide
	for _, name := range zipNames(zr, "ppt/slides/") {
		if m := slideName.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			slides = append(slides, slide{n, name})
		}
	}
	if len(slides) == 0 {
		return "", 0, fmt.Errorf("not a PowerPoint deck: it has no slides")
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].n < slides[j].n })
	var b strings.Builder
	for i, s := range slides {
		body, err := zipFile(zr, s.name)
		if err != nil {
			return "", 0, err
		}
		fmt.Fprintf(&b, "--- Slide %d ---\n", i+1)
		t := slideText(body)
		if t == "" {
			t = "(no text on this slide)"
		}
		b.WriteString(t + "\n\n")
	}
	return strings.TrimSpace(b.String()), len(slides), nil
}

// slideText is the text of a slide's <a:p> paragraphs, one per line.
func slideText(body []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(body))
	var lines []string
	var cur strings.Builder
	inT, depth := false, 0
	for {
		t, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "p":
				if depth == 0 {
					cur.Reset()
				}
				depth++
			case "t":
				inT = true
			case "br":
				cur.WriteByte(' ')
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				inT = false
			case "p":
				depth--
				if depth == 0 {
					if s := strings.TrimSpace(cur.String()); s != "" {
						lines = append(lines, s)
					}
				}
			}
		case xml.CharData:
			if inT {
				cur.Write(e)
			}
		}
	}
	return strings.Join(lines, "\n")
}
