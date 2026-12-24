// SPDX-License-Identifier: MIT

package samplepicture

import (
	"bytes"
	"fmt"
	"strings"
)

// Letter is a PDF of one page in US Letter size, with a heading and lines of text in Helvetica, a
// typeface every reader of PDF brings along. A line with a tab has its second part at the right.
func Letter(heading string, lines []string) []byte {
	var page strings.Builder
	write := func(font string, size, x, y int, text string) {
		text = strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(text)
		fmt.Fprintf(&page, "BT /%s %d Tf %d %d Td (%s) Tj ET\n", font, size, x, y, text)
	}
	write("B", 22, 72, 700, heading)
	for i, line := range lines {
		y := 660 - 20*i
		name, amount, two := strings.Cut(line, "\t")
		write("F", 12, 72, y, name)
		if two {
			write("F", 12, 460, y, amount)
		}
	}

	var file bytes.Buffer
	file.WriteString("%PDF-1.4\n")
	parts := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F 5 0 R /B 6 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>",
	}
	at := make([]int, len(parts))
	for i, part := range parts {
		at[i] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", i+1, part)
	}
	table := file.Len()
	fmt.Fprintf(&file, "xref\n0 %d\n0000000000 65535 f \n", len(parts)+1)
	for _, start := range at {
		fmt.Fprintf(&file, "%010d 00000 n \n", start)
	}
	fmt.Fprintf(&file, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(parts)+1, table)
	return file.Bytes()
}
