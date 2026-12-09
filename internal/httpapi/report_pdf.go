package httpapi

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// simplePDF renders plain Helvetica text into a minimal, valid PDF. It is
// intentionally dependency-free: reports are evidence summaries, not layout.
func simplePDF(lines []string) []byte {
	const (
		pageW   = 612
		pageH   = 792
		margin  = 50
		leading = 13
		maxRows = 52
	)
	var pages [][]string
	for len(lines) > 0 {
		n := maxRows
		if len(lines) < n {
			n = len(lines)
		}
		pages = append(pages, lines[:n])
		lines = lines[n:]
	}
	if len(pages) == 0 {
		pages = [][]string{{"Hackbot report"}}
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, 0, 8+len(pages)*2)
	add := func(s string) {
		offsets = append(offsets, buf.Len())
		buf.WriteString(s)
	}

	add("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	kids := make([]string, 0, len(pages))
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 3+i*2))
	}
	add(fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kids, " "), len(pages)))

	for i, pageLines := range pages {
		pageObj := 3 + i*2
		contentObj := pageObj + 1
		add(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 4 0 R >> >> /Contents %d 0 R >>\nendobj\n", pageObj, pageW, pageH, contentObj))
		var stream strings.Builder
		stream.WriteString("BT\n/F1 10 Tf\n")
		fmt.Fprintf(&stream, "%d TL\n%d %d Td\n", leading, margin, pageH-margin)
		for _, line := range pageLines {
			stream.WriteString("(")
			stream.WriteString(pdfEscape(line))
			stream.WriteString(") Tj\nT*\n")
		}
		stream.WriteString("ET\n")
		content := stream.String()
		add(fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", contentObj, len(content), content))
	}

	fontObj := 3 + len(pages)*2
	add(fmt.Sprintf("%d 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n", fontObj))

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefPos)
	return buf.Bytes()
}

func pdfEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\t':
			b.WriteString("  ")
		default:
			if r >= 32 && r < 127 {
				b.WriteRune(r)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

func pdfInt(v int) string { return strconv.Itoa(v) }
