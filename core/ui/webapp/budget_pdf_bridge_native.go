//go:build !js

package webapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// requestBudgetPDF downloads the budget PDF over HTTP and saves it to the
// user's Downloads folder on native (non-web) builds, where the browser
// anchor-download path does not exist (F-25).
func requestBudgetPDF(ctx app.Context, endpoint, token, budgetID string) error {
	_ = ctx
	body, header, _, err := postPDFDownload(endpoint, token, map[string]string{"budget_id": budgetID})
	if err != nil {
		return err
	}
	fileName := budgetPDFDownloadFilename(header.Get("Content-Disposition"), budgetID+"-orcamento.pdf")
	if _, err := savePDFToDownloads(fileName, body); err != nil {
		return err
	}
	return nil
}

// postPDFDownload POSTs a JSON payload to a PDF endpoint and returns the raw
// PDF bytes plus the response headers. It rejects non-2xx statuses and
// bodies that are not a PDF (F-25).
func postPDFDownload(endpoint, token string, payload any) ([]byte, http.Header, int, error) {
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, 0, err
	}
	requestCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return nil, nil, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("falha de rede ao gerar PDF: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return nil, nil, 0, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, nil, response.StatusCode, pdfDownloadError(response.StatusCode, body)
	}
	if !bytes.HasPrefix(body, []byte("%PDF-")) {
		return nil, nil, response.StatusCode, errors.New("a resposta não é um PDF válido")
	}
	return body, response.Header, response.StatusCode, nil
}

// pdfDownloadError extracts the server's {"error": "..."} message when there
// is one, falling back to the status code.
func pdfDownloadError(status int, body []byte) error {
	var problem map[string]any
	if json.Unmarshal(body, &problem) == nil {
		if message, ok := problem["error"].(string); ok && strings.TrimSpace(message) != "" {
			return fmt.Errorf("%s", strings.TrimSpace(message))
		}
	}
	return fmt.Errorf("a API respondeu com status %d", status)
}

// savePDFToDownloads writes the PDF bytes to ~/Downloads/<fileName> (created
// when missing) and returns the full path. The name is reduced to its base
// so a hostile header cannot escape the folder (F-25).
func savePDFToDownloads(fileName string, body []byte) (string, error) {
	fileName = filepath.Base(strings.TrimSpace(fileName))
	if fileName == "" || fileName == "." || fileName == string(filepath.Separator) {
		fileName = "documento.pdf"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("não foi possível localizar a pasta pessoal: %w", err)
	}
	downloads := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		return "", fmt.Errorf("não foi possível criar a pasta Downloads: %w", err)
	}
	path := filepath.Join(downloads, fileName)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return "", fmt.Errorf("não foi possível salvar o PDF em %s: %w", path, err)
	}
	return path, nil
}
