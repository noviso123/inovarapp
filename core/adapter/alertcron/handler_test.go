package alertcron

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	mailadapter "inovarapp/core/adapter/email"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/webpush"
	"inovarapp/core/adapter/whatsapp"
)

// P1-4: com o OAuth conectado, o cron não lê nem usa a senha de app legada.
func TestMailConfigIgnoresLegacyAppPasswordWhenGoogleConnected(t *testing.T) {
	handler := Handler{EmailDefaults: mailadapter.Config{Username: "env@example.com", Password: "env-secret", GoogleClientID: "client-id", GoogleClientSecret: "client-secret"}}
	config := map[string]json.RawMessage{
		"email_gmail_user":           json.RawMessage(`"inovar@example.com"`),
		"email_gmail_pass":           json.RawMessage(`"stored-secret"`),
		"email_google_account":       json.RawMessage(`"google@example.com"`),
		"email_google_refresh_token": json.RawMessage(`"refresh-token"`),
	}
	mailConfig := handler.mailConfig(config)
	if mailConfig.Password != "" {
		t.Fatalf("legacy app password reached the cron sender after Google OAuth: %#v", mailConfig)
	}
	if mailConfig.GoogleRefreshToken != "refresh-token" || mailConfig.Username != "google@example.com" {
		t.Fatalf("OAuth config not loaded: %#v", mailConfig)
	}
}

// P1-4: antes da migração, o cron continua enviando por SMTP com a senha de
// app legada armazenada.
func TestMailConfigKeepsLegacyAppPasswordBeforeGoogleMigration(t *testing.T) {
	handler := Handler{EmailDefaults: mailadapter.Config{Username: "env@example.com", Password: "env-secret"}}
	config := map[string]json.RawMessage{
		"email_gmail_user": json.RawMessage(`"inovar@example.com"`),
		"email_gmail_pass": json.RawMessage(`"stored-secret"`),
	}
	mailConfig := handler.mailConfig(config)
	if mailConfig.Password != "stored-secret" || mailConfig.Username != "inovar@example.com" {
		t.Fatalf("legacy SMTP config changed before migration: %#v", mailConfig)
	}
}

func TestReadAllRowsReadsBeyondFirstPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if r.URL.Query().Get("limit") != "500" || r.URL.Query().Get("order") != "data.desc,id.asc" {
			t.Errorf("missing stable pagination: %s", r.URL.RawQuery)
		}
		rows := make([]map[string]any, 0)
		for i := offset; i < offset+500 && i < 1201; i++ {
			rows = append(rows, map[string]any{"id": fmt.Sprint(i)})
		}
		_ = json.NewEncoder(w).Encode(rows)
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role"})
	if err != nil {
		t.Fatal(err)
	}
	h := Handler{Supabase: client}
	var rows []map[string]any
	if err := h.readAllRows(context.Background(), "/rest/v1/service_history?order=data.desc&limit=2000", &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1201 || rows[1200]["id"] != "1200" {
		t.Fatalf("incomplete rows: %d", len(rows))
	}
}

type mailFunc func(context.Context, mailadapter.Config, mailadapter.Message) (string, error)

func (f mailFunc) Send(ctx context.Context, c mailadapter.Config, m mailadapter.Message) (string, error) {
	return f(ctx, c, m)
}

type whatsappFunc func(context.Context, whatsapp.Config, string, string) error

func (f whatsappFunc) SendText(ctx context.Context, c whatsapp.Config, phone, text string) error {
	return f(ctx, c, phone, text)
}

type pushFunc func(context.Context, webpush.Subscription, webpush.Payload) error

func (f pushFunc) Send(ctx context.Context, s webpush.Subscription, p webpush.Payload) error {
	return f(ctx, s, p)
}

func TestDailyAlertsPreserveReminderMessagesAndPersistThrottleLog(t *testing.T) {
	var mu sync.Mutex
	config := map[string]any{"lembrete_intervalo_dias": 7, "mensagensWhats": map[string]string{"lembrete_ciclo_vencido": "Oi {{cliente}} — {{meses}} meses", "lembrete_vespera": "Amanhã {{data}}"}}
	var queuedWhats []string
	queuedKeys := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/v1/whatsapp_message_queue", "/rest/v1/rpc/schedule_maintenance_whatsapp", "/rest/v1/rpc/schedule_appointment_whatsapp":
			if r.Method == http.MethodGet {
				// W-12: liveness check — no pending message here.
				_, _ = io.WriteString(w, `[]`)
				return
			}
			if r.Method == http.MethodPatch {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			var message map[string]any
			if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
				t.Error(err)
			}
			if payload, ok := message["p_payload"].(map[string]any); ok {
				message = payload
			}
			if key := fmt.Sprint(message["idempotency_key"]); !queuedKeys[key] {
				queuedKeys[key] = true
				queuedWhats = append(queuedWhats, fmt.Sprint(message["recipient_phone"])+"|"+fmt.Sprint(message["message_text"]))
			}
			w.WriteHeader(http.StatusCreated)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1","nome":"João Silva","whatsapp":"27999991234","profile_id":"11111111-1111-4111-8111-111111111111","ativo":true}]`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"11111111-1111-4111-8111-111111111111","email":"joao@example.com"}]`)
		case "/rest/v1/air_conditioners":
			_, _ = io.WriteString(w, `[{"id":"appliance-1","cliente_id":"customer-1","marca":"LG","modelo":"Dual","btus":12000,"ambiente":"Sala","ultima_manutencao":"2026-03-01"}]`)
		case "/rest/v1/service_history":
			_, _ = io.WriteString(w, `[]`)
		case "/rest/v1/services":
			if r.URL.Query().Get("status") == "eq.CONCLUIDO" {
				_, _ = io.WriteString(w, `[]`)
			} else {
				_, _ = io.WriteString(w, `[{"id":"service-1","cliente_id":"customer-1","aparelho_id":"appliance-1","tipo":"LIMPEZA","descricao":"Limpeza completa","status":"AGENDADO","data_agendamento":"2026-10-04","hora_agendamento":"09:30:00"}]`)
			}
		case technicianConfigPath:
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(config)
				return
			}
			if r.Method == http.MethodPost {
				if r.Header.Get("X-Upsert") != "true" {
					t.Errorf("missing storage upsert header")
				}
				if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
					t.Error(err)
				}
				w.WriteHeader(http.StatusOK)
				return
			}
		case "/storage/v1/object/list/documentos-inovar":
			_, _ = io.WriteString(w, `[]`)
		default:
			t.Errorf("unexpected service request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	var sentMail []mailadapter.Message
	handler := Handler{Supabase: client, Secret: "cron-secret", Months: 6, MaxLateDays: 180, Now: func() time.Time { return time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC) }, Mail: mailFunc(func(_ context.Context, _ mailadapter.Config, m mailadapter.Message) (string, error) {
		sentMail = append(sentMail, m)
		return "", nil
	}), WhatsApp: whatsappFunc(func(_ context.Context, _ whatsapp.Config, phone, text string) error {
		t.Error("cron must enqueue rather than send directly")
		return nil
	}), Push: pushFunc(func(context.Context, webpush.Subscription, webpush.Payload) error {
		t.Fatal("no stored subscription should be sent")
		return nil
	})}
	request := httptest.NewRequest(http.MethodPost, "/api/cron/alertas", nil)
	request.Header.Set("Authorization", "Bearer cron-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || result["ciclosVencidos"] != float64(1) || result["lembretesAgenda"] != float64(1) {
		t.Fatalf("status=%d result=%#v body=%s", response.Code, result, response.Body.String())
	}
	// P1-5: sem WhatsApp configurado, a drenagem da fila no fim da execução
	// diária expira o que venceu e relata que aguarda conexão, sem reprovar
	// a execução.
	drain, ok := result["filaWhatsApp"].(map[string]any)
	if !ok || drain["aguardandoConexao"] != true {
		t.Fatalf("daily run did not report queue drain waiting for connection: %#v", result["filaWhatsApp"])
	}
	// W-06: a trava silenciosa vira alerta visível na resposta do cron.
	if alert, _ := drain["alertaWhatsApp"].(string); alert == "" {
		t.Fatalf("drain waiting for connection had no visible alert: %#v", drain)
	}
	if len(sentMail) != 2 || len(queuedWhats) != 3 {
		t.Fatalf("mail=%d WhatsApp=%d", len(sentMail), len(queuedWhats))
	}
	if all := strings.Join(queuedWhats, "\n"); !strings.Contains(all, "Oi João — 6 meses") || !strings.Contains(all, "Amanhã 04/10/2026") {
		t.Fatalf("sent WhatsApp=%#v", queuedWhats)
	}
	mu.Lock()
	defer mu.Unlock()
	saved, ok := config["lembretes_log"].(map[string]interface{})
	if !ok || saved["customer-1|appliance-1"] == nil {
		t.Fatalf("cycle throttle log was not saved: %#v", config)
	}
}

func TestCronHandlerRequiresExactBearerSecret(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request reached backend: %s", r.URL.Path)
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{Supabase: client, Secret: "cron-secret"}
	for _, header := range []string{"cron-secret", "Bearer wrong"} {
		request := httptest.NewRequest(http.MethodPost, "/api/cron/alertas", nil)
		request.Header.Set("Authorization", header)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("authorization %q status=%d", header, response.Code)
		}
	}
}

func TestHourlyAgendaPushUsesBrazilTimeAndPersistsDeduplication(t *testing.T) {
	var mu sync.Mutex
	config := map[string]any{}
	serviceQueries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// W-03: the hourly run drains the queue at the end; the drain
		// expires stale rows first (PATCH, no messages here).
		if r.Method == http.MethodPatch && r.URL.Path == "/rest/v1/whatsapp_message_queue" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// W-12: liveness check at the end of the drain.
		if r.Method == http.MethodGet && r.URL.Path == "/rest/v1/whatsapp_message_queue" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		switch r.URL.Path {
		case technicianConfigPath:
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(config)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusOK)
		case "/rest/v1/services":
			serviceQueries++
			if r.URL.Query().Get("data_agendamento") != "eq.2026-10-03" {
				t.Errorf("hourly query did not use São Paulo date: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":"service-1","cliente_id":"customer-1","tipo":"LIMPEZA","descricao":"","data_agendamento":"2026-10-03","hora_agendamento":"13:00:00"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1","nome":"João Silva","profile_id":"11111111-1111-4111-8111-111111111111","ativo":true}]`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[]`)
		case "/storage/v1/object/list/documentos-inovar":
			_, _ = io.WriteString(w, `[]`)
		default:
			t.Errorf("unexpected service request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{Supabase: client, Secret: "cron-secret", Now: func() time.Time { return time.Date(2026, 10, 3, 15, 0, 0, 0, time.UTC) }, Push: pushFunc(func(context.Context, webpush.Subscription, webpush.Payload) error {
		t.Fatal("empty subscription list must not send")
		return nil
	})}
	for i, wantCount := range []float64{1, 0} {
		request := httptest.NewRequest(http.MethodGet, "/api/cron/agenda-uma-hora", nil)
		request.Header.Set("Authorization", "Bearer cron-secret")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		var result map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || result["lembretesUmaHora"] != wantCount {
			t.Fatalf("run %d status=%d result=%#v", i, response.Code, result)
		}
	}
	if serviceQueries != 2 {
		t.Fatalf("service requests=%d", serviceQueries)
	}
	mu.Lock()
	defer mu.Unlock()
	if config["lembretes_uma_hora_push_tentativas"] == nil {
		t.Fatal("hourly push attempt log was not persisted")
	}
}

func TestHourlyAgendaWhatsAppSendsTemplateAndDeduplicates(t *testing.T) {
	var mu sync.Mutex
	config := map[string]any{
		"mensagensWhats": map[string]string{
			"lembrete_uma_hora": "Oi {{cliente}} — {{data}} às {{hora}}",
		},
	}
	var sent []string
	keys := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// W-03: the hourly run drains the queue at the end; the drain
		// expires stale rows first (PATCH, no messages here).
		if r.Method == http.MethodPatch && r.URL.Path == "/rest/v1/whatsapp_message_queue" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// W-12: liveness check at the end of the drain.
		if r.Method == http.MethodGet && r.URL.Path == "/rest/v1/whatsapp_message_queue" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		switch r.URL.Path {
		case "/rest/v1/whatsapp_message_queue", "/rest/v1/rpc/schedule_appointment_whatsapp":
			var message map[string]any
			if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
				t.Error(err)
			}
			if payload, ok := message["p_payload"].(map[string]any); ok {
				message = payload
			}
			if message["idempotency_key"] == "" || message["expires_at"] == nil {
				t.Error("hourly reminder requires deduplication and expiry")
			}
			if r.Header.Get("Prefer") != "resolution=ignore-duplicates,return=minimal" {
				t.Error("repeated cron runs must use idempotent insertion")
			}
			key := fmt.Sprint(message["idempotency_key"])
			if !keys[key] {
				keys[key] = true
				sent = append(sent, fmt.Sprint(message["recipient_phone"])+"|"+fmt.Sprint(message["message_text"]))
			}
			w.WriteHeader(http.StatusCreated)
		case technicianConfigPath:
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(config)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusOK)
		case "/rest/v1/services":
			if r.URL.Query().Get("data_agendamento") != "eq.2026-10-03" {
				t.Errorf("hourly query did not use São Paulo date: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":"service-1","cliente_id":"customer-1","tipo":"LIMPEZA","descricao":"Higienização","data_agendamento":"2026-10-03","hora_agendamento":"13:00:00"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1","nome":"João Silva","whatsapp":"27999991234","profile_id":"11111111-1111-4111-8111-111111111111","ativo":true}]`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[]`)
		case "/storage/v1/object/list/documentos-inovar":
			_, _ = io.WriteString(w, `[]`)
		default:
			t.Errorf("unexpected service request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{
		Supabase: client,
		Secret:   "cron-secret",
		Now:      func() time.Time { return time.Date(2026, 10, 3, 15, 0, 0, 0, time.UTC) },
		WhatsApp: whatsappFunc(func(_ context.Context, _ whatsapp.Config, phone, message string) error {
			t.Error("hourly cron must not send directly")
			return nil
		}),
		Push: pushFunc(func(context.Context, webpush.Subscription, webpush.Payload) error {
			t.Fatal("empty subscription list must not send")
			return nil
		}),
	}
	// W-07: a segunda execução no mesmo intervalo não tem nada novo a
	// fazer — o log de WhatsApp persistido na primeira impede o
	// re-enfileiramento (antes, o mapa vazio fazia re-enfileirar sempre).
	for i, wantCount := range []float64{1, 0} {
		request := httptest.NewRequest(http.MethodPost, "/api/cron/agenda-uma-hora", nil)
		request.Header.Set("Authorization", "Bearer cron-secret")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		var result map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || result["lembretesUmaHora"] != wantCount {
			t.Fatalf("run %d status=%d result=%#v body=%s", i, response.Code, result, response.Body.String())
		}
	}
	if len(sent) != 1 || sent[0] != "5527999991234|Oi João — 03/10/2026 às 13:00" {
		t.Fatalf("WhatsApp deliveries=%#v", sent)
	}
	if len(keys) != 1 {
		t.Fatalf("same appointment must persist only one queue message: %#v", keys)
	}
	// W-07: o log de WhatsApp do lembrete de 1h foi persistido no
	// enqueue, então a segunda execução soube que já tinha enfileirado.
	mu.Lock()
	defer mu.Unlock()
	whatsLog, ok := config["lembretes_uma_hora_whatsapp_log"].(map[string]interface{})
	if !ok || whatsLog["service-1|2026-10-03|13:00"] == nil {
		t.Fatalf("hourly WhatsApp log was not persisted: %#v", config["lembretes_uma_hora_whatsapp_log"])
	}
}

// P1-5: a execução diária drena um lote da fila no fim, para que os
// lembretes saiam no mesmo dia mesmo sem o pg_cron por minuto.
func TestDailyRunDrainsQueuedWhatsAppMessages(t *testing.T) {
	server, sent := dailyDrainTestServer(t, "ok")
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{
		Supabase: client, Secret: "cron-secret", Months: 3,
		Now:              func() time.Time { return time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC) },
		WhatsAppDefaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar"},
		QueueSender:      whatsapp.Sender{HTTPClient: server.Client()},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/cron/alertas", nil)
	request.Header.Set("Authorization", "Bearer cron-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	drain, ok := result["filaWhatsApp"].(map[string]any)
	if !ok || drain["enviados"] != float64(1) || drain["reivindicados"] != float64(1) {
		t.Fatalf("daily run did not drain the queue: %#v", result["filaWhatsApp"])
	}
	if len(*sent) != 1 || (*sent)[0] != "5527999991234@s.whatsapp.net|Olá, João!" {
		t.Fatalf("drained deliveries=%#v", *sent)
	}
}

// P1-5: a falha da drenagem da fila nunca reprova a execução diária — os
// lembretes já estão enfileirados e outra invocação pode drená-los.
func TestDailyRunKeepsWorkingWhenQueueDrainFails(t *testing.T) {
	server, _ := dailyDrainTestServer(t, "expire-fails")
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{
		Supabase: client, Secret: "cron-secret", Months: 3,
		Now:              func() time.Time { return time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC) },
		WhatsAppDefaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar"},
		QueueSender:      whatsapp.Sender{HTTPClient: server.Client()},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/cron/alertas", nil)
	request.Header.Set("Authorization", "Bearer cron-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	drain, ok := result["filaWhatsApp"].(map[string]any)
	if !ok || drain["erro"] == nil || drain["erro"] == "" {
		t.Fatalf("drain failure was not reported in the response: %#v", result["filaWhatsApp"])
	}
}

// dailyDrainTestServer fakes an empty Supabase plus a connected WhatsApp
// provider. Mode "ok" lets the drain claim and send one queued message;
// mode "expire-fails" makes the expiry step fail so the drain errors.
func dailyDrainTestServer(t *testing.T, mode string) (*httptest.Server, *[]string) {
	t.Helper()
	sent := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == technicianConfigPath && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/rest/v1/customers" || r.URL.Path == "/rest/v1/profiles" ||
			r.URL.Path == "/rest/v1/air_conditioners" || r.URL.Path == "/rest/v1/service_history" ||
			r.URL.Path == "/rest/v1/services":
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/v1/whatsapp_message_queue":
			if mode == "expire-fails" {
				http.Error(w, "expiry failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/inovar":
			_, _ = w.Write([]byte(`{"status":"connected","connected":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/v1/whatsapp_message_queue":
			// W-12: liveness check — mode "stuck" leaves an old pending
			// message behind (scheduled 2h before the run).
			if mode == "stuck" {
				_, _ = io.WriteString(w, `[{"scheduled_at":"2026-10-03T10:00:00Z"}]`)
				return
			}
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/claim_whatsapp_message_queue":
			if mode == "expire-fails" {
				t.Error("drain must not claim messages after a failed expiry step")
			}
			_, _ = w.Write([]byte(`[{"id":"00000000-0000-4000-8000-000000000001","idempotency_key":"welcome:customer-1","event_type":"boas_vindas_autocadastro","recipient_phone":"5527999991234","message_text":"Olá, João!","scheduled_at":"2026-10-07T12:00:00Z","next_attempt_at":"2026-10-07T12:00:00Z","status":"processando","attempt_count":1,"created_at":"2026-10-07T12:00:00Z"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/inovar/messages":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			*sent = append(*sent, body["to"]+"|"+body["text"])
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/v1/rpc/finish_whatsapp_message_attempt":
			_, _ = w.Write([]byte(`"enviado"`))
		default:
			t.Errorf("unexpected service request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	return server, sent
}

// W-03: a execução de 1h drena um lote da fila no fim, como a diária já
// faz — sem isso o lembrete de 1h só era enfileirado e dependia do
// pg_cron por minuto para sair.
func TestHourlyRunDrainsQueuedWhatsAppMessages(t *testing.T) {
	server, sent := dailyDrainTestServer(t, "ok")
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{
		Supabase: client, Secret: "cron-secret",
		Now:              func() time.Time { return time.Date(2026, 10, 3, 15, 0, 0, 0, time.UTC) },
		WhatsAppDefaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar"},
		QueueSender:      whatsapp.Sender{HTTPClient: server.Client()},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/cron/agenda-uma-hora", nil)
	request.Header.Set("Authorization", "Bearer cron-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	drain, ok := result["filaWhatsApp"].(map[string]any)
	if !ok || drain["enviados"] != float64(1) || drain["reivindicados"] != float64(1) {
		t.Fatalf("hourly run did not drain the queue: %#v", result["filaWhatsApp"])
	}
	if len(*sent) != 1 || (*sent)[0] != "5527999991234@s.whatsapp.net|Olá, João!" {
		t.Fatalf("drained deliveries=%#v", *sent)
	}
}

func TestReminderTextRejectsIncompleteTemplate(t *testing.T) {
	h := Handler{}
	// lembrete_uma_hora needs cliente/empresa/data/hora/servico: without
	// hora the text must be empty, so Enqueue rejects it and the cron
	// result records the error instead of sending a broken message.
	if got := h.reminderText(nil, "lembrete_uma_hora", map[string]string{"cliente": "João", "empresa": "Inovar", "data": "10/09/2026", "servico": "Limpeza"}); got != "" {
		t.Fatalf("reminderText with missing hora = %q, want empty", got)
	}
	if got := h.reminderText(nil, "lembrete_uma_hora", map[string]string{"cliente": "João", "empresa": "Inovar", "data": "10/09/2026", "hora": "09:00", "servico": "Limpeza"}); got == "" || !strings.Contains(got, "09:00") {
		t.Fatalf("reminderText complete = %q, want text with 09:00", got)
	}
}

func TestDailyRunFlagsStuckWhatsAppQueue(t *testing.T) {
	server, _ := dailyDrainTestServer(t, "stuck")
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler{
		Supabase: client, Secret: "cron-secret", Months: 3,
		Now:              func() time.Time { return time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC) },
		WhatsAppDefaults: whatsapp.Config{ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar"},
		QueueSender:      whatsapp.Sender{HTTPClient: server.Client()},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/cron/alertas", nil)
	request.Header.Set("Authorization", "Bearer cron-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	drain, ok := result["filaWhatsApp"].(map[string]any)
	if !ok {
		t.Fatalf("no drain result: %#v", result)
	}
	if drain["filaTravada"] != true || drain["pendenteMaisAntigoMinutos"] != float64(120) {
		t.Fatalf("stuck queue not flagged: %#v", drain)
	}
	if alert, _ := drain["alertaWhatsApp"].(string); !strings.Contains(alert, "120 minutos") {
		t.Fatalf("stuck alert missing age: %#v", drain)
	}
}
