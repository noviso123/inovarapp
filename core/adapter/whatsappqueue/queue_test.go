package whatsappqueue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/whatsapp"
)

func TestProcessDueWaitsForConnectionWithoutClaimingMessages(t *testing.T) {
	claimed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"disconnected","connected":false}`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			claimed = true
			t.Error("worker claimed messages while WhatsApp was disconnected")
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			t.Error("worker sent a message while WhatsApp was disconnected")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	db := testQueueClient(t, server)
	result, err := ProcessDue(context.Background(), db, whatsapp.Sender{HTTPClient: server.Client()}, whatsapp.Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !result.WaitingForConnection || result.Claimed != 0 || result.Sent != 0 || claimed {
		t.Fatalf("disconnected result=%+v claimed=%t", result, claimed)
	}
}

func TestProcessDueRecordsProviderAcceptedMessageAsSent(t *testing.T) {
	var finish map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"connected","connected":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(`[{"id":"00000000-0000-4000-8000-000000000001","idempotency_key":"welcome:customer-1","event_type":"boas_vindas_autocadastro","recipient_phone":"5527999991234","message_text":"Olá, João!","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["to"] != "5527999991234@s.whatsapp.net" || body["text"] != "Olá, João!" {
				t.Errorf("provider payload=%#v", body)
			}
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/finish_whatsapp_message_attempt":
			if err := json.NewDecoder(r.Body).Decode(&finish); err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(`"enviado"`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	db := testQueueClient(t, server)
	result, err := ProcessDue(context.Background(), db, whatsapp.Sender{HTTPClient: server.Client()}, whatsapp.Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Claimed != 1 || result.Sent != 1 || result.Retried != 0 {
		t.Fatalf("unexpected processing result: %+v", result)
	}
	if finish["p_attempt_status"] != "enviado" || finish["p_attempt_number"] != float64(1) || finish["p_message_id"] != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("finish RPC payload=%#v", finish)
	}
}

func TestProcessDueSchedulesRetryAfterProviderFailure(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	var finish map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/validate_whatsapp_reminder":
			_, _ = w.Write([]byte(`true`))
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"connected","connected":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(`[{"id":"00000000-0000-4000-8000-000000000002","idempotency_key":"reminder:customer-1","event_type":"lembrete_manutencao_recorrente","recipient_phone":"5527999991234","message_text":"Agende sua manutenção","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":2,"created_at":"2026-10-07T12:00:00Z"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			http.Error(w, "temporary provider failure", http.StatusServiceUnavailable)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/finish_whatsapp_message_attempt":
			if err := json.NewDecoder(r.Body).Decode(&finish); err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(`"pendente"`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	db := testQueueClient(t, server)
	result, err := ProcessDue(context.Background(), db, whatsapp.Sender{HTTPClient: server.Client()}, whatsapp.Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Claimed != 1 || result.Retried != 1 || result.Sent != 0 {
		t.Fatalf("unexpected processing result: %+v", result)
	}
	if finish["p_attempt_status"] != "falha" || finish["p_retry_at"] != now.Add(2*time.Minute).Format(time.RFC3339) {
		t.Fatalf("finish RPC payload=%#v, expected second retry at %s", finish, now.Add(2*time.Minute).Format(time.RFC3339))
	}
	if strings.Contains(finish["p_error_message"].(string), "temporary provider failure") {
		t.Fatal("provider response body should not be persisted into queue errors")
	}
}

func testQueueClient(t *testing.T, server *httptest.Server) *supabase.Client {
	t.Helper()
	client, err := supabase.New(supabase.Config{
		URL: server.URL, AnonKey: "test-anon-key", ServiceRoleKey: "test-service-role", HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// fakeDirectSender is a BatchSender stand-in for the serverless whatsmeow
// sender: it records the connect/send/disconnect lifecycle without any
// WhatsApp socket.
type fakeDirectSender struct {
	connects, disconnects, sends int
	connectErr                   error
}

func (f *fakeDirectSender) Connect(context.Context) error {
	f.connects++
	return f.connectErr
}

func (f *fakeDirectSender) Disconnect() { f.disconnects++ }

func (f *fakeDirectSender) SendText(context.Context, whatsapp.Config, string, string) error {
	f.sends++
	return nil
}

func (f *fakeDirectSender) SendDocumentWithResult(context.Context, whatsapp.Config, string, string, string, string) (whatsapp.DocumentDelivery, error) {
	f.sends++
	return whatsapp.DocumentDelivery{Attached: true}, nil
}

func TestProcessDueDirectSenderConnectsOncePerBatch(t *testing.T) {
	claimed := `[{"id":"00000000-0000-4000-8000-000000000001","idempotency_key":"a:1","event_type":"mensagem_equipe","recipient_phone":"5527999991234","message_text":"um","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z"},{"id":"00000000-0000-4000-8000-000000000002","idempotency_key":"a:2","event_type":"mensagem_equipe","recipient_phone":"5527999991234","message_text":"dois","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z"}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(claimed))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/finish_whatsapp_message_attempt":
			_, _ = w.Write([]byte(`"enviado"`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	sender := &fakeDirectSender{}
	result, err := ProcessDue(context.Background(), testQueueClient(t, server), sender, whatsapp.Config{}, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatal(err)
	}
	if result.Claimed != 2 || result.Sent != 2 || result.WaitingForConnection {
		t.Fatalf("direct result=%+v", result)
	}
	if sender.connects != 1 || sender.sends != 2 || sender.disconnects != 1 {
		t.Fatalf("lifecycle connects=%d sends=%d disconnects=%d, want 1/2/1", sender.connects, sender.sends, sender.disconnects)
	}
}

func TestProcessDueDirectSenderDoesNotConnectForEmptyQueue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	sender := &fakeDirectSender{}
	result, err := ProcessDue(context.Background(), testQueueClient(t, server), sender, whatsapp.Config{}, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatal(err)
	}
	if result.Claimed != 0 || result.WaitingForConnection {
		t.Fatalf("empty result=%+v", result)
	}
	if sender.connects != 0 || sender.disconnects != 0 {
		t.Fatalf("empty queue connected: connects=%d disconnects=%d", sender.connects, sender.disconnects)
	}
}

func TestProcessDueDirectSenderConnectFailureWaitsWithoutSending(t *testing.T) {
	claimed := `[{"id":"00000000-0000-4000-8000-000000000001","idempotency_key":"a:1","event_type":"mensagem_equipe","recipient_phone":"5527999991234","message_text":"um","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z"}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(claimed))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	sender := &fakeDirectSender{connectErr: errors.New("connect timeout")}
	result, err := ProcessDue(context.Background(), testQueueClient(t, server), sender, whatsapp.Config{}, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatal(err)
	}
	if !result.WaitingForConnection || result.Claimed != 1 || result.Sent != 0 {
		t.Fatalf("failed-connect result=%+v", result)
	}
	if sender.sends != 0 || sender.disconnects != 0 {
		t.Fatalf("failed connect sent/disconnected: sends=%d disconnects=%d", sender.sends, sender.disconnects)
	}
}

func TestEnqueueDefaultsExpiresAt24h(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == tablePath {
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusCreated)
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		http.NotFound(w, r)
	}))
	defer server.Close()

	before := time.Now().UTC()
	if err := Enqueue(context.Background(), testQueueClient(t, server), EnqueueInput{
		IdempotencyKey: "manual:test-1", EventType: "mensagem_equipe",
		RecipientPhone: "27999991234", MessageText: "olá",
	}); err != nil {
		t.Fatal(err)
	}
	expiresRaw, ok := payload["expires_at"].(string)
	if !ok || expiresRaw == "" {
		t.Fatalf("expires_at was not defaulted: %#v", payload["expires_at"])
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresRaw)
	if err != nil {
		t.Fatal(err)
	}
	if expires.Before(before.Add(23*time.Hour)) || expires.After(before.Add(25*time.Hour)) {
		t.Fatalf("expires_at=%s, want ~24h from now", expiresRaw)
	}
}

func TestProcessDueExpiresAfterMaxAttempts(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	var finish map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"connected","connected":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(`[{"id":"00000000-0000-4000-8000-000000000003","idempotency_key":"manual:test-2","event_type":"mensagem_equipe","recipient_phone":"5527999991234","message_text":"olá","scheduled_at":"2026-10-07T11:00:00Z","next_attempt_at":"2026-10-07T11:00:00Z","expires_at":"2026-10-08T11:00:00Z","status":"processando","attempt_count":8,"created_at":"2026-10-07T11:00:00Z"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			http.Error(w, "temporary provider failure", http.StatusServiceUnavailable)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/finish_whatsapp_message_attempt":
			if err := json.NewDecoder(r.Body).Decode(&finish); err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(`"expirado"`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := ProcessDue(context.Background(), testQueueClient(t, server), whatsapp.Sender{HTTPClient: server.Client()}, whatsapp.Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Expired != 1 || result.Retried != 0 || result.Sent != 0 {
		t.Fatalf("max-attempts result=%+v", result)
	}
	if finish["p_retry_at"] != nil {
		t.Fatalf("max-attempts failure must not schedule a retry: %#v", finish["p_retry_at"])
	}
}

func TestProcessDueRecordsAttemptForInvalidReminder(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	var finish map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"connected","connected":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(`[{"id":"00000000-0000-4000-8000-000000000004","idempotency_key":"agenda-vespera:service-1:2026-10-07:09:00","event_type":"lembrete_agendamento_vespera","recipient_phone":"5527999991234","message_text":"Amanhã","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/validate_whatsapp_reminder":
			_, _ = w.Write([]byte(`false`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/finish_whatsapp_message_attempt":
			if err := json.NewDecoder(r.Body).Decode(&finish); err != nil {
				t.Fatal(err)
			}
			// The validate RPC already finalized the row in production,
			// so finish reports it as stale instead of recording.
			_, _ = w.Write([]byte(`"stale"`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			t.Error("invalid reminder must not be sent")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := ProcessDue(context.Background(), testQueueClient(t, server), whatsapp.Sender{HTTPClient: server.Client()}, whatsapp.Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Skipped != 1 || result.Sent != 0 {
		t.Fatalf("invalid-reminder result=%+v", result)
	}
	if finish["p_attempt_status"] != "falha" || finish["p_message_id"] != "00000000-0000-4000-8000-000000000004" {
		t.Fatalf("invalid reminder did not record an attempt: %#v", finish)
	}
}

func TestProcessDueExpiresLegacyMessageWithoutExpiresAt(t *testing.T) {
	now := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	expired := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == tablePath:
			// expireDue (no rows match) and the derived-expiry patch.
			if r.URL.Query().Get("id") != "" {
				expired = true
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"connected","connected":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			_, _ = w.Write([]byte(`[{"id":"00000000-0000-4000-8000-000000000005","idempotency_key":"retorno:service-1:2026-10-07:09:00","event_type":"retorno_agendado","recipient_phone":"5527999991234","message_text":"Retorno","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z","metadata":{"data_agendamento":"2026-10-07","hora_agendamento":"09:00"}}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			t.Error("stale legacy message must not be sent days after the appointment")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := ProcessDue(context.Background(), testQueueClient(t, server), whatsapp.Sender{HTTPClient: server.Client()}, whatsapp.Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Expired != 1 || result.Sent != 0 || !expired {
		t.Fatalf("legacy-expiry result=%+v expired-patch=%v", result, expired)
	}
}

func TestQueueLivenessFlagsOldPendingMessages(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	messages := []Message{
		{Status: "pendente", ScheduledAt: now.Add(-45 * time.Minute)},
		{Status: "pendente", ScheduledAt: now.Add(-10 * time.Minute)},
		{Status: "pendente", ScheduledAt: now.Add(30 * time.Minute)},
		{Status: "processando", ScheduledAt: now.Add(-90 * time.Minute)},
		{Status: "enviado", ScheduledAt: now.Add(-120 * time.Minute)},
	}
	liveness := QueueLiveness(messages, now)
	if liveness["pendenteMaisAntigoMinutos"] != 45 || liveness["pendentesAntigos"] != 1 || liveness["travada"] != true {
		t.Fatalf("liveness=%#v", liveness)
	}
	if fresh := QueueLiveness([]Message{{Status: "pendente", ScheduledAt: now.Add(-5 * time.Minute)}}, now); fresh["travada"] != false || fresh["pendenteMaisAntigoMinutos"] != 5 {
		t.Fatalf("fresh liveness=%#v", fresh)
	}
	if empty := QueueLiveness(nil, now); empty["travada"] != false || empty["pendenteMaisAntigoMinutos"] != 0 {
		t.Fatalf("empty liveness=%#v", empty)
	}
}
