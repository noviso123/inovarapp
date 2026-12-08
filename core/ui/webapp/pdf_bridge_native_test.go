//go:build !js

package webapp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// F-25: on native builds the PDF bridges do a real HTTP POST, validate the
// %PDF- prefix and save the file to ~/Downloads.
func TestNativeBudgetPDFDownloadSavesToDownloads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="ORCAMENTO_INOVAR_Joao_Silva_2026-0042.pdf"; filename*=UTF-8''ORCAMENTO_INOVAR_Jo%C3%A3o_Silva_2026-0042.pdf`)
		_, _ = w.Write([]byte("%PDF-1.4 fake"))
	}))
	defer server.Close()
	if err := requestBudgetPDF(app.Context{}, server.URL, "token-1", "11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(home, "Downloads", "ORCAMENTO_INOVAR_João_Silva_2026-0042.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(content), "%PDF-") {
		t.Fatalf("saved file is not a PDF: %q", content)
	}
}

func TestNativeServiceOrderPDFDownloadSavesAndReturnsHeaders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("X-Service-Order-File", "OS_INOVAR_Joao_Silva_service-12345678.pdf")
		w.Header().Set("X-Service-Order-WhatsApp", "queued")
		w.Header().Set("X-Service-Order-URL", "https://storage.example/os.pdf?token=private")
		_, _ = w.Write([]byte("%PDF-1.4 fake"))
	}))
	defer server.Close()
	result := requestServiceOrderPDF(app.Context{}, server.URL, "token-1", "22222222-2222-4222-8222-222222222222", true)
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.status != http.StatusOK || result.whatsapp != "queued" || result.url != "https://storage.example/os.pdf?token=private" {
		t.Fatalf("result=%+v", result)
	}
	if _, err := os.Stat(filepath.Join(home, "Downloads", "OS_INOVAR_Joao_Silva_service-12345678.pdf")); err != nil {
		t.Fatal(err)
	}
}

func TestNativePDFDownloadRejectsNonPDF(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte(`{"error":"not a pdf"}`))
	}))
	defer server.Close()
	if err := requestBudgetPDF(app.Context{}, server.URL, "token-1", "11111111-1111-4111-8111-111111111111"); err == nil || !strings.Contains(err.Error(), "não é um PDF válido") {
		t.Fatalf("expected a not-a-PDF error, got %v", err)
	}
}

func TestNativePDFDownloadSurfacesServerError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"Ordem de serviço não encontrada"}`))
	}))
	defer server.Close()
	result := requestServiceOrderPDF(app.Context{}, server.URL, "token-1", "22222222-2222-4222-8222-222222222222", false)
	if result.status != http.StatusNotFound || result.err == nil || !strings.Contains(result.err.Error(), "não encontrada") {
		t.Fatalf("result=%+v", result)
	}
}
