package domain

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"strings"
)

// MaxBudgetSignatureLength is the raw data-URL size limit for a customer
// signature, kept identical to the limit the legacy JavaScript handler
// enforced before the Go migration, so old captures and the handler agree.
const MaxBudgetSignatureLength = 400000

// MinBudgetSignatureWidth and MinBudgetSignatureHeight are the smallest
// canvas a drawn signature may have. The capture canvas is 640x180, so a
// real stroke is far larger; anything smaller is a truncated upload or a
// tap that never became a signature.
const (
	MinBudgetSignatureWidth  = 40
	MinBudgetSignatureHeight = 10
)

// minBudgetSignatureInkPixels is how many non-background pixels a signature
// image must contain to count as drawn. A blank canvas (all white or all
// transparent) has none; JPEG noise around white stays above the ink
// threshold, so a handful of dark pixels already proves a stroke.
const minBudgetSignatureInkPixels = 10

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
	ErrBudgetSignatureTooSmall = errors.New("budget signature image is below the minimum dimensions")
	ErrBudgetSignatureBlank    = errors.New("budget signature image is blank")
)

var budgetUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ValidateBudgetSignature checks the raw signature data URL produced by the
// capture canvas: PNG or JPEG, valid base64 payload, at most
// MaxBudgetSignatureLength characters, real image magic bytes, minimum
// dimensions and a non-blank canvas. An empty value is invalid here;
// "missing" is reported by PlanBudgetResponse as ErrBudgetSignatureRequired.
func ValidateBudgetSignature(value string) error {
	_, _, err := DecodeBudgetSignature(value)
	return err
}

// DecodeBudgetSignature parses a signature data URL and returns the image
// bytes and their MIME type. The bytes are fully validated (see
// ValidateBudgetSignatureBytes): a valid base64 payload that is not a real,
// non-blank PNG/JPEG image is rejected.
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
	if err := ValidateBudgetSignatureBytes(decoded, contentType); err != nil {
		return nil, "", err
	}
	return decoded, contentType, nil
}

// ValidateBudgetSignatureBytes checks raw image bytes that already left the
// data-URL form (e.g. an object downloaded from private Storage): the magic
// bytes must match the declared PNG/JPEG format, the dimensions must clear
// the minimum, and the canvas must contain at least one drawn stroke.
func ValidateBudgetSignatureBytes(data []byte, contentType string) error {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ErrBudgetSignatureInvalid
	}
	switch contentType {
	case "image/png":
		if format != "png" {
			return ErrBudgetSignatureInvalid
		}
	case "image/jpeg":
		if format != "jpeg" {
			return ErrBudgetSignatureInvalid
		}
	default:
		return ErrBudgetSignatureInvalid
	}
	if config.Width < MinBudgetSignatureWidth || config.Height < MinBudgetSignatureHeight {
		return ErrBudgetSignatureTooSmall
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ErrBudgetSignatureInvalid
	}
	if budgetSignatureIsBlank(decoded) {
		return ErrBudgetSignatureBlank
	}
	return nil
}

// budgetSignatureIsBlank reports whether no pixel in the image looks like a
// drawn stroke. Transparent pixels count as background; a pixel counts as
// ink when any channel is clearly below white, which tolerates JPEG ringing
// around a white canvas without mistaking it for a signature.
func budgetSignatureIsBlank(decoded image.Image) bool {
	bounds := decoded.Bounds()
	ink := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			red, green, blue, alpha := decoded.At(x, y).RGBA()
			if alpha < 0x8000 {
				continue
			}
			if red < 0xF000 || green < 0xF000 || blue < 0xF000 {
				ink++
				if ink >= minBudgetSignatureInkPixels {
					return false
				}
			}
		}
	}
	return true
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
