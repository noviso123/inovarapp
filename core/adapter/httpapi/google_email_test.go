package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// P1-4: conectar o Google completa a migração para o OAuth — a senha de app
// legada é removida do tecnico.json junto com a conexão.
func TestGoogleEmailConnectPurgesLegacyAppPassword(t *testing.T) {
	identityServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer provider-token" {
			t.Errorf("identity lookup did not receive the provider token")
		}
		_, _ = io.WriteString(w, `{"sub":"google-sub-1","email":"inovar@example.com","email_verified":true}`)
	}))
	defer identityServer.Close()

	var saved map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1","identities":[{"provider":"google","identity_data":{"sub":"google-sub-1"}}]}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case technicianSettingsPath:
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `{"email_gmail_pass":"legacy-secret","email_google_account":"","email_google_refresh_token":""}`)
				return
			}
			if r.Method == http.MethodPost {
				if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
					t.Fatal(err)
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	handler := GoogleEmailHandler{
		Supabase:     accountTestClient(t, server),
		HTTP:         identityServer.Client(),
		IdentityAPI:  identityServer.URL,
		ClientID:     "client-id",
		ClientSecret: "client-secret",
	}
	req := httptest.NewRequest(http.MethodPost, "/api/google-email", strings.NewReader(`{"action":"connect","providerToken":"provider-token","providerRefreshToken":"refresh-token"}`))
	req.Header.Set("Authorization", "Bearer user-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status/body = %d %s", res.Code, res.Body)
	}
	var result map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["connected"] != true || result["email"] != "inovar@example.com" {
		t.Fatalf("connect result = %#v", result)
	}
	if string(saved["email_google_refresh_token"]) != `"refresh-token"` || string(saved["email_google_account"]) != `"inovar@example.com"` {
		t.Fatalf("OAuth connection was not stored: %s", marshalSettings(saved))
	}
	if _, exists := saved["email_gmail_pass"]; exists {
		t.Fatalf("legacy app password survived the Google connect: %s", marshalSettings(saved))
	}
}
