package email

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// P1-4: o canal de e-mail é a Gmail API via OAuth. Estes testes cobrem o
// envio com refresh token (mock), a renovação após 401 e a preferência pelo
// OAuth sobre a senha de app legada.

type recordingSender struct {
	called *bool
	err    error
}

func (s recordingSender) Send(context.Context, Config, Message) (string, error) {
	*s.called = true
	return "recorded-id", s.err
}

func googleOAuthTestConfig(refreshToken string) Config {
	return Config{
		Username:           "inovar@example.com",
		GoogleRefreshToken: refreshToken,
		GoogleClientID:     "client-id",
		GoogleClientSecret: "client-secret",
	}
}

func TestGoogleAPISenderSendsThroughGmailAPIWithOAuth(t *testing.T) {
	var tokenCalls, sendCalls int32
	var sendAuth, sendRaw string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			atomic.AddInt32(&tokenCalls, 1)
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "refresh-token-1" || r.Form.Get("client_id") != "client-id" || r.Form.Get("client_secret") != "client-secret" {
				t.Errorf("token form = %#v", r.Form)
			}
			_, _ = io.WriteString(w, `{"access_token":"access-1","expires_in":3600}`)
		case "/send":
			atomic.AddInt32(&sendCalls, 1)
			sendAuth = r.Header.Get("Authorization")
			var payload struct {
				Raw string `json:"raw"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			decoded, err := base64.RawURLEncoding.DecodeString(payload.Raw)
			if err != nil {
				t.Fatal(err)
			}
			sendRaw = string(decoded)
			_, _ = io.WriteString(w, `{"id":"msg-1"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	sender := GoogleAPISender{TokenURL: server.URL + "/token", SendURL: server.URL + "/send"}
	id, err := sender.Send(context.Background(), googleOAuthTestConfig("refresh-token-1"), Message{To: "cliente@example.com", Subject: "Orçamento — João", HTML: "<p>Olá, João! ❄️</p>"})
	if err != nil || id != "msg-1" {
		t.Fatalf("id=%q error=%v", id, err)
	}
	if tokenCalls != 1 || sendCalls != 1 || sendAuth != "Bearer access-1" {
		t.Fatalf("tokenCalls=%d sendCalls=%d auth=%q", tokenCalls, sendCalls, sendAuth)
	}
	if !strings.Contains(sendRaw, "To: <cliente@example.com>") || !strings.Contains(sendRaw, "Content-Type: text/html; charset=UTF-8") || !strings.Contains(sendRaw, "From: ") || !strings.Contains(sendRaw, "inovar@example.com") {
		t.Fatalf("gmail raw payload missing headers/recipient: %q", sendRaw)
	}
}

func TestGoogleAPISenderRefreshesAccessTokenAfterUnauthorized(t *testing.T) {
	var tokenCalls, sendCalls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			call := atomic.AddInt32(&tokenCalls, 1)
			_, _ = io.WriteString(w, `{"access_token":"access-`+strings.Repeat("x", int(call))+`","expires_in":3600}`)
		case "/send":
			call := atomic.AddInt32(&sendCalls, 1)
			if call == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"id":"msg-2"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	sender := GoogleAPISender{TokenURL: server.URL + "/token", SendURL: server.URL + "/send"}
	id, err := sender.Send(context.Background(), googleOAuthTestConfig("refresh-token-2"), Message{To: "cliente@example.com", Subject: "Teste", HTML: "<p>teste</p>"})
	if err != nil || id != "msg-2" {
		t.Fatalf("id=%q error=%v", id, err)
	}
	if tokenCalls != 2 || sendCalls != 2 {
		t.Fatalf("tokenCalls=%d sendCalls=%d", tokenCalls, sendCalls)
	}
}

func TestGoogleAPISenderRejectsIncompleteOAuthConfig(t *testing.T) {
	sender := GoogleAPISender{}
	for _, config := range []Config{
		{Username: "inovar@example.com"},
		{Username: "inovar@example.com", GoogleRefreshToken: "refresh-token-3"},
		{Username: "inovar@example.com", GoogleRefreshToken: "refresh-token-3", GoogleClientID: "client-id"},
	} {
		if _, err := sender.Send(context.Background(), config, Message{To: "cliente@example.com", Subject: "Teste", HTML: "<p>teste</p>"}); err == nil || !strings.Contains(err.Error(), "OAuth") {
			t.Fatalf("config=%#v error=%v", config, err)
		}
	}
}

func TestConfiguredSenderPrefersGoogleOverLegacyAppPassword(t *testing.T) {
	var googleCalled, smtpCalled bool
	sender := ConfiguredSender{
		Google: recordingSender{called: &googleCalled},
		SMTP:   recordingSender{called: &smtpCalled},
	}
	config := googleOAuthTestConfig("refresh-token-4")
	config.Password = "legacy-app-password"
	if _, err := sender.Send(context.Background(), config, Message{To: "cliente@example.com", Subject: "Teste", HTML: "<p>teste</p>"}); err != nil {
		t.Fatal(err)
	}
	if !googleCalled || smtpCalled {
		t.Fatalf("googleCalled=%v smtpCalled=%v", googleCalled, smtpCalled)
	}
}

func TestConfiguredSenderUsesLegacySMTPOnlyWithoutOAuth(t *testing.T) {
	var googleCalled, smtpCalled bool
	sender := ConfiguredSender{
		Google: recordingSender{called: &googleCalled},
		SMTP:   recordingSender{called: &smtpCalled},
	}
	config := Config{Username: "inovar@example.com", Password: "legacy-app-password"}
	if _, err := sender.Send(context.Background(), config, Message{To: "cliente@example.com", Subject: "Teste", HTML: "<p>teste</p>"}); err != nil {
		t.Fatal(err)
	}
	if googleCalled || !smtpCalled {
		t.Fatalf("googleCalled=%v smtpCalled=%v", googleCalled, smtpCalled)
	}
}

func TestGoogleOAuthConfiguredRequiresRefreshToken(t *testing.T) {
	if (Config{GoogleClientID: "id", GoogleClientSecret: "secret"}).GoogleOAuthConfigured() {
		t.Fatal("OAuth reported configured without a refresh token")
	}
	if !googleOAuthTestConfig("refresh-token-5").GoogleOAuthConfigured() {
		t.Fatal("OAuth not reported configured with a refresh token")
	}
}
