package domain

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// testSignatureImage builds a small valid image with a drawn diagonal stroke
// (a real signature) or a blank canvas, encoded as PNG or JPEG.
func testSignatureImage(t *testing.T, format string, blank bool, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	if !blank {
		for i := 0; i < width && i < height*2; i++ {
			img.SetNRGBA(i, height/2+i%(height/2), color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			img.SetNRGBA(i, height/2+i%(height/2)+1, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	switch format {
	case "png":
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
	case "jpeg":
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown test image format %q", format)
	}
	return buf.Bytes()
}

func TestValidateBudgetSignatureAcceptsPngAndJpegDataURLs(t *testing.T) {
	pngBytes := testSignatureImage(t, "png", false, 120, 40)
	pngURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	image, contentType, err := DecodeBudgetSignature(pngURL)
	if err != nil || contentType != "image/png" || !bytes.Equal(image, pngBytes) {
		t.Fatalf("DecodeBudgetSignature(png) = %v, %q, %v", image, contentType, err)
	}
	if err := ValidateBudgetSignature(pngURL); err != nil {
		t.Fatalf("ValidateBudgetSignature(png) = %v", err)
	}
	jpegBytes := testSignatureImage(t, "jpeg", false, 120, 40)
	jpegURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegBytes)
	image, contentType, err = DecodeBudgetSignature(jpegURL)
	if err != nil || contentType != "image/jpeg" || !bytes.Equal(image, jpegBytes) {
		t.Fatalf("DecodeBudgetSignature(jpeg) = %v, %q, %v", image, contentType, err)
	}
	if err := ValidateBudgetSignature(jpegURL); err != nil {
		t.Fatalf("ValidateBudgetSignature(jpeg) = %v", err)
	}
}

func TestValidateBudgetSignatureRejectsOversizedAndMalformed(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  error
	}{
		{"empty", "", ErrBudgetSignatureInvalid},
		{"raw base64 without data URL", "iVBORw0KGgo=", ErrBudgetSignatureInvalid},
		{"unsupported gif", "data:image/gif;base64,R0lGODdh", ErrBudgetSignatureInvalid},
		{"empty payload", "data:image/png;base64,", ErrBudgetSignatureInvalid},
		{"invalid base64 payload", "data:image/png;base64,!!!", ErrBudgetSignatureInvalid},
		{"oversized", "data:image/png;base64," + strings.Repeat("A", 400000), ErrBudgetSignatureTooLarge},
		// F-05: a valid base64 payload that is not a real image must fail.
		{"magic bytes only", "data:image/png;base64,iVBORw0KGgo=", ErrBudgetSignatureInvalid},
		{"random bytes as png", "data:image/png;base64,AAAA", ErrBudgetSignatureInvalid},
		{"png bytes declared as jpeg", "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(testSignatureImage(t, "png", false, 120, 40)), ErrBudgetSignatureInvalid},
		{"blank png canvas", "data:image/png;base64," + base64.StdEncoding.EncodeToString(testSignatureImage(t, "png", true, 120, 40)), ErrBudgetSignatureBlank},
		{"blank jpeg canvas", "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(testSignatureImage(t, "jpeg", true, 120, 40)), ErrBudgetSignatureBlank},
		{"tiny png", "data:image/png;base64," + base64.StdEncoding.EncodeToString(testSignatureImage(t, "png", false, 10, 5)), ErrBudgetSignatureTooSmall},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateBudgetSignature(test.value); !errors.Is(err, test.want) {
				t.Fatalf("ValidateBudgetSignature = %v, want %v", err, test.want)
			}
		})
	}
}

func TestBudgetSignatureStoragePathUsesOneObjectPerBudget(t *testing.T) {
	const budgetID = "11111111-1111-4111-8111-111111111111"
	path, err := BudgetSignatureStoragePath(budgetID, "image/png")
	if err != nil || path != "assinaturas-orcamento/11111111-1111-4111-8111-111111111111.png" {
		t.Fatalf("BudgetSignatureStoragePath(png) = %q, %v", path, err)
	}
	path, err = BudgetSignatureStoragePath(budgetID, "image/jpeg")
	if err != nil || path != "assinaturas-orcamento/11111111-1111-4111-8111-111111111111.jpg" {
		t.Fatalf("BudgetSignatureStoragePath(jpeg) = %q, %v", path, err)
	}
	for _, test := range []struct {
		name        string
		budgetID    string
		contentType string
	}{
		{"non-uuid budget id", "budget-1", "image/png"},
		{"path traversal budget id", "../private", "image/png"},
		{"unsupported content type", budgetID, "image/gif"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if path, err := BudgetSignatureStoragePath(test.budgetID, test.contentType); !errors.Is(err, ErrBudgetSignaturePath) {
				t.Fatalf("BudgetSignatureStoragePath = %q, %v; want ErrBudgetSignaturePath", path, err)
			}
		})
	}
}
