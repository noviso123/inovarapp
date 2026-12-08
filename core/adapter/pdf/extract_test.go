package pdf

import (
	"bytes"
	"io"
	"testing"

	"github.com/ledongthuc/pdf"
)

// extractPDFText returns the plain text of a generated PDF, across all
// pages, as the reader sees it. It is the assertion tool for every PDF
// content test (F-10): raw PDF bytes hide text inside compressed streams and
// a subsetted font, so grepping the bytes proves nothing about what the
// document actually says.
func extractPDFText(t *testing.T, output []byte) string {
	t.Helper()
	reader, err := pdf.NewReader(bytes.NewReader(output), int64(len(output)))
	if err != nil {
		t.Fatal(err)
	}
	text, err := reader.GetPlainText()
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(text)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// pdfPageCount returns how many pages a generated PDF has.
func pdfPageCount(t *testing.T, output []byte) int {
	t.Helper()
	reader, err := pdf.NewReader(bytes.NewReader(output), int64(len(output)))
	if err != nil {
		t.Fatal(err)
	}
	return reader.NumPage()
}
