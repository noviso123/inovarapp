package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mailadapter "inovarapp/core/adapter/email"
)

type emailSenderFunc func(context.Context, mailadapter.Config, mailadapter.Message) (string, error)

func (f emailSenderFunc) Send(ctx context.Context, cfg mailadapter.Config, msg mailadapter.Message) (string, error) {
	return f(ctx, cfg, msg)
}

// P1-4: antes da migração para o OAuth, a senha de app legada armazenada
// continua alimentando o SMTP. Este teste cobre esse fallback pré-migração.
func TestEmailHandlerUsesLegacyAppPasswordOnlyBeforeGoogleMigration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case technicianSettingsPath:
			_, _ = io.WriteString(w, `{"email_gmail_user":"inovar@example.com","email_gmail_pass":"stored-secret"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var sent mailadapter.Message
	var config mailadapter.Config
	handler := EmailHandler{Supabase: accountTestClient(t, server), Sender: emailSenderFunc(func(_ context.Context, c mailadapter.Config, m mailadapter.Message) (string, error) {
		sent = m
		config = c
		return "", nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(`{"acao":"enviar","para":"cliente@example.com","assunto":"Orçamento — João","html":"<p>Olá, João! ❄️</p>"}`))
	req.Header.Set("Authorization", "Bearer user-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var result map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusOK || result["ok"] != true || result["canal"] != "gmail" {
		t.Fatalf("status=%d result=%#v", res.Code, result)
	}
	if sent.To != "cliente@example.com" || sent.Subject != "Orçamento — João" || sent.HTML != "<p>Olá, João! ❄️</p>" || config.Username != "inovar@example.com" || config.Password != "stored-secret" {
		t.Fatalf("sent=%#v config=%#v", sent, config)
	}
}

func TestEmailHandlerIgnoresLegacyAppPasswordWhenGoogleConnected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case technicianSettingsPath:
			_, _ = io.WriteString(w, `{"email_gmail_user":"inovar@example.com","email_gmail_pass":"stored-secret","email_google_account":"google@example.com","email_google_refresh_token":"refresh-token"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var config mailadapter.Config
	handler := EmailHandler{
		Supabase: accountTestClient(t, server),
		// Defaults com senha de ambiente: nem ela pode alcançar o SMTP
		// quando o OAuth está configurado.
		Defaults: mailadapter.Config{Username: "env@example.com", Password: "env-secret", GoogleClientID: "client-id", GoogleClientSecret: "client-secret"},
		Sender: emailSenderFunc(func(_ context.Context, c mailadapter.Config, _ mailadapter.Message) (string, error) {
			config = c
			return "", nil
		}),
	}
	req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(`{"acao":"enviar","para":"cliente@example.com","assunto":"Orçamento","html":"<p>Olá!</p>"}`))
	req.Header.Set("Authorization", "Bearer user-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if config.Password != "" {
		t.Fatalf("legacy app password reached the sender after Google OAuth: %#v", config)
	}
	if config.GoogleRefreshToken != "refresh-token" || config.Username != "google@example.com" {
		t.Fatalf("OAuth config not loaded: %#v", config)
	}
}

func TestEmailHandlerRejectsCustomerAndInvalidInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
		}
	}))
	defer server.Close()
	handler := EmailHandler{Supabase: accountTestClient(t, server), Defaults: mailadapter.Config{Username: "inovar@example.com", Password: "secret"}, Sender: emailSenderFunc(func(context.Context, mailadapter.Config, mailadapter.Message) (string, error) {
		t.Fatal("sender called")
		return "", nil
	})}
	for _, body := range []string{`{"acao":"enviar","para":"cliente@example.com","assunto":"x","html":"<p>x</p>"}`, `{"acao":"desconhecida"}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer user-token")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusForbidden {
			t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
		}
	}
}

func TestEmailBulkDisparoRejectsCustomerBeforeServiceRoleRead(t *testing.T) {
	// D-09: o disparo lê TODOS os clientes + e-mails via service_role
	// (email.go sendBulk) — o único controle é o portão de papel no
	// início do handler. Um CLIENTE não pode alcançar essa leitura.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"client-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"client-1","tipo":"CLIENTE"}]`)
		default:
			t.Errorf("D-09: cliente alcançou leitura privilegiada: %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := EmailHandler{Supabase: accountTestClient(t, server), Defaults: mailadapter.Config{Username: "inovar@example.com", Password: "secret"}, Sender: emailSenderFunc(func(context.Context, mailadapter.Config, mailadapter.Message) (string, error) {
		t.Fatal("sender called for a customer bulk send")
		return "", nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(`{"acao":"disparo"}`))
	req.Header.Set("Authorization", "Bearer client-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestEmailBulkDisparoSendsOnlyToCustomersWithEmail(t *testing.T) {
	// D-09: o disparo de equipe lê os clientes com service_role (apikey +
	// Bearer de serviço, nunca o JWT do chamador) e só envia a quem tem
	// e-mail no perfil — cliente sem perfil ou sem e-mail é ignorado.
	var sent []mailadapter.Message
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case technicianSettingsPath:
			_, _ = io.WriteString(w, `{}`)
		case "/rest/v1/customers":
			if r.Header.Get("Authorization") != "Bearer server-secret" || r.Header.Get("apikey") != "server-secret" {
				t.Errorf("bulk customer read did not use the service role: auth=%q apikey=%q", r.Header.Get("Authorization"), r.Header.Get("apikey"))
			}
			if !strings.Contains(r.URL.Query().Get("select"), "profiles!customers_profile_id_fkey(email)") {
				t.Errorf("bulk customer read lost the profile e-mail embed: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":"c1","nome":"João","profile_id":"p1","profiles":{"email":"joao@example.com"}},{"id":"c2","nome":"Ana","profile_id":"p2","profiles":null},{"id":"c3","nome":"Bia","profile_id":"p3","profiles":{"email":""}}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := EmailHandler{Supabase: accountTestClient(t, server), Defaults: mailadapter.Config{Username: "inovar@example.com", Password: "secret"}, Sender: emailSenderFunc(func(_ context.Context, _ mailadapter.Config, m mailadapter.Message) (string, error) {
		sent = append(sent, m)
		return "", nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(`{"acao":"disparo"}`))
	req.Header.Set("Authorization", "Bearer team-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var result map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusOK || result["totalClientesComEmail"] != float64(1) || result["enviados"] != float64(1) || result["falhas"] != float64(0) {
		t.Fatalf("status=%d result=%#v sent=%#v", res.Code, result, sent)
	}
	if len(sent) != 1 || sent[0].To != "joao@example.com" || sent[0].Subject != "InovarApp — e-mail de teste" {
		t.Fatalf("bulk recipients=%#v", sent)
	}
}

func TestRenderEmailTestEscapesCustomerName(t *testing.T) {
	body, err := renderEmailTest(`<script>alert(1)</script>`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("unsafe HTML template output: %s", body)
	}
}

func TestEmailHandlerTestUsesRequestedRecipientAndLegacyFallback(t *testing.T) {
	for _, test := range []struct {
		name, body, wantTo, wantGreeting string
	}{
		{name: "authenticated account recipient", body: `{"acao":"testar","para":"tecnico@example.com","nome":"João Silva"}`, wantTo: "tecnico@example.com", wantGreeting: "Olá, João!"},
		{name: "legacy default recipient", body: `{"acao":"testar"}`, wantTo: "jhonatan.satiro1@gmail.com", wantGreeting: "Olá, Jhonatan!"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/auth/v1/user":
					_, _ = io.WriteString(w, `{"id":"user-1"}`)
				case "/rest/v1/profiles":
					_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
				case technicianSettingsPath:
					_, _ = io.WriteString(w, `{}`)
				default:
					t.Errorf("unexpected request %s", r.URL.String())
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			var sent mailadapter.Message
			handler := EmailHandler{Supabase: accountTestClient(t, server), Defaults: mailadapter.Config{Username: "inovar@example.com", Password: "secret"}, Sender: emailSenderFunc(func(_ context.Context, _ mailadapter.Config, message mailadapter.Message) (string, error) {
				sent = message
				return "", nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(test.body))
			req.Header.Set("Authorization", "Bearer user-token")
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != http.StatusOK || !strings.Contains(sent.HTML, test.wantGreeting) {
				t.Fatalf("status=%d body=%s message=%#v", res.Code, res.Body.String(), sent)
			}
			if sent.To != test.wantTo {
				t.Fatalf("recipient=%q want %q", sent.To, test.wantTo)
			}
		})
	}
}

func TestEmailHandlerTestReturnsFailureMessageInClientContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case technicianSettingsPath:
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := EmailHandler{Supabase: accountTestClient(t, server), Defaults: mailadapter.Config{Username: "inovar@example.com", Password: "secret"}, Sender: emailSenderFunc(func(context.Context, mailadapter.Config, mailadapter.Message) (string, error) {
		return "", context.DeadlineExceeded
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(`{"acao":"testar","para":"tecnico@example.com","nome":"João"}`))
	req.Header.Set("Authorization", "Bearer user-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var result map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusOK || result["ok"] != false || !strings.Contains(result["mensagem"].(string), "Falha ao enviar o teste.") {
		t.Fatalf("status=%d result=%#v", res.Code, result)
	}
	if result["error"] != nil {
		t.Fatalf("legacy error property should be normalized to mensagem: %#v", result)
	}
}

// TestEmailHandlerSendFailureHidesProviderDetail trava a O-22: na falha de
// envio, o cliente recebe só "Falha no envio de e-mail" — sem "detalhe" com
// o erro bruto do provedor (que pode conter host/credencial).
func TestEmailHandlerSendFailureHidesProviderDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case technicianSettingsPath:
			_, _ = io.WriteString(w, `{"email_gmail_user":"inovar@example.com","email_gmail_pass":"stored-secret"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := EmailHandler{Supabase: accountTestClient(t, server), Defaults: mailadapter.Config{Username: "inovar@example.com", Password: "secret"}, Sender: emailSenderFunc(func(context.Context, mailadapter.Config, mailadapter.Message) (string, error) {
		return "", &testProviderError{msg: "smtp.internal-marker: 535 auth failed for stored-secret"}
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/email", strings.NewReader(`{"acao":"enviar","para":"cliente@example.com","assunto":"Oi","html":"<p>Oi</p>"}`))
	req.Header.Set("Authorization", "Bearer <redacted>")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var result map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusBadGateway || result["error"] != "Falha no envio de e-mail" {
		t.Fatalf("status=%d result=%#v", res.Code, result)
	}
	if _, hasDetail := result["detalhe"]; hasDetail {
		t.Errorf("response leaks provider detail: %#v", result)
	}
	if strings.Contains(res.Body.String(), "internal-marker") || strings.Contains(res.Body.String(), "stored-secret") {
		t.Errorf("response leaks provider internals: %s", res.Body.String())
	}
}
