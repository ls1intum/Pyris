package slides

// This file tests MuPDF with small PDFs.

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"os"
	"slices"
	"testing"

	"github.com/ls1intum/Pyris/internal/ingest/ingesttest"
)

// TestDefectivePDF makes sure that a PDF with defects keeps its pages. Browsers
// show such a file, and instructors do not notice the defect. A file without
// readable pages has to fail.
func TestDefectivePDF(t *testing.T) {
	ingesttest.RequireCommand(t, "mutool")
	path := t.TempDir() + "/test.pdf"
	for _, defect := range []string{"/Missing gs", "/Missing Do", "/Missing cs 0.1 sc", "foo 1 2 bar", "1 0 0 ) rg"} {
		content := "Before) Tj ET " + defect + " BT /F1 14 Tf 30 80 Td (After"
		if err := decodePDF(path, ingesttest.NewPDF([]string{"First", content, "Last"})); err != nil {
			t.Fatal(err)
		}
		pages, err := extractPageTexts(t.Context(), path)
		if err != nil || !slices.Equal(pages, []string{"First\n", "Before\nAfter\n", "Last\n"}) {
			t.Errorf("%s: %q, %v", defect, pages, err)
		}
		if image, err := renderPage(t.Context(), path, 2); err != nil || len(image) == 0 {
			t.Errorf("%s: %v", defect, err)
		}
	}
	for name, content := range map[string]string{"empty": "", "truncated": "%PDF-1.4\n1 0 obj\n<<", "text": "no PDF"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if pages, err := extractPageTexts(t.Context(), path); err == nil {
			t.Errorf("%s file has pages %q", name, pages)
		}
	}
}

// TestMuPDFExtractionAndDimensions protects the page texts, including an empty
// page, and the resolution of the images.
func TestMuPDFExtractionAndDimensions(t *testing.T) {
	ingesttest.RequireCommand(t, "mutool")
	path := t.TempDir() + "/test.pdf"
	if err := decodePDF(path, ingesttest.NewPDF([]string{"Algorithmus und Baum", "", "Programming"})); err != nil {
		t.Fatal(err)
	}
	pageTexts, err := extractPageTexts(t.Context(), path)
	if err != nil || !slices.Equal(pageTexts, []string{"Algorithmus und Baum\n", "", "Programming\n"}) {
		t.Fatalf("PyMuPDF-compatible extracted pages = %q %v", pageTexts, err)
	}
	encoded, err := renderPage(t.Context(), path, 1)
	if err != nil {
		t.Fatal(err)
	}
	jpegData, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	image, err := jpeg.DecodeConfig(bytes.NewReader(jpegData))
	if err != nil || image.Width != 2000 || image.Height != 1200 {
		t.Fatalf("PDF rendering dimensions = %#v %v", image, err)
	}
}
