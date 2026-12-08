package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"inovarapp/core/adapter/whatsapp"
)

func TestWhatsAppHandlerQueuesPrivatePDFForWorker(t *testing.T) {
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := &captureWhatsAppDoer{}
	handler := WhatsAppHandler{Supabase: accountTestClient(t, server), Sender: whatsapp.Sender{HTTPClient: provider}, Defaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "service-key", ProprioSession: "inovar"}}
	input, _ := json.Marshal(map[string]string{"acao": "enviar", "telefone": "(27) 99999-1234", "texto": "Olá, João!", "documento_url": server.URL + "/storage/v1/object/sign/documentos-inovar/os-orcamentos/os.pdf?token=abc", "documento_nome": "OS_João.pdf"})
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp", strings.NewReader(string(input)))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	json.Unmarshal(response.Body.Bytes(), &result)
	if response.Code != http.StatusAccepted || result["enfileirado"] != true || result["status"] != "pendente" {
		t.Fatalf("status=%d result=%#v", response.Code, result)
	}
	if queued["recipient_phone"] != "5527999991234" || queued["message_text"] != "Olá, João!" || queued["document_name"] != "OS_João.pdf" || queued["document_storage_path"] != "os-orcamentos/os.pdf" || queued["document_url"] != nil {
		t.Fatalf("queued private PDF=%#v", queued)
	}
	if provider.multipart || provider.body != nil {
		t.Fatal("delivery must be deferred to the worker")
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(request *http.Request) (*http.Response, error) { return f(request) }

// roundTripperFunc adapta uma função a http.RoundTripper para redirecionar
// hosts externos nos testes.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestWhatsAppHandlerRejectsCustomer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL.String())
		}
	}))
	defer server.Close()
	handler := WhatsAppHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp", strings.NewReader(`{"acao":"enviar","telefone":"27999991234","documento_url":"https://storage.example/os.pdf"}`))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestWhatsAppHandlerManualSendDefaultsExpiryAndSensitive(t *testing.T) {
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := WhatsAppHandler{Supabase: accountTestClient(t, server), Sender: whatsapp.Sender{}, Defaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "service-key", ProprioSession: "inovar"}}
	before := time.Now().UTC()
	input, _ := json.Marshal(map[string]string{"acao": "enviar", "evento": "redefinicao_senha", "telefone": "(27) 99999-1234", "texto": "Sua senha temporária é abc123"})
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp", strings.NewReader(string(input)))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	expiresRaw, _ := queued["expires_at"].(string)
	if expiresRaw == "" {
		t.Fatalf("manual send did not default expires_at: %#v", queued)
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresRaw)
	if err != nil {
		t.Fatal(err)
	}
	if expires.Before(before.Add(23*time.Hour)) || expires.After(before.Add(25*time.Hour)) {
		t.Fatalf("expires_at=%s, want ~24h from now", expiresRaw)
	}
	if sensitive, _ := queued["sensitive"].(bool); !sensitive {
		t.Fatalf("password event must be sensitive: %#v", queued)
	}
}

func TestWhatsAppHandlerManualSendKeepsTeamMessageVisible(t *testing.T) {
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := WhatsAppHandler{Supabase: accountTestClient(t, server), Sender: whatsapp.Sender{}, Defaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "service-key", ProprioSession: "inovar"}}
	input, _ := json.Marshal(map[string]string{"acao": "enviar", "evento": "mensagem_equipe", "telefone": "(27) 99999-1234", "texto": "Olá!"})
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp", strings.NewReader(string(input)))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if sensitive, _ := queued["sensitive"].(bool); sensitive {
		t.Fatalf("team message must not be sensitive: %#v", queued)
	}
}

func webhookTestSignature(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestWhatsAppWebhookStoresInboundMessage(t *testing.T) {
	var stored map[string]any
	var storedPrefer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/v1/whatsapp_received_messages" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
			return
		}
		storedPrefer = r.Header.Get("Prefer")
		if err := json.NewDecoder(r.Body).Decode(&stored); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	handler := WhatsAppWebhookHandler{Supabase: accountTestClient(t, server), WebhookSecret: "webhook-secret"}
	body := `{"id":"evt-1","type":"message.received","session_id":"inovar","timestamp":"2026-12-08T17:00:00Z","data":{"id":"msg-1","chat":"5527999991234@s.whatsapp.net","sender":"5527999991234@s.whatsapp.net","push_name":"Maria","from_me":false,"text":"Olá, meu ar parou de gelar","timestamp":"2026-12-08T16:59:00Z"}}`
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp/webhook", strings.NewReader(body))
	request.Header.Set("X-Webhook-Signature", webhookTestSignature("webhook-secret", body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("webhook status=%d body=%s", response.Code, response.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result["armazenada"] != true {
		t.Fatalf("webhook result=%s", response.Body.String())
	}
	if stored["sender_phone"] != "5527999991234" || stored["push_name"] != "Maria" || stored["text"] != "Olá, meu ar parou de gelar" || stored["message_id"] != "msg-1" || stored["session_id"] != "inovar" || storedPrefer != "return=minimal" {
		t.Fatalf("stored row=%#v prefer=%q", stored, storedPrefer)
	}
}

func TestWhatsAppWebhookRejectsBadSignatureAndIgnoresOtherEvents(t *testing.T) {
	stored := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stored = true
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	handler := WhatsAppWebhookHandler{Supabase: accountTestClient(t, server), WebhookSecret: "webhook-secret"}
	call := func(body, signature string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/whatsapp/webhook", strings.NewReader(body))
		if signature != "" {
			request.Header.Set("X-Webhook-Signature", signature)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	received := `{"id":"evt-1","type":"message.received","session_id":"inovar","timestamp":"2026-12-08T17:00:00Z","data":{"id":"msg-1","chat":"5527999991234@s.whatsapp.net","from_me":false,"text":"oi","timestamp":"2026-12-08T16:59:00Z"}}`
	if res := call(received, "sha256=deadbeef"); res.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature: status=%d body=%s, want 401", res.Code, res.Body.String())
	}
	if res := call(received, ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("missing signature: status=%d, want 401", res.Code)
	}
	sessionEvent := `{"id":"evt-2","type":"session.connected","session_id":"inovar","timestamp":"2026-12-08T17:00:00Z","data":{}}`
	if res := call(sessionEvent, webhookTestSignature("webhook-secret", sessionEvent)); res.Code != http.StatusOK {
		t.Fatalf("session event: status=%d body=%s, want 200 ignored", res.Code, res.Body.String())
	}
	ownMessage := `{"id":"evt-3","type":"message.received","session_id":"inovar","timestamp":"2026-12-08T17:00:00Z","data":{"id":"msg-2","chat":"5527999991234@s.whatsapp.net","from_me":true,"text":"resposta","timestamp":"2026-12-08T16:59:00Z"}}`
	if res := call(ownMessage, webhookTestSignature("webhook-secret", ownMessage)); res.Code != http.StatusOK {
		t.Fatalf("own message: status=%d, want 200 ignored", res.Code)
	}
	if stored {
		t.Fatal("rejected or ignored events must not reach Supabase")
	}
	// Without the shared secret the endpoint refuses instead of
	// accepting unsigned webhooks.
	unconfigured := WhatsAppWebhookHandler{Supabase: accountTestClient(t, server)}
	if res := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/whatsapp/webhook", strings.NewReader(received))
		response := httptest.NewRecorder()
		unconfigured.ServeHTTP(response, request)
		return response
	}(); res.Code != http.StatusServiceUnavailable {
		t.Fatalf("no secret: status=%d, want 503", res.Code)
	}
}

func TestWhatsAppInboxListsReceivedForTeamOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/rest/v1/whatsapp_received_messages":
			if r.URL.Query().Get("order") != "received_at.desc" || r.URL.Query().Get("limit") != "50" {
				t.Errorf("inbox query=%s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":1,"sender_phone":"5527999991234","push_name":"Maria","text":"oi","media_type":"","received_at":"2026-12-08T16:59:00Z"}]`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := WhatsAppInboxHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodGet, "/api/whatsapp/recebidas", nil)
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "5527999991234") {
		t.Fatalf("inbox status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestWhatsAppHandlerManualSendKeepsCallerIdempotencyKey(t *testing.T) {
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := WhatsAppHandler{Supabase: accountTestClient(t, server), Sender: whatsapp.Sender{}, Defaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "service-key", ProprioSession: "inovar"}}
	input, _ := json.Marshal(map[string]string{"acao": "enviar", "evento": "agendamento_criado", "idempotencia": "agendamento:service-1:2027-06-15:10:00", "telefone": "(27) 99999-1234", "texto": "Seu atendimento foi agendado."})
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp", strings.NewReader(string(input)))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if queued["idempotency_key"] != "agendamento:service-1:2027-06-15:10:00" {
		t.Fatalf("idempotency_key=%#v, want the caller key (W-16)", queued["idempotency_key"])
	}
}

// TestWhatsAppConnectFailureHidesProviderDetail trava a O-22: na falha de
// conexão com o serviço próprio, o cliente recebe só a mensagem genérica —
// sem "detalhe" com o erro bruto do provedor (que pode conter host interno).
func TestWhatsAppConnectFailureHidesProviderDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := WhatsAppHandler{
		Supabase: accountTestClient(t, server),
		Defaults: whatsapp.Config{ProprioURL: "http://internal-host-marker:9999", ProprioToken: "service-key", ProprioSession: "inovar"},
		HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
			return nil, &testProviderError{msg: "dial tcp internal-host-marker:9999: connect: connection refused"}
		}),
	}
	request := httptest.NewRequest(http.MethodPost, "/api/whatsapp", strings.NewReader(`{"acao":"conectar"}`))
	request.Header.Set("Authorization", "Bearer <redacted>")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusBadGateway || result["error"] != "Falha ao falar com o sistema WhatsApp" {
		t.Fatalf("status=%d result=%#v", response.Code, result)
	}
	if _, hasDetail := result["detalhe"]; hasDetail {
		t.Errorf("response leaks provider detail: %#v", result)
	}
	if strings.Contains(response.Body.String(), "internal-host-marker") {
		t.Errorf("response leaks provider host: %s", response.Body.String())
	}
}

type testProviderError struct{ msg string }

func (e *testProviderError) Error() string { return e.msg }
