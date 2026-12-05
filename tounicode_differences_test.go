package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// TestToUnicodeOverEncoding checks that a font with a /ToUnicode CMap is
// decoded through it, whatever its /Encoding says. Some producers (seen in
// Type 3 fonts of a bank statement) use a dictionary of /Differences with
// made-up glyph names (/g0, /g1, ...) numbered per font, so the same code is
// a different character in each font and only /ToUnicode says which. A
// named encoding is likewise only the fallback (PDF 32000-1, 9.10.2).
func TestToUnicodeOverEncoding(t *testing.T) {
	tests := []struct {
		name     string
		encoding string
	}{
		{"differences", "<< /Type /Encoding /Differences [33 /g1] >>"},
		{"WinAnsiEncoding", "/WinAnsiEncoding"},
		{"MacRomanEncoding", "/MacRomanEncoding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := toUnicodePDF(tt.encoding)
			reader, err := NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			text, err := reader.Page(1).GetPlainText(nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(text); got != "5ê" {
				t.Fatalf("text = %q, want %q", got, "5ê")
			}
		})
	}
}

// toUnicodePDF builds a one-page PDF with two Type 3 fonts that both have
// the given /Encoding and draw code 0x21: their /ToUnicode maps it to "5"
// in /F1 and to "ê" in /F2.
func toUnicodePDF(encoding string) []byte {
	cmap := func(dst string) string {
		return "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
			"1 begincodespacerange\n<00> <FF>\nendcodespacerange\n" +
			"1 beginbfchar\n<21> <" + dst + ">\nendbfchar\n" +
			"endcmap\nCMapName currentdict /CMap defineresource pop\nend end"
	}
	font := func(toUnicode int) string {
		return fmt.Sprintf("<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1 1] /FontMatrix [0.001 0 0 0.001 0 0]"+
			" /CharProcs << /g1 9 0 R >> /Encoding %s"+
			" /FirstChar 33 /LastChar 33 /Widths [500] /Resources << >> /ToUnicode %d 0 R >>", encoding, toUnicode)
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 10)
	writeObject := func(number int, body string) {
		offsets[number] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", number, body)
	}
	writeStream := func(number int, dict, content string) {
		writeObject(number, fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(content), content))
	}

	writeObject(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObject(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObject(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> /Contents 4 0 R >>")
	writeStream(4, "", "BT /F1 12 Tf 10 10 Td <21> Tj /F2 12 Tf <21> Tj ET")
	writeObject(5, font(7))
	writeObject(6, font(8))
	writeStream(7, "", cmap("0035"))
	writeStream(8, "", cmap("00EA"))
	writeStream(9, "", "500 0 d0")

	xrefOffset := pdf.Len()
	pdf.WriteString("xref\n0 10\n0000000000 65535 f \n")
	for number := 1; number <= 9; number++ {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offsets[number])
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size 10 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset)
	return pdf.Bytes()
}
