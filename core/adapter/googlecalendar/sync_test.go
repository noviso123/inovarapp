package googlecalendar

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"inovarapp/core/adapter/supabase"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestEventPayloadKeepsLegacySummaryAndBrasiliaTime(t *testing.T) {
	got, err := EventPayload(serviceRow{ID: "os-1", Description: "Limpeza de Ar", Status: "AGENDADO", ScheduledDate: "2026-10-03", ScheduledTime: "14:30"}, customerRow{Name: "João", WhatsApp: "2799", Address: "Rua A", Neighborhood: "Centro", City: "Vitória"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary != "Inovar: Limpeza de Ar — João" || got.Location != "Rua A, Centro, Vitória" || got.Start.DateTime != "2026-10-03T17:30:00Z" || got.End.DateTime != "2026-10-03T19:30:00Z" || got.ExtendedProperties.Private.ServiceID != "os-1" {
		t.Fatalf("event payload=%#v", got)
	}
	if EventID("os-1") != EventID("os-1") || !strings.HasPrefix(EventID("os-1"), "inovar") {
		t.Fatalf("event ID=%s", EventID("os-1"))
	}
}

func TestCalendarHandlerSyncsThroughCallerJWTAndStoresConnection(t *testing.T) {
	const userID = "11111111-1111-4111-8111-111111111111"
	const serviceRole = "server-role"
	var storageEnvelope []byte
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			if r.Header.Get("Authorization") != "Bearer user-token" {
				t.Errorf("auth user token=%q", r.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(w, `{"id":"`+userID+`"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"`+userID+`","tipo":"TECNICO"}]`)
		case "/rest/v1/services":
			if r.Header.Get("Authorization") != "Bearer user-token" {
				t.Errorf("services must use caller JWT: %q", r.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(w, `[{"id":"service-1","cliente_id":"client-1","tipo":"LIMPEZA","descricao":"Limpeza de Ar","status":"AGENDADO","data_agendamento":"2026-10-05","hora_agendamento":"10:00"}]`)
		case "/rest/v1/customers":
			if r.Header.Get("Authorization") != "Bearer user-token" {
				t.Errorf("customers must use caller JWT: %q", r.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(w, `[{"id":"client-1","nome":"João","whatsapp":"27999","endereco":"Rua A","bairro":"Centro","cidade":"Vitória"}]`)
		case "/storage/v1/object/documentos-inovar/config/google/" + userID + ".json":
			if r.Header.Get("Authorization") != "Bearer "+serviceRole {
				t.Errorf("storage must use server role")
			}
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodGet {
				if len(storageEnvelope) == 0 {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write(storageEnvelope)
				return
			}
			if r.Method == http.MethodPost {
				storageEnvelope, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
				return
			}
			t.Errorf("unexpected Storage method %s", r.Method)
		default:
			t.Errorf("unexpected Supabase request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: serviceRole})
	if err != nil {
		t.Fatal(err)
	}
	connection := Connection{AccessToken: "google-token", ExpiresAt: time.Now().Add(time.Hour).UnixMilli(), Events: map[string]string{}}
	if err := client.StoreGoogleConnection(t.Context(), userID, connection); err != nil {
		t.Fatal(err)
	}
	var googleCalls []string
	google := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		googleCalls = append(googleCalls, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer google-token" {
			t.Errorf("google bearer=%q", r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodPut {
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		if r.Method == http.MethodPost {
			var event map[string]any
			if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
				t.Fatal(err)
			}
			if event["id"] != EventID("service-1") || event["summary"] != "Inovar: Limpeza de Ar — João" {
				t.Errorf("Google event=%#v", event)
			}
			return &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		t.Errorf("unexpected Google method %s", r.Method)
		return &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	handler := Handler{Supabase: client, HTTP: google}
	request := httptest.NewRequest(http.MethodPost, "/api/google-calendar", strings.NewReader(`{"action":"sync"}`))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var result SyncResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Connected || result.Changed != 1 || result.LastSync == "" {
		t.Fatalf("sync result=%#v", result)
	}
	if strings.Join(googleCalls, ",") != "PUT /calendar/v3/calendars/primary/events/"+EventID("service-1")+",POST /calendar/v3/calendars/primary/events" {
		t.Fatalf("Google calls=%v", googleCalls)
	}
	mu.Lock()
	saved := append([]byte(nil), storageEnvelope...)
	mu.Unlock()
	var envelope struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(saved, &envelope); err != nil || envelope.Data == "" {
		t.Fatalf("updated encrypted connection missing: %s %v", saved, err)
	}
}

func TestCalendarConnectConfirmsLinkedGoogleIdentityBeforeStoring(t *testing.T) {
	const userID = "11111111-1111-4111-8111-111111111111"
	const serviceRole = "server-role"
	var saved []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"`+userID+`","identities":[{"provider":"google","identity_data":{"sub":"google-42"}}]}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"`+userID+`","tipo":"ADMIN"}]`)
		case "/storage/v1/object/documentos-inovar/config/google/" + userID + ".json":
			if r.Method == http.MethodGet {
				http.NotFound(w, r)
				return
			}
			saved, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected Supabase request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: serviceRole})
	if err != nil {
		t.Fatal(err)
	}
	google := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer provider-token" {
			t.Errorf("Google bearer token=%q", r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/userinfo" {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"sub":"google-42"}`))}, nil
		}
		if r.URL.Path == "/calendar/v3/calendars/primary/events" && r.URL.Query().Get("maxResults") == "1" {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[]}`))}, nil
		}
		t.Errorf("unexpected Google request %s", r.URL.String())
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	handler := Handler{Supabase: client, HTTP: google, IdentityAPI: "https://accounts.test/userinfo", GoogleAPI: "https://accounts.test/calendar/v3"}
	request := httptest.NewRequest(http.MethodPost, "/api/google-calendar", strings.NewReader(`{"action":"connect","providerToken":"provider-token","providerRefreshToken":"provider-refresh"}`))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || len(saved) == 0 || strings.Contains(string(saved), "provider-token") || strings.Contains(string(saved), "provider-refresh") {
		t.Fatalf("connect status=%d response=%s encryptedStorage=%s", response.Code, response.Body.String(), saved)
	}
}

func TestEventPayloadDefaultsAndInvalidInput(t *testing.T) {
	// Hora vazia vira 09:00; descrição vazia usa o tipo; cliente sem nome vira "Cliente".
	got, err := EventPayload(serviceRow{ID: "os-9", Type: "LIMPEZA", Status: "AGENDADO", ScheduledDate: "2026-11-02", ScheduledTime: ""}, customerRow{WhatsApp: "27999"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary != "Inovar: LIMPEZA — Cliente" || got.Start.DateTime != "2026-11-02T12:00:00Z" || got.End.DateTime != "2026-11-02T14:00:00Z" {
		t.Fatalf("payload=%#v", got)
	}
	// Tipo vazio vira "Atendimento"; hora com segundos é truncada.
	got, err = EventPayload(serviceRow{ID: "os-10", Status: "AGENDADO", ScheduledDate: "2026-11-02T00:00:00Z", ScheduledTime: "14:30:00"}, customerRow{Name: "Ana"})
	if err != nil || got.Summary != "Inovar: Atendimento — Ana" || got.Start.DateTime != "2026-11-02T17:30:00Z" {
		t.Fatalf("payload=%#v err=%v", got, err)
	}
	for _, bad := range []serviceRow{
		{ID: "x", Status: "AGENDADO", ScheduledDate: "02/11/2026", ScheduledTime: "09:00"},
		{ID: "x", Status: "AGENDADO", ScheduledDate: "2026-13-02", ScheduledTime: "09:00"},
		{ID: "x", Status: "AGENDADO", ScheduledDate: "2026-11-02", ScheduledTime: "9h"},
	} {
		if _, err := EventPayload(bad, customerRow{}); err == nil {
			t.Errorf("EventPayload(%#v) must fail", bad)
		}
	}
}

func TestEventIDIsDeterministicAndDistinct(t *testing.T) {
	first, second := EventID("os-1"), EventID("os-1")
	if first != second || len(first) != 46 || !strings.HasPrefix(first, "inovar") {
		t.Fatalf("eventID=%q", first)
	}
	if EventID("os-1") == EventID("os-2") {
		t.Error("different services must have different event IDs")
	}
}

func TestSyncReturnsDisconnectedWithoutTouchingGoogle(t *testing.T) {
	called := false
	google := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	for _, conn := range []*Connection{nil, {Disconnected: true}} {
		result, err := Sync(t.Context(), nil, supabase.Caller{}, conn, google, "", "", time.Now())
		if err != nil || result.Connected || result.Changed != 0 {
			t.Fatalf("result=%#v err=%v", result, err)
		}
	}
	if called {
		t.Error("disconnected sync must not call Google")
	}
}

func TestRefreshAccessTokenReusesValidTokenAndRefreshesExpired(t *testing.T) {
	now := time.Now()
	valid := &Connection{AccessToken: "still-valid", ExpiresAt: now.Add(time.Hour).UnixMilli(), RefreshToken: "r"}
	if token, err := refreshAccessToken(t.Context(), nil, valid, "id", "secret", now, tokenURL); err != nil || token != "still-valid" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	// Sem refresh token e sem credenciais, expirou = pede reconexão.
	expired := &Connection{AccessToken: "old", ExpiresAt: now.Add(-time.Hour).UnixMilli()}
	if _, err := refreshAccessToken(t.Context(), nil, expired, "", "", now, tokenURL); err == nil || !strings.Contains(err.Error(), "Reconecte") {
		t.Errorf("err=%v", err)
	}
	// Com refresh token, o endpoint renova e atualiza a conexão.
	var gotForm string
	google := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		gotForm = string(body)
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("content-type=%q", r.Header.Get("Content-Type"))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"access_token":"new-token","expires_in":3600}`))}, nil
	})
	refreshing := &Connection{AccessToken: "old", ExpiresAt: now.Add(-time.Hour).UnixMilli(), RefreshToken: "refresh-1"}
	token, err := refreshAccessToken(t.Context(), google, refreshing, "client-id", "client-secret", now, "https://oauth.test/token")
	if err != nil || token != "new-token" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if refreshing.AccessToken != "new-token" || refreshing.ExpiresAt != now.Add(time.Hour).UnixMilli() {
		t.Fatalf("connection=%#v", refreshing)
	}
	if !strings.Contains(gotForm, "grant_type=refresh_token") || !strings.Contains(gotForm, "refresh_token=refresh-1") {
		t.Fatalf("form=%q", gotForm)
	}
	// Endpoint de token fora do ar = erro de autorização expirada.
	failing := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":"invalid_grant"}`))}, nil
	})
	stale := &Connection{RefreshToken: "refresh-1"}
	if _, err := refreshAccessToken(t.Context(), failing, stale, "client-id", "client-secret", now, "https://oauth.test/token"); err == nil || !strings.Contains(err.Error(), "expirou ou revogou") {
		t.Errorf("err=%v", err)
	}
}

func TestGoogleCallRejectsUnauthorizedAndSendsBearer(t *testing.T) {
	var gotAuth string
	google := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotAuth = r.Header.Get("Authorization")
		return &http.Response{StatusCode: http.StatusUnauthorized, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	if _, err := googleCall(t.Context(), google, "tok", http.MethodGet, "https://cal.test/events", nil); err == nil || !strings.Contains(err.Error(), "Reconecte a agenda") {
		t.Errorf("err=%v", err)
	}
	if gotAuth != "Bearer tok" {
		t.Errorf("auth=%q", gotAuth)
	}
	ok := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[]}`))}, nil
	})
	response, err := googleCall(t.Context(), ok, "tok", http.MethodGet, "https://cal.test/events", nil)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("response=%v err=%v", response, err)
	}
	body, _ := io.ReadAll(response.Body)
	if string(body) != "" {
		t.Errorf("googleCall must drain the body, got %q", body)
	}
}
