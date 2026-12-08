package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"inovarapp/core/adapter/supabase"
)

func calendarTokensTestHandler(t *testing.T, server *httptest.Server) CalendarFeedTokensHandler {
	t.Helper()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return CalendarFeedTokensHandler{Supabase: client}
}

func calendarTokensTestServer(t *testing.T, userID, role, stored string, saved *map[string]json.RawMessage) *httptest.Server {
	t.Helper()
	current := stored
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"`+userID+`"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"`+userID+`","tipo":"`+role+`"}]`)
		case technicianSettingsPath:
			if r.Method == http.MethodGet {
				if current == "" {
					http.NotFound(w, r)
					return
				}
				_, _ = io.WriteString(w, current)
				return
			}
			if r.Method == http.MethodPost {
				if r.Header.Get("X-Upsert") != "true" {
					t.Errorf("storage update without X-Upsert: %#v", r.Header)
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if saved != nil {
					*saved = body
				}
				encoded, _ := json.Marshal(body)
				current = string(encoded)
				w.WriteHeader(http.StatusOK)
				return
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
}

func calendarTokensFromSavedResponse(t *testing.T, body string) []map[string]any {
	t.Helper()
	var decoded struct {
		OK     bool             `json:"ok"`
		Tokens []map[string]any `json:"tokens"`
		Error  string           `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("invalid tokens response %q: %v", body, err)
	}
	if !decoded.OK {
		t.Fatalf("tokens response not ok: %s", body)
	}
	return decoded.Tokens
}

func TestCalendarFeedTokensHandlerRequiresTeamRole(t *testing.T) {
	server := calendarTokensTestServer(t, "user-a", "TECNICO", `{"calendario_tokens":[]}`, nil)
	defer server.Close()
	handler := calendarTokensTestHandler(t, server)

	unauthenticated := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, "/api/calendario-ics/token", nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d %s", unauthenticated.Code, unauthenticated.Body.String())
	}

	customerServer := calendarTokensTestServer(t, "user-c", "CLIENTE", `{"calendario_tokens":[]}`, nil)
	defer customerServer.Close()
	customerHandler := calendarTokensTestHandler(t, customerServer)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		var body io.Reader
		if method == http.MethodPost {
			body = strings.NewReader(`{"acao":"gerar"}`)
		}
		req := httptest.NewRequest(method, "/api/calendario-ics/token", body)
		req.Header.Set("Authorization", "Bearer customer-token")
		recorder := httptest.NewRecorder()
		customerHandler.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("customer %s status = %d %s", method, recorder.Code, recorder.Body.String())
		}
	}
}

func TestCalendarFeedTokensHandlerListsOnlyOwnTokens(t *testing.T) {
	stored := `{"calendario_tokens":[
		{"id":"ct-a","user_id":"user-a","rotulo":"Ana","token":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false},
		{"id":"ct-b","user_id":"user-b","rotulo":"Beto","token":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false}
	]}`
	server := calendarTokensTestServer(t, "user-a", "TECNICO", stored, nil)
	defer server.Close()
	handler := calendarTokensTestHandler(t, server)

	req := httptest.NewRequest(http.MethodGet, "/api/calendario-ics/token", nil)
	req.Header.Set("Authorization", "Bearer team-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status/body = %d %s", recorder.Code, recorder.Body.String())
	}
	tokens := calendarTokensFromSavedResponse(t, recorder.Body.String())
	if len(tokens) != 1 || tokens[0]["id"] != "ct-a" || tokens[0]["ativo"] != true {
		t.Fatalf("own tokens = %v", tokens)
	}
	if tokens[0]["token"] == "" {
		t.Fatal("owner did not receive the token value needed to build the subscription link")
	}
}

func TestCalendarFeedTokensHandlerRotateRevokesPreviousOnlyForCaller(t *testing.T) {
	var saved map[string]json.RawMessage
	stored := `{"calendario_token":"legacy-global","calendario_tokens":[
		{"id":"ct-a","user_id":"user-a","rotulo":"Ana","token":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false},
		{"id":"ct-b","user_id":"user-b","rotulo":"Beto","token":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false}
	]}`
	server := calendarTokensTestServer(t, "user-a", "TECNICO", stored, &saved)
	defer server.Close()
	handler := calendarTokensTestHandler(t, server)

	req := httptest.NewRequest(http.MethodPost, "/api/calendario-ics/token", strings.NewReader(`{"acao":"rotacionar","rotulo":"Ana"}`))
	req.Header.Set("Authorization", "Bearer team-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status/body = %d %s", recorder.Code, recorder.Body.String())
	}
	tokens := calendarTokensFromSavedResponse(t, recorder.Body.String())
	active := 0
	for _, token := range tokens {
		if token["ativo"] == true {
			active++
			if len(token["token"].(string)) != 64 {
				t.Fatalf("rotated token is not 64 hex chars: %v", token)
			}
		}
	}
	if active != 1 {
		t.Fatalf("expected exactly one active token after rotation, got %d: %v", active, tokens)
	}
	var storedTokens []struct {
		ID      string `json:"id"`
		UserID  string `json:"user_id"`
		Revoked bool   `json:"revogado"`
	}
	if err := json.Unmarshal(saved["calendario_tokens"], &storedTokens); err != nil {
		t.Fatal(err)
	}
	byID := map[string]struct {
		ID      string `json:"id"`
		UserID  string `json:"user_id"`
		Revoked bool   `json:"revogado"`
	}{}
	for _, token := range storedTokens {
		byID[token.ID] = token
	}
	if !byID["ct-a"].Revoked {
		t.Fatal("previous token of the caller was not revoked")
	}
	if byID["ct-b"].Revoked {
		t.Fatal("another user's token was revoked by this rotation")
	}
	if _, exists := saved["calendario_token"]; exists {
		t.Fatal("legacy single token was not removed from storage")
	}
}

func TestCalendarFeedTokensHandlerRevoke(t *testing.T) {
	var saved map[string]json.RawMessage
	stored := `{"calendario_tokens":[
		{"id":"ct-a","user_id":"user-a","rotulo":"Ana","token":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false},
		{"id":"ct-b","user_id":"user-b","rotulo":"Beto","token":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false}
	]}`
	server := calendarTokensTestServer(t, "user-a", "TECNICO", stored, &saved)
	defer server.Close()
	handler := calendarTokensTestHandler(t, server)

	foreign := httptest.NewRecorder()
	foreignReq := httptest.NewRequest(http.MethodPost, "/api/calendario-ics/token", strings.NewReader(`{"acao":"revogar","id":"ct-b"}`))
	foreignReq.Header.Set("Authorization", "Bearer team-token")
	handler.ServeHTTP(foreign, foreignReq)
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke status = %d %s", foreign.Code, foreign.Body.String())
	}

	own := httptest.NewRecorder()
	ownReq := httptest.NewRequest(http.MethodPost, "/api/calendario-ics/token", strings.NewReader(`{"acao":"revogar","id":"ct-a"}`))
	ownReq.Header.Set("Authorization", "Bearer team-token")
	handler.ServeHTTP(own, ownReq)
	if own.Code != http.StatusOK {
		t.Fatalf("own revoke status = %d %s", own.Code, own.Body.String())
	}
	tokens := calendarTokensFromSavedResponse(t, own.Body.String())
	if len(tokens) != 1 || tokens[0]["ativo"] != false || tokens[0]["revogado"] != true {
		t.Fatalf("revoked token still listed as active: %v", tokens)
	}

	unknown := httptest.NewRecorder()
	unknownReq := httptest.NewRequest(http.MethodPost, "/api/calendario-ics/token", strings.NewReader(`{"acao":"explodir"}`))
	unknownReq.Header.Set("Authorization", "Bearer team-token")
	handler.ServeHTTP(unknown, unknownReq)
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown action status = %d %s", unknown.Code, unknown.Body.String())
	}
}
