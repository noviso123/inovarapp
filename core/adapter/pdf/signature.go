package pdf

import (
	"bytes"
	"strings"
	"time"

	"github.com/phpdave11/gofpdf"
)

// ClientSignature is the customer's drawn approval signature for a budget or
// a service order derived from it. Image holds the raw PNG/JPEG bytes and
// ImageType is "image/png" or "image/jpeg"; SignedAt is the raw timestamp
// stored with the approval (ISO 8601), formatted for display by the builders.
// An empty Image means the budget was never signed: the PDF then prints
// "Aguardando assinatura do cliente" instead of pretending a signature exists.
type ClientSignature struct {
	Image     []byte
	ImageType string
	SignedAt  string
}

// formatSignedAt renders the stored approval timestamp ("2006-01-02T15:04:05.000Z")
// as a short Brazilian date. Unparseable values are shown as-is rather than
// replaced by a guessed date.
func formatSignedAt(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed.Format("02/01/2006 às 15:04")
	}
	if len(value) >= 10 {
		if parsed, err := time.Parse("2006-01-02", value[:10]); err == nil {
			return parsed.Format("02/01/2006")
		}
	}
	return value
}

// registerSignatureImage registers raw PNG/JPEG bytes under name and reports
// whether gofpdf accepted them. Invalid bytes leave the PDF unchanged, so a
// corrupt stored signature degrades to "Aguardando assinatura" instead of
// breaking the document.
func registerSignatureImage(doc *gofpdf.Fpdf, name string, sig ClientSignature) bool {
	if len(sig.Image) == 0 {
		return false
	}
	imageType := imageTypeFor(sig.ImageType)
	doc.RegisterImageOptionsReader(name, gofpdf.ImageOptions{ImageType: imageType, ReadDpi: true}, bytes.NewReader(sig.Image))
	if doc.Error() != nil {
		return false
	}
	info := doc.GetImageInfo(name)
	return info != nil && info.Width() > 0 && info.Height() > 0
}

// imageTypeFor maps a MIME type to the gofpdf image type name.
func imageTypeFor(contentType string) string {
	if contentType == "image/jpeg" {
		return "JPG"
	}
	return "PNG"
}

// signatureImageSize fits an image inside maxWidth x maxHeight keeping its
// aspect ratio, never enlarging it.
func signatureImageSize(info *gofpdf.ImageInfoType, maxWidth, maxHeight float64) (float64, float64) {
	width, height := maxWidth, maxHeight
	ratio := info.Width() / info.Height()
	if heightFromWidth := width / ratio; heightFromWidth < height {
		height = heightFromWidth
	} else {
		width = height * ratio
	}
	return width, height
}
