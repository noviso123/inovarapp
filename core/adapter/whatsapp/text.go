package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Config struct {
	ProprioURL     string
	ProprioToken   string
	ProprioSession string
}

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type Sender struct {
	HTTPClient HTTPDoer
}

// MessageSender is the contract the queue and the cron drain use to deliver
// a message. whatsapp.Sender (HTTP, via the Render Go service) and the
// serverless whatsmeow sender (core/adapter/whatsappsender, direct on
// Vercel) both implement it, so the drain works unchanged whichever
// transport is wired.
type MessageSender interface {
	SendText(ctx context.Context, config Config, phone, message string) error
	SendDocumentWithResult(ctx context.Context, config Config, phone, message, documentURL, documentName string) (DocumentDelivery, error)
}

// BatchSender is implemented by senders that hold a connection open across
// several messages. ProcessDue connects once per drain batch (never one
// connection per message) and disconnects afterwards; a sender that does
// not implement it is used call-by-call, as before.
type BatchSender interface {
	MessageSender
	// Connect opens the transport. It must be a no-op when already
	// connected, and it must fail fast (deadline) instead of hanging the
	// serverless invocation.
	Connect(ctx context.Context) error
	// Disconnect releases the transport.
	Disconnect()
}

// SessionHealth is the result of a read-only session check: resume the
// stored session, report the state, send nothing.
type SessionHealth struct {
	Connected bool
	// Status is one of: connected, disconnected, pairing, logged_out,
	// connection_failed, not_paired, not_configured.
	Status  string
	Account string
	Detail  string
}

// HealthChecker is implemented by senders that can verify the stored
// session without sending a message.
type HealthChecker interface {
	Health(ctx context.Context) (SessionHealth, error)
}

// ProviderError preserves the provider's answer instead of collapsing it
// into a generic "falha sistema proprio": the HTTP status (or the
// whatsmeow failure) and a snippet of the body travel with the error, so
// the queue's last_error and the logs say what actually happened.
type ProviderError struct {
	Status int
	Code   string
	Detail string
	Err    error
}

func (e *ProviderError) Error() string {
	detail := strings.TrimSpace(e.Detail)
	code := strings.TrimSpace(e.Code)
	switch {
	case code != "" && detail != "":
		if e.Status != 0 {
			return fmt.Sprintf("sistema proprio WhatsApp (HTTP %d, %s): %s", e.Status, code, detail)
		}
		return fmt.Sprintf("sistema proprio WhatsApp (%s): %s", code, detail)
	case detail != "":
		if e.Status != 0 {
			return fmt.Sprintf("sistema proprio WhatsApp (HTTP %d): %s", e.Status, detail)
		}
		return "sistema proprio WhatsApp: " + detail
	case e.Err != nil:
		return "sistema proprio WhatsApp: " + e.Err.Error()
	case e.Status != 0:
		return fmt.Sprintf("sistema proprio WhatsApp (HTTP %d)", e.Status)
	default:
		return "falha sistema proprio"
	}
}

func (e *ProviderError) Unwrap() error { return e.Err }

// DocumentDelivery reports whether WhatsApp received the PDF as an attachment
// or whether the sender had to fall back to sending its signed link as text.
type DocumentDelivery struct {
	Attached bool
	LinkSent bool
}

var phoneDigits = regexp.MustCompile(`\D`)

func NormalizePhone(value string) (string, bool) {
	number := phoneDigits.ReplaceAllString(value, "")
	if strings.HasPrefix(number, "55") && len(number) >= 12 {
		return number, true
	}
	if len(number) >= 10 && len(number) <= 11 {
		return "55" + number, true
	}
	return number, len(number) >= 10
}

func (s Sender) proprioConfigured(config Config) bool {
	return strings.TrimSpace(config.ProprioURL) != "" && strings.TrimSpace(config.ProprioToken) != "" && strings.TrimSpace(config.ProprioSession) != ""
}

func (s Sender) proprioSession(config Config) string {
	session := strings.TrimSpace(config.ProprioSession)
	if session == "" {
		session = "inovar"
	}
	return session
}

func (s Sender) SendText(ctx context.Context, config Config, phone, message string) error {
	number, valid := NormalizePhone(phone)
	if !valid {
		return errors.New("telefone invalido")
	}
	if strings.TrimSpace(message) == "" {
		return errors.New("mensagem vazia")
	}
	if s.proprioConfigured(config) {
		return s.sendProprioText(ctx, config, number, message)
	}
	return errors.New("whatsapp nao configurado")
}

// SendDocument entrega um documento (PDF) via o sistema próprio de WhatsApp.
// O documento é baixado da URL assinada e reenviado como anexo multipart; se o
// upload falhar, preserva o fallback legado de enviar o link como texto.
func (s Sender) SendDocument(ctx context.Context, config Config, phone, message, documentURL, documentName string) error {
	_, err := s.SendDocumentWithResult(ctx, config, phone, message, documentURL, documentName)
	return err
}

func (s Sender) SendDocumentWithResult(ctx context.Context, config Config, phone, message, documentURL, documentName string) (DocumentDelivery, error) {
	number, valid := NormalizePhone(phone)
	if !valid {
		return DocumentDelivery{}, errors.New("telefone invalido")
	}
	if strings.TrimSpace(documentURL) == "" {
		return DocumentDelivery{}, errors.New("documento invalido")
	}
	if strings.TrimSpace(documentName) == "" {
		documentName = "Inovar.pdf"
	}
	if s.proprioConfigured(config) {
		if err := s.sendProprioDocument(ctx, config, number, message, documentURL, documentName); err == nil {
			return DocumentDelivery{Attached: true}, nil
		}
		fallback := strings.TrimSpace(message) + "\n\n📎 Documento: " + documentURL
		if err := s.sendProprioText(ctx, config, number, fallback); err != nil {
			return DocumentDelivery{}, err
		}
		return DocumentDelivery{LinkSent: true}, nil
	}
	return DocumentDelivery{}, errors.New("whatsapp nao configurado")
}

func (s Sender) sendProprioText(ctx context.Context, config Config, number, message string) error {
	base := strings.TrimRight(strings.TrimSpace(config.ProprioURL), "/")
	session := s.proprioSession(config)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/sessions/"+url.PathEscape(session)+"/messages", bytes.NewBuffer(mustJSON(map[string]string{
		"to":   number + "@s.whatsapp.net",
		"text": message,
	})))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+config.ProprioToken)
	response, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4<<10))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		code, detail := providerErrorFields(body)
		return &ProviderError{Status: response.StatusCode, Code: code, Detail: detail}
	}
	return nil
}

// providerErrorFields extracts only the structured code/message from a
// JSON error body (bounded to 200 chars). A non-JSON body — plain text,
// HTML, anything the provider returns — is never copied: the queue
// persists error strings, and a raw body could carry anything. The HTTP
// status is always preserved by the caller.
func providerErrorFields(body []byte) (string, string) {
	var decoded struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Error   any    `json:"error"`
	}
	if json.Unmarshal(body, &decoded) != nil {
		return "", ""
	}
	code := strings.TrimSpace(decoded.Code)
	detail := strings.TrimSpace(decoded.Message)
	switch errValue := decoded.Error.(type) {
	case string:
		if code == "" {
			code = strings.TrimSpace(errValue)
		}
	case map[string]any:
		if text, ok := errValue["code"].(string); ok && code == "" {
			code = strings.TrimSpace(text)
		}
		if text, ok := errValue["message"].(string); ok && detail == "" {
			detail = strings.TrimSpace(text)
		}
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}
	if len(code) > 100 {
		code = code[:100]
	}
	return code, detail
}

// downloadDocument baixa o documento da URL assinada (Supabase) para upload multipart.
func (s Sender) downloadDocument(ctx context.Context, documentURL string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, documentURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("falha ao baixar documento")
	}
	return io.ReadAll(io.LimitReader(response.Body, 20<<20))
}

func (s Sender) sendProprioDocument(ctx context.Context, config Config, number, message, documentURL, documentName string) error {
	content, err := s.downloadDocument(ctx, documentURL)
	if err != nil {
		return err
	}
	base := strings.TrimRight(strings.TrimSpace(config.ProprioURL), "/")
	session := s.proprioSession(config)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("to", number+"@s.whatsapp.net"); err != nil {
		return err
	}
	if err := writer.WriteField("caption", message); err != nil {
		return err
	}
	part, err := writer.CreateFormFile("file", documentName)
	if err != nil {
		return err
	}
	if _, err := part.Write(content); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/sessions/"+url.PathEscape(session)+"/messages", body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+config.ProprioToken)
	response, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(response.Body, 4<<10))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		code, detail := providerErrorFields(respBody)
		return &ProviderError{Status: response.StatusCode, Code: code, Detail: detail}
	}
	return nil
}

func (s Sender) client() HTTPDoer {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{Timeout: 25 * time.Second}
}

func mustJSON(value any) []byte {
	encoded, _ := json.Marshal(value)
	return encoded
}
