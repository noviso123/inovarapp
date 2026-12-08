package domain

import (
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
)

// MaxBudgetSignatureLength is the raw data-URL size limit for a customer
// signature, kept identical to the limit the legacy JavaScript handler
// enforced before the Go migration, so old captures and the handler agree.
const MaxBudgetSignatureLength = 400000

// BudgetSignatureStoragePrefix is the folder inside the private
// documentos-inovar Storage bucket where customer signatures are stored.
// New signatures are saved as one PNG/JPEG object per budget; only the object
// path is kept in the budget metadata, so the base64 blob no longer lives
// inside budgets.descricao.
const BudgetSignatureStoragePrefix = "assinaturas-orcamento"

var (
	ErrBudgetSignatureTooLarge = errors.New("budget signature exceeds the size limit")
	ErrBudgetSignatureInvalid  = errors.New("budget signature is not a valid PNG or JPEG data URL")
	ErrBudgetSignaturePath     = errors.New("invalid budget signature storage path")
)

var budgetUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ValidateBudgetSignature checks the raw signature data URL produced by the
// capture canvas: PNG or JPEG, valid base64 payload, at most
// MaxBudgetSignatureLength characters. An empty value is invalid here;
// "missing" is reported by PlanBudgetResponse as ErrBudgetSignatureRequired.
func ValidateBudgetSignature(value string) error {
	_, _, err := DecodeBudgetSignature(value)
	return err
}

// DecodeBudgetSignature parses a signature data URL and returns the image
// bytes and their MIME type.
func DecodeBudgetSignature(value string) ([]byte, string, error) {
	if len(value) > MaxBudgetSignatureLength {
		return nil, "", ErrBudgetSignatureTooLarge
	}
	var contentType, payload string
	switch {
	case strings.HasPrefix(value, "data:image/png;base64,"):
		contentType, payload = "image/png", strings.TrimPrefix(value, "data:image/png;base64,")
	case strings.HasPrefix(value, "data:image/jpeg;base64,"):
		contentType, payload = "image/jpeg", strings.TrimPrefix(value, "data:image/jpeg;base64,")
	default:
		return nil, "", ErrBudgetSignatureInvalid
	}
	if payload == "" {
		return nil, "", ErrBudgetSignatureInvalid
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(decoded) == 0 {
		return nil, "", ErrBudgetSignatureInvalid
	}
	return decoded, contentType, nil
}

// BudgetSignatureStoragePath returns the private Storage object path for a
// budget signature, e.g. assinaturas-orcamento/<uuid>.png. The budget id must
// be a UUID (budgets.id) so no caller-controlled segment can escape the folder.
func BudgetSignatureStoragePath(budgetID, contentType string) (string, error) {
	if !budgetUUIDPattern.MatchString(budgetID) {
		return "", ErrBudgetSignaturePath
	}
	switch contentType {
	case "image/png":
		return BudgetSignatureStoragePrefix + "/" + budgetID + ".png", nil
	case "image/jpeg":
		return BudgetSignatureStoragePrefix + "/" + budgetID + ".jpg", nil
	default:
		return "", ErrBudgetSignaturePath
	}
}
