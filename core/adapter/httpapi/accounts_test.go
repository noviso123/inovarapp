package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/whatsapp"
)

func TestPublicAccountCreationConfirmsUserAndUpdatesTriggeredCustomer(t *testing.T) {
	var createdBody map[string]any
	var customerUpdated map[string]any
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		if r.URL.Path == "/auth/v1/admin/users" {
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer server-secret" {
				t.Errorf("create request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
			}
			if r.Header.Get("X-Supabase-Api-Version") == "" {
				t.Error("missing auth API version")
			}
			if err := json.NewDecoder(r.Body).Decode(&createdBody); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, `{"id":"new-user","email":"cliente@example.com"}`)
			return
		}
		if r.URL.Path == "/rest/v1/customers" {
			if r.Method == http.MethodGet {
				if r.URL.Query().Get("profile_id") != "eq.new-user" {
					t.Errorf("customer query = %s", r.URL.RawQuery)
				}
				_, _ = io.WriteString(w, `[{"id":"trigger-customer"}]`)
				return
			}
			if r.Method == http.MethodPatch {
				if r.URL.Query().Get("id") != "eq.trigger-customer" {
					t.Errorf("customer patch query = %s", r.URL.RawQuery)
				}
				if err := json.NewDecoder(r.Body).Decode(&customerUpdated); err != nil {
					t.Fatal(err)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if r.URL.Path == technicianConfigStoragePath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		http.NotFound(w, r)
	}))
	defer server.Close()

	handler := AccountsHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{
"acao":"minha_conta","email":"  Cliente@Example.com ","senha":"segura123","nome":"João Silva","whatsapp":"(27) 99999-1234","endereco":"Rua A","bairro":"Centro","cidade":"Vitória"
}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	if createdBody["email"] != "cliente@example.com" || createdBody["email_confirm"] != true || createdBody["password"] != "segura123" {
		t.Fatalf("admin create body = %#v", createdBody)
	}
	metadata := createdBody["user_metadata"].(map[string]any)
	if metadata["nome"] != "João Silva" || metadata["telefone"] != "(27) 99999-1234" || metadata["must_change_password"] != false {
		t.Fatalf("user metadata = %#v", metadata)
	}
	if customerUpdated["whatsapp"] != "(27) 99999-1234" || customerUpdated["endereco"] != "Rua A" || customerUpdated["bairro"] != "Centro" || customerUpdated["cidade"] != "Vitória" {
		t.Fatalf("triggered customer update = %#v", customerUpdated)
	}
	var result accountResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.UserID != "new-user" || result.Email != "cliente@example.com" || result.Message != "Conta criada! Entrando no seu portal..." {
		t.Fatalf("account result = %#v", result)
	}
}

func TestPublicAccountCreationSendsConfiguredWelcomeMessage(t *testing.T) {
	var patched map[string]any
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/admin/users":
			_, _ = io.WriteString(w, `{"id":"new-user","email":"cliente@example.com"}`)
		case "/rest/v1/customers":
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `[{"id":"trigger-customer"}]`)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&patched); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusNoContent)
		case technicianSettingsPath:
			_, _ = io.WriteString(w, `{"mensagensWhats":{"boas_vindas_autocadastro":"Olá {{cliente}} — acesse {{app}}"}}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := &captureWhatsAppDoer{}
	handler := AccountsHandler{
		Supabase:         accountTestClient(t, server),
		WhatsApp:         whatsapp.Sender{HTTPClient: provider},
		WhatsAppDefaults: whatsapp.Config{ProprioURL: "https://whatsapp.invalid", ProprioToken: "test-token", ProprioSession: "inovar"},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"minha_conta","email":"cliente@example.com","senha":"segura123","nome":"João Silva","whatsapp":"(27) 99999-1234"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result accountResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || !result.OK || result.WhatsAppEnfileirado == nil || !*result.WhatsAppEnfileirado {
		t.Fatalf("signup response=%d %#v", response.Code, result)
	}
	if queued["recipient_phone"] != "5527999991234" || queued["message_text"] != "Olá João — acesse https://inovarapp.vercel.app" {
		t.Fatalf("welcome WhatsApp payload=%#v", provider.body)
	}
	if patched["whatsapp"] != "(27) 99999-1234" {
		t.Fatalf("triggered customer was not updated before messaging: %#v", patched)
	}
}

func TestTechnicianAccountRequiresValidatedTeamRoleAndLinksCustomer(t *testing.T) {
	var createdBody map[string]any
	var linked bool
	var deletedTrigger bool
	var queued map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			if r.Header.Get("Authorization") != "Bearer team-token" {
				t.Errorf("auth header = %q", r.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			if r.URL.Query().Get("id") != "eq.tech-1" || r.Header.Get("Authorization") != "Bearer team-token" {
				t.Errorf("team profile query = %s", r.URL.String())
			}
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/auth/v1/admin/users":
			if err := json.NewDecoder(r.Body).Decode(&createdBody); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, `{"id":"new-client","email":"cliente@example.com"}`)
		case "/rest/v1/customers":
			if r.Method == http.MethodDelete {
				deletedTrigger = r.URL.Query().Get("profile_id") == "eq.new-client" && r.URL.Query().Get("nome") == "eq.João Silva"
				w.WriteHeader(http.StatusNoContent)
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			linked = r.URL.Query().Get("id") == "eq.customer-7" && body["profile_id"] == "new-client"
			w.WriteHeader(http.StatusNoContent)
		case technicianConfigStoragePath:
			_, _ = io.WriteString(w, `{"mensagensWhats":{"boas_vindas_tecnico":"Olá {{cliente}}. Login {{email}}. Senha {{senha}}"}}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := &captureWhatsAppDoer{}
	handler := AccountsHandler{
		Supabase:         accountTestClient(t, server),
		WhatsApp:         whatsapp.Sender{HTTPClient: provider},
		WhatsAppDefaults: whatsapp.Config{ProprioURL: "https://whatsapp.invalid", ProprioToken: "test-token", ProprioSession: "inovar"},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"do_tecnico","email":"Cliente@Example.com","nome":"João Silva","telefone":"27999991234","customer_id":"customer-7"}`))
	request.Header.Set("Authorization", "Bearer team-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	if !deletedTrigger || !linked {
		t.Fatalf("trigger cleanup=%v linked=%v", deletedTrigger, linked)
	}
	if createdBody["email"] != "cliente@example.com" || createdBody["email_confirm"] != true {
		t.Fatalf("admin create body = %#v", createdBody)
	}
	createdPassword, ok := createdBody["password"].(string)
	if !ok {
		t.Fatalf("admin create body has no password: %#v", createdBody)
	}
	if !validTemporaryPassword(createdPassword) {
		t.Fatalf("technician-created account must use a generated temporary password, got %q", createdPassword)
	}
	metadata := createdBody["user_metadata"].(map[string]any)
	if metadata["must_change_password"] != true {
		t.Fatalf("metadata = %#v", metadata)
	}
	if expiry := temporaryPasswordExpiry(metadata); time.Until(expiry) < 6*24*time.Hour || time.Until(expiry) > 7*24*time.Hour+time.Minute {
		t.Fatalf("temporary password must expire in 7 days, got %v", metadata["temporary_password_expires_at"])
	}
	var result accountResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Password != createdPassword || result.UserID != "new-client" || result.Email != "cliente@example.com" || result.WhatsAppEnfileirado == nil || !*result.WhatsAppEnfileirado {
		t.Fatalf("response body = %#v", result)
	}
	if queued["recipient_phone"] != "5527999991234" || queued["message_text"] != "Olá João. Login cliente@example.com. Senha "+createdPassword {
		t.Fatalf("technician-created account WhatsApp payload=%#v", provider.body)
	}
	if queued["sensitive"] != true || queued["expires_at"] == nil {
		t.Fatalf("credentials must expire: %#v", queued)
	}
}

// validTemporaryPassword mirrors the generator contract: 10 characters with
// at least one uppercase, one lowercase, one digit (2-9) and one of !@#.
func validTemporaryPassword(password string) bool {
	if len(password) != 10 || password == "123456" {
		return false
	}
	for _, pattern := range []string{`[A-Z]`, `[a-z]`, `[2-9]`, `[!@#]`} {
		if !regexp.MustCompile(pattern).MatchString(password) {
			return false
		}
	}
	return true
}

func temporaryPasswordExpiry(metadata map[string]any) time.Time {
	value, _ := metadata["temporary_password_expires_at"].(string)
	expires, _ := time.Parse(time.RFC3339, value)
	return expires
}

func TestTemporaryPasswordGenerationIsUniqueAndNeverDefault(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		password, err := temporaryPassword()
		if err != nil {
			t.Fatal(err)
		}
		if !validTemporaryPassword(password) {
			t.Fatalf("generated password %q does not follow the temporary format", password)
		}
		if seen[password] {
			t.Fatalf("generated password repeated: %q", password)
		}
		seen[password] = true
	}
}

func TestTechnicianCreatedTemporaryPasswordsAreUnique(t *testing.T) {
	var created []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var queued map[string]any
		if serveQueueTestRequest(t, w, r, &queued) {
			return
		}
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/auth/v1/admin/users":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			password, _ := body["password"].(string)
			created = append(created, password)
			_, _ = io.WriteString(w, `{"id":"new-client","email":"cliente@example.com"}`)
		case "/rest/v1/customers":
			w.WriteHeader(http.StatusNoContent)
		case technicianConfigStoragePath:
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := AccountsHandler{Supabase: accountTestClient(t, server)}

	for _, email := range []string{"cliente-a@example.com", "cliente-b@example.com"} {
		request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"do_tecnico","email":"`+email+`","nome":"Cliente","telefone":"27999991234"}`))
		request.Header.Set("Authorization", "Bearer team-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("response = %d %s", response.Code, response.Body.String())
		}
	}
	if len(created) != 2 {
		t.Fatalf("created passwords = %#v", created)
	}
	if !validTemporaryPassword(created[0]) || !validTemporaryPassword(created[1]) {
		t.Fatalf("created passwords must be generated temporaries, got %#v", created)
	}
	if created[0] == created[1] {
		t.Fatalf("two clients received the same temporary password: %q", created[0])
	}
}

func TestAccountTeamActionsRejectCustomersAndMissingSessions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/v1/user" {
			_, _ = io.WriteString(w, `{"id":"customer-1"}`)
			return
		}
		if r.URL.Path == "/rest/v1/profiles" {
			_, _ = io.WriteString(w, `[{"id":"customer-1","tipo":"CLIENTE"}]`)
			return
		}
		t.Errorf("unexpected request %s", r.URL.String())
		http.NotFound(w, r)
	}))
	defer server.Close()
	handler := AccountsHandler{Supabase: accountTestClient(t, server)}

	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"redefinir_cliente","customer_id":"client-1"}`)))
	if missing.Code != http.StatusUnauthorized || !strings.Contains(missing.Body.String(), "Não autenticado") {
		t.Fatalf("missing session response = %d %s", missing.Code, missing.Body.String())
	}

	customer := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"do_tecnico","email":"cliente@example.com"}`))
	customer.Header.Set("Authorization", "Bearer valid-customer-token")
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, customer)
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "Somente técnicos e administradores") {
		t.Fatalf("customer response = %d %s", denied.Code, denied.Body.String())
	}
}

func TestAccountResetRejectsCustomerBeforeServiceRoleReads(t *testing.T) {
	// D-09: redefinir_cliente usa service_role para ler o cliente
	// (findCustomer), ler o perfil (findAccountProfile) e redefinir a
	// senha no Auth Admin (UpdateAdminUser). O único controle é o portão
	// de papel em authorizedTeamCaller — um CLIENTE não pode alcançar
	// nenhuma dessas leituras/escritas privilegiadas.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"customer-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"customer-1","tipo":"CLIENTE"}]`)
		default:
			t.Errorf("D-09: cliente alcançou operação privilegiada: %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := AccountsHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"redefinir_cliente","customer_id":"customer-9"}`))
	request.Header.Set("Authorization", "Bearer valid-customer-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "Somente técnicos e administradores") {
		t.Fatalf("customer reset response = %d %s", response.Code, response.Body.String())
	}
}

func TestResetCustomerPasswordPreservesMetadataAndForcesChange(t *testing.T) {
	var updatedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			if r.URL.Query().Get("id") == "eq.tech-1" {
				_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"ADMIN"}]`)
				return
			}
			if r.URL.Query().Get("id") == "eq.client-1" {
				_, _ = io.WriteString(w, `[{"id":"client-1","email":"cliente@example.com","tipo":"CLIENTE"}]`)
				return
			}
			t.Errorf("unexpected profile query %s", r.URL.String())
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1","nome":"Maria Souza","whatsapp":"","profile_id":"client-1"}]`)
		case "/auth/v1/admin/users/client-1":
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `{"id":"client-1","user_metadata":{"nome":"Maria Souza","custom":"preservado","must_change_password":false}}`)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&updatedBody); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, `{"id":"client-1","email":"cliente@example.com"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := AccountsHandler{Supabase: accountTestClient(t, server)}
	request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"redefinir_cliente","customer_id":"customer-1"}`))
	request.Header.Set("Authorization", "Bearer team-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	if updatedBody["password"] == nil {
		t.Fatalf("missing temporary password in update: %#v", updatedBody)
	}
	password := updatedBody["password"].(string)
	if len(password) != 10 || !regexp.MustCompile(`[A-Z]`).MatchString(password) || !regexp.MustCompile(`[a-z]`).MatchString(password) || !regexp.MustCompile(`[2-9]`).MatchString(password) || !regexp.MustCompile(`[!@#]`).MatchString(password) {
		t.Fatalf("temporary password does not follow the existing format: %q", password)
	}
	metadata := updatedBody["user_metadata"].(map[string]any)
	if metadata["must_change_password"] != true || metadata["custom"] != "preservado" || metadata["nome"] != "Maria Souza" {
		t.Fatalf("updated metadata = %#v", metadata)
	}
	if expiry := temporaryPasswordExpiry(metadata); time.Until(expiry) < 6*24*time.Hour || time.Until(expiry) > 7*24*time.Hour+time.Minute {
		t.Fatalf("reset temporary password must expire in 7 days, got %v", metadata["temporary_password_expires_at"])
	}
	var result accountResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.TemporaryPassword != password || result.Email != "cliente@example.com" || result.Message != "Senha temporária criada. O cliente deverá alterá-la no próximo acesso." {
		t.Fatalf("response body = %#v", result)
	}
}

func TestAccountsValidationAndDuplicateEmailContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{"code":"email_exists","msg":"User already registered"}`)
	}))
	defer server.Close()
	handler := AccountsHandler{Supabase: accountTestClient(t, server)}

	for _, input := range []string{
		`{"acao":"minha_conta","email":"bad","senha":"123456","nome":"Cliente"}`,
		`{"acao":"minha_conta","email":"cliente@example.com","senha":"12345","nome":"Cliente"}`,
		`{"acao":"minha_conta","email":"cliente@example.com","senha":"123456","nome":" "}`,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(input)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("validation response = %d %s", response.Code, response.Body.String())
		}
	}

	response := httptest.NewRecorder()
	// The duplicate-email case needs a strong password so it reaches the
	// backend: a weak one is rejected by validation first (W-04).
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(`{"acao":"minha_conta","email":"cliente@example.com","senha":"Frio!2026#Ar","nome":"Cliente"}`)))
	var result accountResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusConflict || !result.AlreadyExists || result.Error != "Este e-mail já possui conta. Faça login normalmente." {
		t.Fatalf("duplicate response = %d %#v", response.Code, result)
	}
}

func accountTestClient(t *testing.T, server *httptest.Server) *supabase.Client {
	t.Helper()
	client, err := supabase.New(supabase.Config{
		URL: server.URL, AnonKey: "public-anon", ServiceRoleKey: "server-secret", HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestWeakPasswordReasonBlocksCommonSequentialAndPersonal(t *testing.T) {
	cases := []struct {
		password, email, name string
		weak                  bool
	}{
		{"123456", "joao@example.com", "João Silva", true},
		{"Senha123", "joao@example.com", "João Silva", true},
		{"qwerty123", "joao@example.com", "João Silva", true},
		{"abcd1234", "joao@example.com", "João Silva", true},
		{"4321xyz!", "joao@example.com", "João Silva", true},
		{"aaaa5678!", "joao@example.com", "João Silva", true},
		{"curta", "joao@example.com", "João Silva", true},
		{"joao2026!", "joao@example.com", "João Silva", true},
		{"Silva!2026", "joao@example.com", "João Silva", true},
		{"joao@example.com", "joao@example.com", "João Silva", true},
		{"Frio!2026#Ar", "joao@example.com", "João Silva", false},
		{"X9!mQ2#zP7w", "joao@example.com", "João Silva", false},
	}
	for _, tc := range cases {
		if got := weakPasswordReason(tc.password, tc.email, tc.name); (got != "") != tc.weak {
			t.Errorf("weakPasswordReason(%q) = %q, want weak=%v", tc.password, got, tc.weak)
		}
	}
}

func TestTechnicianAccountRejectsWeakSuppliedPassword(t *testing.T) {
	adminCreated := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"tech-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"tech-1","tipo":"TECNICO"}]`)
		case "/auth/v1/admin/users":
			adminCreated = true
			_, _ = io.WriteString(w, `{"id":"new-client"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	handler := AccountsHandler{Supabase: accountTestClient(t, server)}
	for _, weak := range []string{"123456", "senha123", "cliente2026!"} {
		body, _ := json.Marshal(map[string]string{"acao": "do_tecnico", "email": "cliente@example.com", "nome": "João Silva", "senha": weak, "telefone": "27999991234"})
		request := httptest.NewRequest(http.MethodPost, "/api/contas", strings.NewReader(string(body)))
		request.Header.Set("Authorization", "Bearer user-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("password %q: status=%d body=%s, want 400", weak, response.Code, response.Body.String())
		}
	}
	if adminCreated {
		t.Fatal("weak password reached account creation")
	}
}
