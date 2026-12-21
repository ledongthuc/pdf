package pdf

import (
	"bytes"
	"io"
	"os"
	"testing"
)

// Synthetic single-page fixtures written by pikepdf (qpdf), with uncompressed
// content streams so trailing padding is visible to the test.
func TestAES256(t *testing.T) {
	for _, tc := range []struct {
		file, password string
		restricted     bool
	}{
		{"r5", "", false}, {"r6", "café", false}, {"r6", "owner", false}, {"restricted", "", true},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/aes256-" + tc.file + ".pdf")
			if err != nil {
				t.Fatal(err)
			}
			passwords := []string{"incorrect", tc.password, ""}
			r, err := NewReaderEncrypted(bytes.NewReader(data), int64(len(data)), func() string { pw := passwords[0]; passwords = passwords[1:]; return pw })
			if err != nil {
				t.Fatal(err)
			}
			if r.CopyRestricted() != tc.restricted {
				t.Fatal("incorrect copy permissions")
			}
			if tc.restricted {
				return
			}
			if title := r.Trailer().Key("Info").Key("Title").Text(); title != "Encrypted sample" {
				t.Fatalf("title %q", title)
			}
			rd := r.Page(1).V.Key("Contents").Reader()
			defer rd.Close()
			content, err := io.ReadAll(rd)
			if err != nil || string(content) != "BT /F1 12 Tf 30 700 Td (A sample encrypted document with enough text for a test page.) Tj ET" {
				t.Fatalf("contents %q, %v", content, err)
			}
		})
	}
}

func TestAES256PasswordRequired(t *testing.T) {
	data, err := os.ReadFile("testdata/aes256-r6.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewReader(bytes.NewReader(data), int64(len(data))); err != ErrInvalidPassword {
		t.Fatalf("got %v", err)
	}
}

func TestAES256InconsistentPermissions(t *testing.T) {
	data, err := os.ReadFile("testdata/aes256-restricted.pdf")
	if err != nil {
		t.Fatal(err)
	}
	// A damaged Perms block must fail the open even with a valid password.
	start := bytes.Index(data, []byte("/Perms <"))
	if start < 0 {
		t.Fatal("fixture has no Perms")
	}
	i := start + len("/Perms <")
	if data[i] == '0' {
		data[i] = '1'
	} else {
		data[i] = '0'
	}
	if _, err := NewReader(bytes.NewReader(data), int64(len(data))); err == nil || err == ErrInvalidPassword {
		t.Fatalf("got %v", err)
	}
}
