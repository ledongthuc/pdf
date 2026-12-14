package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// A Type 3 font (as Skia emits) with a custom /Encoding whose /Differences
// glyph names carry no meaning, and a /ToUnicode CMap with the real text.
// The /ToUnicode CMap must win over /Encoding (PDF 32000-1, 9.10.2);
// otherwise the text comes out as the raw codes.
func TestToUnicodeWinsOverDifferences(t *testing.T) {
	toUnicode := "/CIDInit /ProcSet findresource begin\n" +
		"12 dict begin\nbegincmap\n" +
		"/CMapName /Custom def\n" +
		"1 begincodespacerange\n<00> <FF>\nendcodespacerange\n" +
		"3 beginbfchar\n<01> <0048>\n<02> <0069>\n<03> <0021>\nendbfchar\n" +
		"endcmap\nCMapName currentdict /CMap defineresource pop\nend end"

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 8)
	writeObject := func(number int, body string) {
		offsets[number] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", number, body)
	}
	writeStream := func(number int, dict, content string) {
		writeObject(number, fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(content), content))
	}
	writeObject(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObject(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObject(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 100] /Resources << /Font << /F1 6 0 R >> >> /Contents 4 0 R >>")
	writeStream(4, "", "BT /F1 12 Tf 10 50 Td <010203> Tj ET")
	writeStream(5, "", toUnicode)
	writeObject(6, "<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1000 1000] /FontMatrix [0.001 0 0 0.001 0 0]"+
		" /CharProcs 7 0 R /Encoding << /Type /Encoding /Differences [1 /g1 /g2 /g3] >>"+
		" /FirstChar 1 /LastChar 3 /Widths [500 500 500] /ToUnicode 5 0 R >>")
	writeObject(7, "<< >>")
	xref := buf.Len()
	buf.WriteString("xref\n0 8\n0000000000 65535 f \n")
	for n := 1; n <= 7; n++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[n])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 8 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)

	r, err := NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("GetPlainText: %v", err)
	}
	if !strings.Contains(text, "Hi!") {
		t.Fatalf("text = %q, want it to contain %q", text, "Hi!")
	}
}
