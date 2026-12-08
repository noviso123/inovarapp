package supabase

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	calendarFeedTokenA       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	calendarFeedTokenB       = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	calendarFeedTokenExpired = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	calendarFeedTokenRevoked = "rrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrr"
)

func calendarFeedTestConfig() string {
	return `{
		"calendario_token":"feed-secret",
		"calendario_tokens":[
			{"id":"ct-a","user_id":"user-a","rotulo":"Ana","token":"` + calendarFeedTokenA + `","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false},
			{"id":"ct-b","user_id":"user-b","rotulo":"Beto","token":"` + calendarFeedTokenB + `","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":false},
			{"id":"ct-expired","user_id":"user-a","rotulo":"Antigo","token":"` + calendarFeedTokenExpired + `","criado_em":"2020-01-01T00:00:00Z","expira_em":"2020-06-01T00:00:00Z","revogado":false},
			{"id":"ct-revoked","user_id":"user-a","rotulo":"Vazado","token":"` + calendarFeedTokenRevoked + `","criado_em":"2026-12-01T00:00:00Z","expira_em":"2999-06-01T00:00:00Z","revogado":true,"revogado_em":"2026-12-02T00:00:00Z"}
		]
	}`
}

func TestCalendarFeedStartUsesBrasilia(t *testing.T) {
	cases := []struct {
		name  string
		date  string
		clock string
		want  string
	}{
		{"14:30 BRT is 17:30 UTC", "2026-12-10", "14:30", "2026-12-10T17:30:00Z"},
		{"09:30 BRT is 12:30 UTC", "2026-10-03", "09:30", "2026-10-03T12:30:00Z"},
		{"no time defaults to 09:00 BRT", "2026-12-10", "", "2026-12-10T12:00:00Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := calendarFeedStart(tc.date, tc.clock)
			if !ok {
				t.Fatalf("calendarFeedStart(%q, %q) not ok", tc.date, tc.clock)
			}
			if got.UTC().Format(time.RFC3339) != tc.want {
				t.Fatalf("calendarFeedStart = %s, want %s", got.UTC().Format(time.RFC3339), tc.want)
			}
		})
	}
	if _, ok := calendarFeedStart("10/12/2026", "14:30"); ok {
		t.Fatal("calendarFeedStart accepted a malformed date")
	}
	if _, ok := calendarFeedStart("", "14:30"); ok {
		t.Fatal("calendarFeedStart accepted an empty date")
	}
}

func TestCalendarFeedICSLoadsOnlyAfterTokenValidation(t *testing.T) {
	var serviceQuerySeen bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer service-secret" {
			t.Errorf("request did not use server service role: %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case calendarFeedConfigPath:
			_, _ = io.WriteString(w, calendarFeedTestConfig())
		case "/rest/v1/services":
			serviceQuerySeen = true
			if got := r.URL.Query().Get("status"); got != `in.("AGENDADO","EM_ANDAMENTO")` {
				t.Errorf("status filter = %q", got)
			}
			if got := r.URL.Query().Get("limit"); got != "500" {
				t.Errorf("limit = %q", got)
			}
			if got := r.URL.Query().Get("select"); strings.Contains(got, "valor") || strings.Contains(got, "observacoes") {
				t.Errorf("services select still fetches sensitive fields: %q", got)
			}
			_, _ = io.WriteString(w, `[
{"id":"svc-1","tipo":"LIMPEZA","descricao":"Limpeza; técnica, básica\nsegunda linha","status":"AGENDADO","data_agendamento":"2026-10-03","hora_agendamento":"09:30","valor":210,"cliente_id":"cli-1"},
{"id":"svc-no-date","tipo":"OUTRO","status":"AGENDADO","data_agendamento":"","cliente_id":"cli-404"}
]`)
		case "/rest/v1/customers":
			if got := r.URL.Query().Get("select"); got != "id,nome" {
				t.Errorf("customers select = %q, want only id,nome", got)
			}
			_, _ = io.WriteString(w, `[{"id":"cli-1","nome":"João, Jr.","endereco":"Rua A; 10","bairro":"Centro","cidade":"Vitória","whatsapp":"27999990000"}]`)
		case "/rest/v1/appointments":
			// W-17: sem durações gravadas o feed usa o padrão de 2h.
			_, _ = io.WriteString(w, `[]`)
		default:
			t.Errorf("unexpected Supabase path: %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := testClient(t, server.URL, "public-anon", "service-secret")

	// Invalid, legacy, expired, and revoked tokens are all rejected before
	// any service row is read.
	for name, token := range map[string]string{
		"wrong":   "wrong-secret",
		"legacy":  "feed-secret",
		"expired": calendarFeedTokenExpired,
		"revoked": calendarFeedTokenRevoked,
	} {
		if _, err := client.CalendarFeedICS(context.Background(), token, time.Now()); err != ErrCalendarFeedNotFound {
			t.Fatalf("%s token error = %v", name, err)
		}
	}
	if serviceQuerySeen {
		t.Fatal("service rows were queried before feed token validation")
	}

	generatedAt := time.Date(2026, 10, 3, 13, 0, 0, 0, time.FixedZone("BRT", -3*60*60))
	ics, err := client.CalendarFeedICS(context.Background(), calendarFeedTokenA, generatedAt)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"DTSTAMP:20261003T160000Z",
		"DTSTART:20261003T123000Z",
		"DTEND:20261003T143000Z",
		"SUMMARY:Limpeza\\; técnica\\, básica\\nsegunda linha — João\\, Jr.",
		"DESCRIPTION:Serviço Inovar Refrigeração (AGENDADO).",
	} {
		if !strings.Contains(ics, want) {
			t.Errorf("feed missing %q in:\n%s", want, ics)
		}
	}
	// Minimum necessary fields only: no address, no WhatsApp, no value.
	for _, forbidden := range []string{"Rua A", "Centro", "Vitória", "27999990000", "210", "Valor:", "Contato:"} {
		if strings.Contains(ics, forbidden) {
			t.Errorf("feed leaked %q in:\n%s", forbidden, ics)
		}
	}
	if strings.Contains(ics, "svc-no-date") {
		t.Fatal("service without a scheduled date was included")
	}

	// A different user's token is valid too: subscriptions do not cross.
	if _, err := client.CalendarFeedICS(context.Background(), calendarFeedTokenB, generatedAt); err != nil {
		t.Fatalf("second user token error = %v", err)
	}
}

func TestServeCalendarFeedPreservesMethodAndNotFoundResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, calendarFeedTestConfig())
	}))
	defer server.Close()
	client := testClient(t, server.URL, "public-anon", "service-secret")

	methodRecorder := httptest.NewRecorder()
	client.ServeCalendarFeed(methodRecorder, httptest.NewRequest(http.MethodPost, "/api/calendario-ics", nil))
	if methodRecorder.Code != http.StatusMethodNotAllowed || !strings.Contains(methodRecorder.Body.String(), "Método não permitido") {
		t.Fatalf("method response = %d %s", methodRecorder.Code, methodRecorder.Body.String())
	}

	notFoundRecorder := httptest.NewRecorder()
	client.ServeCalendarFeed(notFoundRecorder, httptest.NewRequest(http.MethodGet, "/api/calendario-ics?token=wrong", nil))
	if notFoundRecorder.Code != http.StatusNotFound || !strings.Contains(notFoundRecorder.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("not-found response = %d %s", notFoundRecorder.Code, notFoundRecorder.Body.String())
	}
	if notFoundRecorder.Header().Get("Cache-Control") != "no-store, max-age=0" {
		t.Fatalf("cache policy = %q", notFoundRecorder.Header().Get("Cache-Control"))
	}

	legacyRecorder := httptest.NewRecorder()
	client.ServeCalendarFeed(legacyRecorder, httptest.NewRequest(http.MethodGet, "/api/calendario-ics?token=feed-secret", nil))
	if legacyRecorder.Code != http.StatusNotFound {
		t.Fatalf("legacy single token response = %d %s", legacyRecorder.Code, legacyRecorder.Body.String())
	}
}

// TestCalendarFeedICSUsesAppointmentDuration trava a W-17: o fim do evento
// usa a duracao_minutos gravada; sem ela vale o padrão de 2h.
func TestCalendarFeedICSUsesAppointmentDuration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case calendarFeedConfigPath:
			_, _ = io.WriteString(w, calendarFeedTestConfig())
		case "/rest/v1/services":
			_, _ = io.WriteString(w, `[
{"id":"svc-1","tipo":"LIMPEZA","descricao":"Limpeza","status":"AGENDADO","data_agendamento":"2026-10-03","hora_agendamento":"09:30","cliente_id":"cli-1"},
{"id":"svc-2","tipo":"LIMPEZA","descricao":"Limpeza","status":"AGENDADO","data_agendamento":"2026-10-03","hora_agendamento":"14:00","cliente_id":"cli-1"}
]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"cli-1","nome":"João"}]`)
		case "/rest/v1/appointments":
			_, _ = io.WriteString(w, `[{"service_id":"svc-1","duracao_minutos":30}]`)
		default:
			t.Errorf("unexpected Supabase path: %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := testClient(t, server.URL, "public-anon", "service-secret")
	generatedAt := time.Date(2026, 10, 3, 13, 0, 0, 0, time.FixedZone("BRT", -3*60*60))
	ics, err := client.CalendarFeedICS(context.Background(), calendarFeedTokenA, generatedAt)
	if err != nil {
		t.Fatal(err)
	}
	// svc-1: 09:30 BRT (12:30 UTC) + 30 min = 13:00 UTC.
	if !strings.Contains(ics, "DTSTART:20261003T123000Z") || !strings.Contains(ics, "DTEND:20261003T130000Z") {
		t.Errorf("svc-1 must end 13:00 UTC (30 min) in:\n%s", ics)
	}
	// svc-2: 14:00 BRT (17:00 UTC) sem duração gravada = +2h = 19:00 UTC.
	if !strings.Contains(ics, "DTSTART:20261003T170000Z") || !strings.Contains(ics, "DTEND:20261003T190000Z") {
		t.Errorf("svc-2 must end 19:00 UTC (default 2h) in:\n%s", ics)
	}
}
