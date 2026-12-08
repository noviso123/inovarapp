package domain

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestValidateBudgetSignatureAcceptsPngAndJpegDataURLs(t *testing.T) {
	png := "data:image/png;base64,iVBORw0KGgo="
	image, contentType, err := DecodeBudgetSignature(png)
	if err != nil || contentType != "image/png" || !bytes.Equal(image, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		t.Fatalf("DecodeBudgetSignature(png) = %v, %q, %v", image, contentType, err)
	}
	if err := ValidateBudgetSignature(png); err != nil {
		t.Fatalf("ValidateBudgetSignature(png) = %v", err)
	}
	jpeg := "data:image/jpeg;base64,/9j/"
	image, contentType, err = DecodeBudgetSignature(jpeg)
	if err != nil || contentType != "image/jpeg" || !bytes.Equal(image, []byte{0xFF, 0xD8, 0xFF}) {
		t.Fatalf("DecodeBudgetSignature(jpeg) = %v, %q, %v", image, contentType, err)
	}
	if err := ValidateBudgetSignature(jpeg); err != nil {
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
