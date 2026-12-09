// Follow-up hardening on top of the absorbed upstream PR #78: cases its
// review surfaced. Each case was verified to hang, panic or misbehave before
// the corresponding fix.

package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// TestSparseXrefIndexAllocation verifies that naming a far-off object number
// costs memory in proportion to the entries actually read, not to the number.
// A 223-byte file used to allocate over a gigabyte here.
func TestSparseXrefIndexAllocation(t *testing.T) {
	data := xrefStreamPDF("/Size 1 /W [1 1 1] /Index [2147483648 1]", "\x01\x09\x00")

	var err error
	got := allocated(func() { err = openBytes(data) })
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	if got > 8<<20 {
		t.Errorf("opening a %d-byte file allocated %d MB", len(data), got>>20)
	}
}

// TestSparseObjectNumberResolves verifies that an object numbered far past
// its neighbours, which the table keeps outside the dense slice, still
// resolves. 3000000000 is past the int range of a 32-bit build.
func TestSparseObjectNumberResolves(t *testing.T) {
	for _, id := range []int64{500000, 3000000000} {
		var b strings.Builder
		b.WriteString("%PDF-1.4\n")
		b.WriteString(pad())
		objOff := b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n<< /Type /Catalog /Pages << /Type /Pages /Kids [] /Count 3 >> >>\nendobj\n", id)
		xrefOff := b.Len()
		fmt.Fprintf(&b, "xref\n0 1\n0000000000 65535 f \n%d 1\n%010d 00000 n \n", id, objOff)
		fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R >>\n", id+1, id)
		fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)
		data := []byte(b.String())

		r, err := NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("object %d: NewReader: %v", id, err)
		}
		if got := r.NumPage(); got != 3 {
			t.Errorf("object %d: NumPage = %d, want 3 (catalog not resolved)", id, got)
		}
	}
}

// TestXrefTableDenseGrowthKeepsSparse verifies that an entry stored sparse,
// because its number was far past the table at the time, is still found after
// the dense slice grows across it.
func TestXrefTableDenseGrowthKeepsSparse(t *testing.T) {
	const far = 200000
	table := newXrefTable(0)
	table.put(far, xref{ptr: objptr{far, 0}, offset: 99})
	for i := range uint32(70000) {
		table.put(i, xref{ptr: objptr{i, 0}, offset: 9})
	}
	table.put(far+1, xref{ptr: objptr{far + 1, 0}, offset: 9})
	if got := table.get(far); got.offset != 99 {
		t.Errorf("get(%d) = %+v, want the entry stored before the dense slice grew past it", far, got)
	}
}

// TestResolveWithoutXref verifies that a Reader that never loaded a
// cross-reference table treats every reference as unresolvable, as it did
// when the table was a nil slice.
func TestResolveWithoutXref(t *testing.T) {
	r := &Reader{f: bytes.NewReader(nil), end: 0}
	mustNotCrash(t, func() {
		if v := r.resolve(objptr{}, objptr{1, 0}); !v.IsNull() {
			t.Errorf("resolved %v from an empty reader", v)
		}
	})
}

// TestXrefEntryBound verifies that a table already holding maxXrefEntries
// refuses another entry on both the classic and the xref stream path.
func TestXrefEntryBound(t *testing.T) {
	full := func() *xrefTable {
		table := newXrefTable(0)
		table.n = maxXrefEntries
		return table
	}

	b := newBuffer(strings.NewReader("1 1\n0000000009 00000 n \ntrailer"), 0)
	if _, err := readXrefTableData(b, full()); err == nil {
		t.Error("classic table: got nil error, want the entry bound reported")
	}

	data := "\x01\x09\x00"
	r := &Reader{f: bytes.NewReader([]byte(data)), end: int64(len(data))}
	hdr := dict{name("Length"): int64(len(data)), name("W"): array{int64(1), int64(1), int64(1)}, name("Index"): array{int64(1), int64(1)}}
	if _, err := readXrefStreamData(r, stream{hdr, objptr{}, 0}, full(), 2); err == nil {
		t.Error("xref stream: got nil error, want the entry bound reported")
	}
}

// TestCyclicPrevChain verifies that a cross-reference /Prev pointing back at
// an already-visited offset terminates instead of re-reading the same section
// forever.
func TestCyclicPrevChain(t *testing.T) {
	headerLen := len("%PDF-1.4\n" + pad())

	t.Run("classic table", func(t *testing.T) {
		data := xrefTablePDF(
			"0 1\n0000000000 65535 f \n",
			fmt.Sprintf("<< /Size 1 /Prev %d >>", headerLen),
		)
		mustNotCrash(t, func() { openBytes(data) })
	})

	t.Run("xref stream", func(t *testing.T) {
		data := xrefStreamPDF(
			fmt.Sprintf("/Size 1 /W [1 1 1] /Prev %d", headerLen),
			"\x01\x09\x00",
		)
		mustNotCrash(t, func() { openBytes(data) })
	})
}

// TestCyclicOutlineCombined verifies that an outline entry whose /First and
// /Next both hold the entry itself, a direct cycle seen cannot catch,
// terminates.
func TestCyclicOutlineCombined(t *testing.T) {
	d := dict{name("Title"): "t"}
	d[name("First")] = d
	d[name("Next")] = d
	r := &Reader{f: bytes.NewReader(nil), end: 0}
	r.trailer = dict{name("Root"): dict{name("Outlines"): d}}
	mustNotCrash(t, func() { r.Outline() })
}

// TestCyclicOutlineByReference verifies that an outline entry reached through
// an object reference is visited once. The node budget stops a cycle
// eventually, but a cycle of a single entry with a long title would otherwise
// be copied out tens of thousands of times.
func TestCyclicOutlineByReference(t *testing.T) {
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	b.WriteString(pad())
	objOff := b.Len()
	b.WriteString("1 0 obj\n<< /Title (loop) /First 1 0 R /Next 1 0 R >>\nendobj\n")
	xrefOff := b.Len()
	fmt.Fprintf(&b, "xref\n0 2\n0000000000 65535 f \n%010d 00000 n \n", objOff)
	b.WriteString("trailer\n<< /Size 2 /Root << /Outlines << /First 1 0 R >> >> >>\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)
	r := openPDF(t, []byte(b.String()))
	o := r.Outline()
	if n := countOutline(o); n != 2 || o.Child[0].Title != "loop" {
		t.Errorf("outline = %+v, want the single entry visited once", o)
	}
}

// TestOutlineAtNodeCap verifies that an outline of exactly maxOutlineNodes
// items keeps every one.
func TestOutlineAtNodeCap(t *testing.T) {
	var next object
	for range maxOutlineNodes {
		item := dict{name("Title"): "t"}
		if next != nil {
			item[name("Next")] = next
		}
		next = item
	}
	r := &Reader{}
	r.trailer = dict{name("Root"): dict{name("Outlines"): dict{name("First"): next}}}
	if got := len(r.Outline().Child); got != maxOutlineNodes {
		t.Errorf("outline has %d items, want %d", got, maxOutlineNodes)
	}
}

func countOutline(o Outline) int {
	n := 1
	for _, c := range o.Child {
		n += countOutline(c)
	}
	return n
}

// TestObjectStreamHeaderCycle verifies the resolve depth cap holds when the
// cycle runs through an object stream's own header: /N is a reference to an
// object the stream claims to contain, so resolving it re-enters the stream.
// Before the fix the depth counter restarted at zero on each hop and the
// goroutine stack overflowed, which is fatal rather than recoverable.
func TestObjectStreamHeaderCycle(t *testing.T) {
	data := buildObjStmPDF("/N 7 0 R /First FIRST", 1)
	mustNotCrash(t, func() {
		r, err := NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return
		}
		rd, err := r.GetPlainText()
		if err == nil {
			t.Error("GetPlainText: got nil error, want the cycle reported")
		}
		if rd != nil {
			t.Error("GetPlainText: got a reader with the error, want nil")
		}
	})
}

// TestXrefStreamZeroWidths verifies that an xref stream whose /W widths sum
// to zero, so that its entries consume no input, is rejected.
func TestXrefStreamZeroWidths(t *testing.T) {
	data := xrefStreamPDF("/Size 8388608 /W [0 0 0]", "")
	var err error
	got := allocated(func() { err = openBytes(data) })
	if err == nil {
		t.Error("NewReader: got nil error, want the zero-width /W rejected")
	}
	if got > 8<<20 {
		t.Errorf("opening a %d-byte file allocated %d MB", len(data), got>>20)
	}
}

// TestDeepPageTreeInheritsResources verifies that a page as deep as the page
// tree walk allows still inherits attributes from the top of the tree: Page
// descends maxPageTreeDepth levels, so the page has that many ancestors.
func TestDeepPageTreeInheritsResources(t *testing.T) {
	root := dict{name("Resources"): dict{name("Font"): dict{name("F1"): dict{}}}}
	cur := root
	for i := 0; i < maxPageTreeDepth-1; i++ {
		cur = dict{name("Parent"): cur}
	}
	page := dict{name("Type"): name("Page"), name("Parent"): cur}
	r := &Reader{f: bytes.NewReader(nil), end: 0}
	p := Page{V: Value{r: r, data: page}}
	if got := p.Fonts(); len(got) != 1 || got[0] != "F1" {
		t.Errorf("Fonts = %v, want [F1]", got)
	}
}

// TestOutlineMalformedReturns verifies that Outline, which has no error
// return, absorbs the panic resolve raises on a broken reference rather than
// letting it reach the caller.
func TestOutlineMalformedReturns(t *testing.T) {
	r := openPDF(t, xrefTablePDF(
		"0 2\n0000000000 65535 f \n0009999999 00000 n \n",
		"<< /Size 2 /Root << /Outlines << /First 1 0 R >> >> >>",
	))
	mustNotCrash(t, func() { r.Outline() })
}
