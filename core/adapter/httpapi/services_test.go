package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestServicesHandlerUsesCallerJWTAndPreservesLegacyResourceContract(t *testing.T) {
	var method, rawQuery, prefer string
	var authHeader, apiKey string
	var saved map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case "/rest/v1/services":
			method, rawQuery, prefer = r.Method, r.URL.RawQuery, r.Header.Get("Prefer")
			authHeader, apiKey = r.Header.Get("Authorization"), r.Header.Get("apikey")
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"service-1","tipo":"LIMPEZA"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := ServicesHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/servicos", strings.NewReader(`{"id":"550e8400-e29b-41d4-a716-446655440000","cliente_id":"client-1","tipo":"LIMPEZA","status":"PENDENTE","script":"ignored"}`))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if method != http.MethodPost || prefer != "return=representation" || authHeader != "Bearer user-token" || apiKey != "public-anon" {
		t.Fatalf("request method=%s prefer=%q auth=%q apikey=%q", method, prefer, authHeader, apiKey)
	}
	if saved["id"] != "550e8400-e29b-41d4-a716-446655440000" || saved["cliente_id"] != "client-1" || saved["tipo"] != "LIMPEZA" || saved["script"] != nil {
		t.Fatalf("saved payload=%#v", saved)
	}
	if rawQuery != "" {
		t.Fatalf("insert query=%s", rawQuery)
	}
}

func TestServiceCreateRejectsInvalidStableID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected upstream request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/servicos", strings.NewReader(`{"id":"not-a-uuid","status":"AGENDADO"}`))
	req.Header.Set("Authorization", "Bearer user-token")
	res := httptest.NewRecorder()
	(ServicesHandler{Supabase: accountTestClient(t, server)}).ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestServiceAndAppointmentMutationsFilterFieldsAndUseResourceKeys(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var queued map[string]any
		if serveQueueTestRequest(t, w, r, &queued) {
			// W-09: the appointment PATCH below moves the date, which
			// cancels the pending reminders for the service.
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case "/rest/v1/services", "/rest/v1/appointments":
			if r.Method == http.MethodGet && r.URL.Path == "/rest/v1/appointments" {
				// W-09: conflict check before the mutation.
				_, _ = io.WriteString(w, `[]`)
				return
			}
			calls++
			if r.URL.Path == "/rest/v1/services" && r.URL.Query().Get("id") != "eq.service/1" {
				t.Errorf("service query=%s", r.URL.RawQuery)
			}
			if r.URL.Path == "/rest/v1/appointments" && r.URL.Query().Get("service_id") != "eq.service-1" {
				t.Errorf("appointment query=%s", r.URL.RawQuery)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if _, ok := body["is_admin"]; ok {
				t.Errorf("unapproved field forwarded: %#v", body)
			}
			if r.URL.Path == "/rest/v1/services" && body["status"] != "AGENDADO" {
				t.Errorf("service body=%#v", body)
			}
			if r.URL.Path == "/rest/v1/appointments" && body["hora"] != "10:30" {
				t.Errorf("appointment body=%#v", body)
			}
			_, _ = io.WriteString(w, `[{"ok":true}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := accountTestClient(t, server)
	for _, tc := range []struct {
		h    http.Handler
		body string
	}{
		{ServicesHandler{Supabase: client}, `{"id":"service/1","fields":{"status":"AGENDADO","is_admin":true}}`},
		{AppointmentsHandler{Supabase: client}, `{"service_id":"service-1","fields":{"data":"2027-06-15","hora":"10:30","is_admin":true}}`},
	} {
		req := httptest.NewRequest(http.MethodPatch, "/api/resource", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer user-token")
		res := httptest.NewRecorder()
		tc.h.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
		}
	}
	if calls != 2 {
		t.Fatalf("mutation calls=%d", calls)
	}
}

func TestServiceCancellationForwardsLifecycleColumnsUnderUserJWT(t *testing.T) {
	var forwarded map[string]any
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/rest/v1/services":
			if r.Method != http.MethodPatch || r.URL.Query().Get("id") != "eq.service-1" || r.Header.Get("Authorization") != "Bearer tech-token" {
				t.Errorf("unexpected request: %s %s auth=%q", r.Method, r.URL.String(), r.Header.Get("Authorization"))
			}
			if err := json.NewDecoder(r.Body).Decode(&forwarded); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	req := httptest.NewRequest(http.MethodPatch, "/api/servicos", strings.NewReader(`{"id":"service-1","fields":{"status":"CANCELADO","data_cancelamento":"2026-10-03","motivo_cancelamento":"Cancelado pelo técnico","admin":true}}`))
	req.Header.Set("Authorization", "Bearer tech-token")
	res := httptest.NewRecorder()
	(ServicesHandler{Supabase: accountTestClient(t, server)}).ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if forwarded["status"] != "CANCELADO" || forwarded["data_cancelamento"] != "2026-10-03" || forwarded["motivo_cancelamento"] != "Cancelado pelo técnico" || forwarded["admin"] != nil {
		t.Fatalf("forwarded cancellation=%#v", forwarded)
	}
}

func TestResourceHandlersRejectUnauthenticatedRequestsAndUnknownOnlyFields(t *testing.T) {
	unauthServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/v1/user" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		t.Errorf("unexpected unauthenticated request %s", r.URL.String())
	}))
	unauthHandler := ServicesHandler{Supabase: accountTestClient(t, unauthServer)}
	unauthRequest := httptest.NewRequest(http.MethodGet, "/api/servicos", nil)
	unauthResponse := httptest.NewRecorder()
	unauthHandler.ServeHTTP(unauthResponse, unauthRequest)
	unauthServer.Close()
	if unauthResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d", unauthResponse.Code)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	h := ServicesHandler{Supabase: accountTestClient(t, server)}
	req := httptest.NewRequest(http.MethodPost, "/api/servicos", strings.NewReader(`{"script":"ignored"}`))
	req.Header.Set("Authorization", "Bearer user-token")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("unknown fields status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestCustomerServiceRequestUsesLinkedCustomerAndPendingStatus(t *testing.T) {
	var inserted map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"profile-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"profile-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/customers":
			if r.URL.Query().Get("profile_id") != "eq.profile-1" {
				t.Errorf("customer profile query=%s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":"customer-owned"}]`)
		case "/rest/v1/air_conditioners":
			if r.URL.Query().Get("cliente_id") != "eq.customer-owned" || r.URL.Query().Get("id") != "eq.appliance-owned" {
				t.Errorf("appliance ownership query=%s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":"appliance-owned"}]`)
		case "/rest/v1/services":
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer customer-token" {
				t.Errorf("service insert headers %s %q", r.Method, r.Header.Get("Authorization"))
			}
			if err := json.NewDecoder(r.Body).Decode(&inserted); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"service-new"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	notifier := &recordingTeamNotifier{}
	handler := CustomerServicesHandler{Supabase: accountTestClient(t, server), Notifier: notifier}
	request := httptest.NewRequest(http.MethodPost, "/api/cliente/servicos", strings.NewReader(`{"cliente_id":"attacker-customer","aparelho_id":"appliance-owned","tipo":"LIMPEZA","status":"CONCLUIDO","problema":"Ar sem gelar"}`))
	request.Header.Set("Authorization", "Bearer customer-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if inserted["cliente_id"] != "customer-owned" || inserted["status"] != "PENDENTE" || inserted["tipo"] != "LIMPEZA" || inserted["status"] == "CONCLUIDO" {
		t.Fatalf("inserted request=%#v", inserted)
	}
	if len(notifier.notices) != 1 || notifier.notices[0] != (recordedPushNotice{title: "Novo chamado de cliente", body: "Um cliente solicitou atendimento — confira a Central de Atendimento."}) {
		t.Fatalf("team notices=%+v", notifier.notices)
	}
}

func TestCustomerServiceTypeAndDateValidation(t *testing.T) {
	for _, value := range []string{"LIMPEZA", "INSTALACAO", "MANUTENCAO_PREVENTIVA", "MANUTENCAO_CORRETIVA", "RECARGA_GAS", "AVALIACAO", "OUTRO"} {
		if !validCustomerServiceType(value) {
			t.Errorf("valid service type %q rejected", value)
		}
	}
	for _, value := range []string{"Limpeza de Ar", "HIGIENIZACAO", "", "CONCLUIDO"} {
		if validCustomerServiceType(value) {
			t.Errorf("invalid service type %q accepted", value)
		}
	}
	for _, value := range []string{"2026-10-03", "2024-02-29"} {
		if !validCustomerServiceDate(value) {
			t.Errorf("valid date %q rejected", value)
		}
	}
	for _, value := range []string{"2026-02-30", "03/10/2026", "2026-10-03T00:00:00Z"} {
		if validCustomerServiceDate(value) {
			t.Errorf("invalid date %q accepted", value)
		}
	}
}

func TestCustomerServiceRequestRejectsApplianceOwnedBySomeoneElse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"profile-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"profile-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-owned"}]`)
		case "/rest/v1/air_conditioners":
			_, _ = io.WriteString(w, " [ ]\n")
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := CustomerServicesHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/cliente/servicos", strings.NewReader(`{"aparelho_id":"other-appliance","tipo":"LIMPEZA"}`))
	request.Header.Set("Authorization", "Bearer customer-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "não pertence") {
		t.Fatalf("response=%d %s", response.Code, response.Body.String())
	}
}

func TestCustomersCannotUseTeamServiceOrAppointmentMutations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"customer-profile"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"customer-profile","tipo":"CLIENTE"}]`)
		default:
			t.Errorf("mutation unexpectedly reached Supabase: %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := accountTestClient(t, server)
	for _, test := range []struct {
		handler      http.Handler
		method, body string
	}{
		{ServicesHandler{Supabase: client}, http.MethodPatch, `{"id":"service-1","fields":{"status":"CONCLUIDO"}}`},
		{AppointmentsHandler{Supabase: client}, http.MethodPost, `{"service_id":"service-1","cliente_id":"customer-1","data":"2026-10-05"}`},
	} {
		request := httptest.NewRequest(test.method, "/api/resource", strings.NewReader(test.body))
		request.Header.Set("Authorization", "Bearer customer-token")
		response := httptest.NewRecorder()
		test.handler.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s role restriction response=%d %s", test.method, response.Code, response.Body.String())
		}
	}
}

func TestTeamCanCreateAppointmentWithLegacyFields(t *testing.T) {
	var inserted map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/rest/v1/appointments":
			if r.Method == http.MethodGet {
				// W-09: conflict check finds no other appointment.
				_, _ = io.WriteString(w, `[]`)
				return
			}
			if r.Method != http.MethodPost || r.Header.Get("Prefer") != "return=representation" {
				t.Errorf("request=%s prefer=%q", r.Method, r.Header.Get("Prefer"))
			}
			if err := json.NewDecoder(r.Body).Decode(&inserted); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"appointment-1"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := AppointmentsHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/agendamentos", strings.NewReader(`{"service_id":"service-1","cliente_id":"customer-1","data":"2027-06-15","hora":"09:30","status":"AGENDADO","observacoes":"Retorno"}`))
	request.Header.Set("Authorization", "Bearer team-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("response=%d %s", response.Code, response.Body.String())
	}
	if inserted["service_id"] != "service-1" || inserted["cliente_id"] != "customer-1" || inserted["data"] != "2027-06-15" || inserted["hora"] != "09:30" || inserted["status"] != "AGENDADO" || inserted["observacoes"] != "Retorno" {
		t.Fatalf("appointment payload=%#v", inserted)
	}
}

func appointmentConflictServer(t *testing.T, inserted *bool, cancelled *bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var queued map[string]any
		if serveQueueTestRequest(t, w, r, &queued) {
			*cancelled = true
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/rest/v1/appointments":
			switch r.Method {
			case http.MethodGet:
				// W-09/W-17: the 2027-06-15 10:00 slot is taken by another
				// service (10:00-12:00 with the 2h default duration).
				if r.URL.Query().Get("data") == "eq.2027-06-15" {
					_, _ = io.WriteString(w, `[{"service_id":"service-9","hora":"10:00"}]`)
					return
				}
				_, _ = io.WriteString(w, `[]`)
			case http.MethodPost:
				*inserted = true
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"service_id":"service-1"}`)
			case http.MethodPatch:
				if r.URL.Query().Get("service_id") != "eq.service-1" {
					t.Errorf("appointment patch query=%s", r.URL.RawQuery)
				}
				w.WriteHeader(http.StatusNoContent)
			case http.MethodDelete:
				if r.URL.Query().Get("service_id") != "eq.service-1" {
					t.Errorf("appointment delete query=%s", r.URL.RawQuery)
				}
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected appointment method %s", r.Method)
				http.NotFound(w, r)
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
}

func TestAppointmentCreateRejectsConflictingSlotAndInvalidFields(t *testing.T) {
	inserted, cancelled := false, false
	server := appointmentConflictServer(t, &inserted, &cancelled)
	defer server.Close()
	handler := AppointmentsHandler{Supabase: accountTestClient(t, server)}
	call := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/agendamentos", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer user-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	if res := call(`{"service_id":"service-1","cliente_id":"customer-1","data":"2027-06-15","hora":"10:00","status":"AGENDADO"}`); res.Code != http.StatusConflict {
		t.Fatalf("conflicting slot: status=%d body=%s, want 409", res.Code, res.Body.String())
	}
	if inserted {
		t.Fatal("conflicting appointment was inserted")
	}
	// W-17: 11:30 overlaps the 10:00-12:00 appointment; 12:00 does not.
	if res := call(`{"service_id":"service-1","cliente_id":"customer-1","data":"2027-06-15","hora":"11:30","status":"AGENDADO"}`); res.Code != http.StatusConflict {
		t.Fatalf("overlapping slot: status=%d body=%s, want 409", res.Code, res.Body.String())
	}
	if inserted {
		t.Fatal("overlapping appointment was inserted")
	}
	for _, tc := range []struct {
		name, body string
	}{
		{"bad date", `{"service_id":"service-1","data":"15/06/2027","hora":"10:00"}`},
		{"impossible date", `{"service_id":"service-1","data":"2027-02-30","hora":"10:00"}`},
		{"past date", `{"service_id":"service-1","data":"2020-01-01","hora":"10:00"}`},
		{"bad hour", `{"service_id":"service-1","data":"2027-06-15","hora":"25:00"}`},
		{"bad status", `{"service_id":"service-1","data":"2027-06-15","hora":"10:00","status":"INVALIDO"}`},
		{"missing hour", `{"service_id":"service-1","data":"2027-06-15"}`},
	} {
		if res := call(tc.body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s, want 400", tc.name, res.Code, res.Body.String())
		}
	}
	if inserted || cancelled {
		t.Fatal("invalid appointments must not reach Supabase or the queue")
	}
	if res := call(`{"service_id":"service-1","cliente_id":"customer-1","data":"2027-06-16","hora":"10:00","status":"AGENDADO"}`); res.Code != http.StatusCreated {
		t.Fatalf("free slot: status=%d body=%s, want 201", res.Code, res.Body.String())
	}
	if !inserted {
		t.Fatal("free slot was not inserted")
	}
}

func TestAppointmentPatchAndDeleteCancelPendingQueue(t *testing.T) {
	inserted, cancelled := false, false
	server := appointmentConflictServer(t, &inserted, &cancelled)
	defer server.Close()
	handler := AppointmentsHandler{Supabase: accountTestClient(t, server)}
	patch := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPatch, "/api/agendamentos", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer user-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	// Moving to a taken slot is refused and cancels nothing.
	if res := patch(`{"service_id":"service-1","fields":{"data":"2027-06-15","hora":"10:00"}}`); res.Code != http.StatusConflict {
		t.Fatalf("conflicting move: status=%d body=%s, want 409", res.Code, res.Body.String())
	}
	if cancelled {
		t.Fatal("refused move must not cancel the queue")
	}
	// Moving to a free slot cancels the pending reminders for the service.
	if res := patch(`{"service_id":"service-1","fields":{"data":"2027-06-16","hora":"11:00"}}`); res.Code != http.StatusNoContent {
		t.Fatalf("free move: status=%d body=%s, want 204", res.Code, res.Body.String())
	}
	if !cancelled {
		t.Fatal("reschedule must cancel pending queue messages for the service")
	}
	// Deleting the appointment cancels them too.
	cancelled = false
	request := httptest.NewRequest(http.MethodDelete, "/api/agendamentos", strings.NewReader(`{"service_id":"service-1"}`))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete: status=%d body=%s, want 204", response.Code, response.Body.String())
	}
	if !cancelled {
		t.Fatal("delete must cancel pending queue messages for the service")
	}
}

func customerCancelServer(t *testing.T, owned bool, patched *map[string]any, cancelled *bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var queued map[string]any
		if serveQueueTestRequest(t, w, r, &queued) {
			*cancelled = true
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"profile-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"profile-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-owned"}]`)
		case "/rest/v1/services":
			if r.Method == http.MethodGet {
				if r.URL.Query().Get("cliente_id") != "eq.customer-owned" || r.URL.Query().Get("id") != "eq.service-1" {
					t.Errorf("ownership check query=%s", r.URL.RawQuery)
				}
				if owned {
					_, _ = io.WriteString(w, `[{"id":"service-1","status":"AGENDADO"}]`)
				} else {
					_, _ = io.WriteString(w, `[]`)
				}
				return
			}
			if r.Method == http.MethodPatch {
				if err := json.NewDecoder(r.Body).Decode(patched); err != nil {
					t.Fatal(err)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			t.Errorf("unexpected services method %s", r.Method)
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
}

func TestCustomerCanCancelOwnService(t *testing.T) {
	patched := map[string]any{}
	cancelled := false
	server := customerCancelServer(t, true, &patched, &cancelled)
	defer server.Close()
	notifier := &recordingTeamNotifier{}
	handler := CustomerServicesHandler{Supabase: accountTestClient(t, server), Notifier: notifier}
	request := httptest.NewRequest(http.MethodPatch, "/api/cliente/servicos", strings.NewReader(`{"id":"service-1","fields":{"status":"CANCELADO","motivo_cancelamento":"Não vou estar em casa"}}`))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s, want 200", response.Code, response.Body.String())
	}
	if patched["status"] != "CANCELADO" || patched["motivo_cancelamento"] != "Não vou estar em casa" || patched["data_cancelamento"] == nil {
		t.Fatalf("cancel patch=%#v", patched)
	}
	if !cancelled {
		t.Fatal("cancelling must cancel pending queue messages for the service")
	}
	if len(notifier.notices) != 1 || notifier.notices[0].title != "Atendimento cancelado pelo cliente" {
		t.Fatalf("team notices=%+v", notifier.notices)
	}
}

func TestCustomerCannotCancelOthersServiceOrOtherStatuses(t *testing.T) {
	patched := map[string]any{}
	cancelled := false
	server := customerCancelServer(t, false, &patched, &cancelled)
	defer server.Close()
	handler := CustomerServicesHandler{Supabase: accountTestClient(t, server), Notifier: &recordingTeamNotifier{}}
	call := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPatch, "/api/cliente/servicos", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer user-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	if res := call(`{"id":"service-1","fields":{"status":"CANCELADO"}}`); res.Code != http.StatusNotFound {
		t.Fatalf("foreign service: status=%d body=%s, want 404", res.Code, res.Body.String())
	}
	if res := call(`{"id":"service-1","fields":{"status":"CONCLUIDO"}}`); res.Code != http.StatusBadRequest {
		t.Fatalf("non-cancel status: status=%d body=%s, want 400", res.Code, res.Body.String())
	}
	if len(patched) != 0 || cancelled {
		t.Fatal("rejected cancellations must not touch the service or the queue")
	}
}

// TestServicesHandlerGetFiltersByCustomerForClientRole trava a D-03: o GET
// de serviços de um CLIENTE vai ao Supabase já filtrado por cliente_id.
func TestServicesHandlerGetFiltersByCustomerForClientRole(t *testing.T) {
	var servicesQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"cust-1"}]`)
		case "/rest/v1/services":
			servicesQuery = r.URL.Query()
			_, _ = io.WriteString(w, `[{"id":"s1","cliente_id":"cust-1"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	request := httptest.NewRequest(http.MethodGet, "/api/servicos", nil)
	request.Header.Set("Authorization", "Bearer <redacted>")
	response := httptest.NewRecorder()
	(ServicesHandler{Supabase: accountTestClient(t, server)}).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if got := servicesQuery.Get("cliente_id"); got != "eq.cust-1" {
		t.Fatalf("services cliente_id=%q, want eq.cust-1 (query=%s)", got, servicesQuery.Encode())
	}
	if got := servicesQuery.Get("limit"); got != "500" || servicesQuery.Get("offset") != "0" {
		t.Fatalf("services pagination limit=%q offset=%q, want 500/0", got, servicesQuery.Get("offset"))
	}
	if !strings.Contains(response.Body.String(), `"id":"s1"`) {
		t.Fatalf("body=%s", response.Body.String())
	}
}

// TestAppointmentsHandlerGetFiltersByClientServices trava a D-03: o GET de
// agendamentos de um CLIENTE só traz os agendamentos dos próprios serviços.
func TestAppointmentsHandlerGetFiltersByClientServices(t *testing.T) {
	var appointmentsQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"cust-1"}]`)
		case "/rest/v1/services":
			_, _ = io.WriteString(w, `[{"id":"svc-1"},{"id":"svc-2"}]`)
		case "/rest/v1/appointments":
			appointmentsQuery = r.URL.Query()
			_, _ = io.WriteString(w, `[{"id":"a1","service_id":"svc-1"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	request := httptest.NewRequest(http.MethodGet, "/api/agendamentos", nil)
	request.Header.Set("Authorization", "Bearer <redacted>")
	response := httptest.NewRecorder()
	(AppointmentsHandler{Supabase: accountTestClient(t, server)}).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if got := appointmentsQuery.Get("service_id"); got != "in.(svc-1,svc-2)" {
		t.Fatalf("appointments service_id=%q, want in.(svc-1,svc-2)", got)
	}
	if !strings.Contains(response.Body.String(), `"id":"a1"`) {
		t.Fatalf("body=%s", response.Body.String())
	}
}

// TestServicesHandlerGetPagesResultsForTeam trava a D-10: o GET da equipe
// percorre as páginas (500 por vez) em vez de truncar no teto do PostgREST.
func TestServicesHandlerGetPagesResultsForTeam(t *testing.T) {
	pages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"TECNICO"}]`)
		case "/rest/v1/services":
			pages++
			if r.URL.Query().Get("offset") == "500" {
				_, _ = io.WriteString(w, `[]`)
				return
			}
			rows := make([]string, 500)
			for i := range rows {
				rows[i] = `{"id":"s` + strings.Repeat("0", 3) + `"}`
			}
			_, _ = io.WriteString(w, "["+strings.Join(rows, ",")+"]")
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	request := httptest.NewRequest(http.MethodGet, "/api/servicos", nil)
	request.Header.Set("Authorization", "Bearer <redacted>")
	response := httptest.NewRecorder()
	(ServicesHandler{Supabase: accountTestClient(t, server)}).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &rows); err != nil || len(rows) != 500 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	if pages != 2 {
		t.Fatalf("pages=%d, want 2 (500 + fim)", pages)
	}
}

// TestAppointmentDurationValidation trava a W-17: a duração é aceita só
// entre 15 e 480 minutos, como número ou string numérica.
func TestAppointmentDurationValidation(t *testing.T) {
	inserted, cancelled := false, false
	server := appointmentConflictServer(t, &inserted, &cancelled)
	defer server.Close()
	handler := AppointmentsHandler{Supabase: accountTestClient(t, server)}
	call := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/agendamentos", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer <redacted>")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	for _, tc := range []struct {
		name, body string
	}{
		{"too short", `{"service_id":"service-1","data":"2027-06-16","hora":"10:00","duracao_minutos":10}`},
		{"too long", `{"service_id":"service-1","data":"2027-06-16","hora":"10:00","duracao_minutos":481}`},
		{"not a number", `{"service_id":"service-1","data":"2027-06-16","hora":"10:00","duracao_minutos":"abc"}`},
	} {
		if res := call(tc.body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s, want 400", tc.name, res.Code, res.Body.String())
		}
	}
	if inserted {
		t.Fatal("invalid durations must not reach Supabase")
	}
	// Limites aceitos, em slot livre.
	if res := call(`{"service_id":"service-1","data":"2027-06-16","hora":"10:00","duracao_minutos":15}`); res.Code != http.StatusCreated {
		t.Fatalf("15 min: status=%d body=%s, want 201", res.Code, res.Body.String())
	}
	if res := call(`{"service_id":"service-1","data":"2027-06-16","hora":"13:00","duracao_minutos":"480"}`); res.Code != http.StatusCreated {
		t.Fatalf("480 min as string: status=%d body=%s, want 201", res.Code, res.Body.String())
	}
}

// TestAppointmentConflictUsesStoredDuration trava a W-17: o conflito usa a
// duração gravada de cada agendamento, não o padrão de 2h para todos.
func TestAppointmentConflictUsesStoredDuration(t *testing.T) {
	var selectSeen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/rest/v1/appointments":
			if r.Method == http.MethodGet {
				selectSeen = r.URL.Query().Get("select")
				// Agendamento existente: 10:00 com 30 min (10:00–10:30).
				_, _ = io.WriteString(w, `[{"service_id":"service-9","hora":"10:00","duracao_minutos":30}]`)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"service_id":"service-1"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := AppointmentsHandler{Supabase: accountTestClient(t, server)}
	call := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/agendamentos", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer <redacted>")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	// 10:15 colide com 10:00–10:30; 10:45 (60 min) já não colide.
	if res := call(`{"service_id":"service-1","data":"2027-06-15","hora":"10:15","status":"AGENDADO"}`); res.Code != http.StatusConflict {
		t.Fatalf("10:15 vs 30-min: status=%d body=%s, want 409", res.Code, res.Body.String())
	}
	if res := call(`{"service_id":"service-1","data":"2027-06-15","hora":"10:45","status":"AGENDADO"}`); res.Code != http.StatusCreated {
		t.Fatalf("10:45 vs 30-min: status=%d body=%s, want 201", res.Code, res.Body.String())
	}
	// Um agendamento novo curto (30 min) às 10:15 também colide.
	if res := call(`{"service_id":"service-1","data":"2027-06-15","hora":"10:15","status":"AGENDADO","duracao_minutos":30}`); res.Code != http.StatusConflict {
		t.Fatalf("short new vs 30-min: status=%d body=%s, want 409", res.Code, res.Body.String())
	}
	if !strings.Contains(selectSeen, "duracao_minutos") {
		t.Fatalf("conflict select=%q, want duracao_minutos", selectSeen)
	}
}
