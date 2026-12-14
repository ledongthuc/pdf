package pdf

import (
	"bytes"
	"fmt"
	"math"
	"testing"
)

// TestType3FontToUnicode checks that a Type 3 font is decoded through its
// /ToUnicode CMap. Skia (Chromium's PDF backend) names the glyphs of its
// Type 3 fonts /g1, /g2, ..., which map to no character, so decoding through
// /Differences returned the raw codes.
func TestType3FontToUnicode(t *testing.T) {
	r := fontTestReader(t,
		"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1000 1000] /FontMatrix [0.001 0 0 0.001 0 0]"+
			" /CharProcs << >> /Encoding << /Type /Encoding /Differences [1 /g1 /g2 /g3 /g4] >>"+
			" /FirstChar 1 /LastChar 4 /Widths [500 500 500 500] /ToUnicode 6 0 R >>",
		toUnicodeCMap("<00> <FF>", "<01> <05E9>", "<02> <05DC>", "<03> <05D5>", "<04> <05DD>"),
		"BT /F1 10 Tf 0 0 Td <01020304> Tj ET")

	const want = "שלום"
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatal(err)
	}
	if text != "\n"+want {
		t.Errorf("GetPlainText = %q, want %q", text, "\n"+want)
	}
	var got string
	for _, x := range r.Page(1).Content().Text {
		got += x.S
	}
	if got != want {
		t.Errorf("Content text = %q, want %q", got, want)
	}
}

// TestCIDFontWidths checks that the glyphs of a CID-keyed font advance by
// the widths in the descendant font's /W array and /DW default. Without
// them every glyph had zero width, so glyphs drifted from where they are
// drawn.
func TestCIDFontWidths(t *testing.T) {
	r := fontTestReader(t,
		"<< /Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /Identity-H /ToUnicode 6 0 R"+
			" /DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Test"+
			" /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >>"+
			" /DW 300 /W [1 [500 600] 3 4 700] >>] >>",
		toUnicodeCMap("<0000> <FFFF>", "<0001> <0041>", "<0002> <0042>", "<0003> <0043>", "<0004> <0044>", "<0005> <0045>"),
		"BT /F1 10 Tf 100 50 Td <00010002000300040005> Tj ET")

	want := []Text{
		{Font: "Test", FontSize: 10, X: 100, Y: 50, W: 5, S: "A"}, // W [1 [500 ...]]
		{Font: "Test", FontSize: 10, X: 105, Y: 50, W: 6, S: "B"}, // W [1 [... 600]]
		{Font: "Test", FontSize: 10, X: 111, Y: 50, W: 7, S: "C"}, // W [3 4 700]
		{Font: "Test", FontSize: 10, X: 118, Y: 50, W: 7, S: "D"}, // W [3 4 700]
		{Font: "Test", FontSize: 10, X: 125, Y: 50, W: 3, S: "E"}, // DW 300
	}
	checkTexts(t, r.Page(1).Content().Text, want)
}

// TestCompositeFontOtherCMap checks that a string in a composite font whose
// CMap is not Identity is decoded whole, as its codes are not split here.
func TestCompositeFontOtherCMap(t *testing.T) {
	r := fontTestReader(t,
		"<< /Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /UniGB-UCS2-H"+
			" /DescendantFonts [<< /Type /Font /Subtype /CIDFontType0 /BaseFont /Test >>] >>",
		"",
		"BT /F1 10 Tf 0 0 Td <6C5F82CF> Tj ET")

	var got string
	for _, x := range r.Page(1).Content().Text {
		got += x.S
	}
	if want := "江苏"; got != want {
		t.Errorf("Content text = %q, want %q", got, want)
	}
}

// TestTJEndsWithLineBreak checks the line break that Content adds after each
// TJ array. It used to be decoded through the font as character code 10,
// which in a subset font is often a real glyph: here "X", whose width also
// moved the text that followed.
func TestTJEndsWithLineBreak(t *testing.T) {
	r := fontTestReader(t,
		"<< /Type /Font /Subtype /TrueType /BaseFont /Test /FirstChar 1 /LastChar 10"+
			" /Widths [500 600 0 0 0 0 0 0 0 900] /ToUnicode 6 0 R >>",
		toUnicodeCMap("<00> <FF>", "<01> <0041>", "<02> <0042>", "<0A> <0058>"),
		"BT /F1 10 Tf 0 0 Td [<01>] TJ <02> Tj ET")

	want := []Text{
		{Font: "Test", FontSize: 10, X: 0, W: 5, S: "A"},
		{Font: "Test", FontSize: 10, X: 5, W: 0, S: "\n"},
		{Font: "Test", FontSize: 10, X: 5, W: 6, S: "B"},
	}
	checkTexts(t, r.Page(1).Content().Text, want)
}

// TestPlainTextNextLine checks that T* adds a line break to the plain text
// rather than decoding one through the font.
func TestPlainTextNextLine(t *testing.T) {
	r := fontTestReader(t,
		"<< /Type /Font /Subtype /TrueType /BaseFont /Test /FirstChar 1 /LastChar 10"+
			" /Widths [500 600 0 0 0 0 0 0 0 900] /ToUnicode 6 0 R >>",
		toUnicodeCMap("<00> <FF>", "<01> <0041>", "<02> <0042>", "<0A> <0058>"),
		"BT /F1 10 Tf 12 TL <01> Tj T* <02> Tj ET")

	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "\nA\nB"; text != want {
		t.Errorf("GetPlainText = %q, want %q", text, want)
	}
}

func checkTexts(t *testing.T, got, want []Text) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d texts %v, want %d %v", len(got), got, len(want), want)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	for i := range want {
		g, w := got[i], want[i]
		if g.Font != w.Font || g.S != w.S || !near(g.FontSize, w.FontSize) ||
			!near(g.X, w.X) || !near(g.Y, w.Y) || !near(g.W, w.W) {
			t.Errorf("text %d = %+v, want %+v", i, g, w)
		}
	}
}

// toUnicodeCMap returns a ToUnicode CMap with one codespace range and the
// given bfchar entries, each "<code> <UTF-16BE>".
func toUnicodeCMap(codespace string, bfchar ...string) string {
	cmap := "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"1 begincodespacerange\n" + codespace + "\nendcodespacerange\n" +
		fmt.Sprintf("%d beginbfchar\n", len(bfchar))
	for _, c := range bfchar {
		cmap += c + "\n"
	}
	return cmap + "endbfchar\nendcmap\nCMapName currentdict /CMap defineresource pop\nend end"
}

// fontTestReader returns a reader for a one-page PDF that draws content with
// font as /F1. Object 6 is a stream holding toUnicode.
func fontTestReader(t *testing.T, font, toUnicode, content string) *Reader {
	t.Helper()
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 7)
	writeObject := func(number int, body string) {
		offsets[number] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", number, body)
	}
	writeStream := func(number int, content string) {
		writeObject(number, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	}

	writeObject(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObject(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObject(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>")
	writeStream(4, content)
	writeObject(5, font)
	writeStream(6, toUnicode)

	xrefOffset := pdf.Len()
	pdf.WriteString("xref\n0 7\n0000000000 65535 f \n")
	for number := 1; number <= 6; number++ {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offsets[number])
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset)

	r, err := NewReader(bytes.NewReader(pdf.Bytes()), int64(pdf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return r
}
