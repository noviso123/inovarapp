package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// testSignatureDataURL builds a small valid PNG with a drawn stroke, as the
// capture canvas produces. F-05 rejects bare magic bytes, so fixtures must
// be real images.
func testSignatureDataURL(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 120, 40))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	for i := 0; i < 120; i++ {
		img.SetNRGBA(i, 20+i%10, color.NRGBA{A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestBudgetApprovalCustomerMessageIncludesAppLink(t *testing.T) {
	message := expandAccountMessage(nil, "orcamento_aprovado_cliente", map[string]string{
		"cliente": "Ana", "numero": "42", "valor": "R$ 280,00", "empresa": "Inovar Refrigeração", "app": domain.AppPublicURL,
	})
	if !strings.Contains(message, domain.AppPublicURL) || strings.Contains(message, "{{app}}") {
		t.Fatalf("approval message does not contain the app link: %q", message)
	}
}

func TestBudgetResponseApprovalStoresSignatureInStorageAndPreservesMetadata(t *testing.T) {
	t.Setenv("EVOLUTION_URL", "")
	t.Setenv("EVOLUTION_API_KEY", "")
	t.Setenv("WHATSAPP_TOKEN", "")
	t.Setenv("WHATSAPP_PHONE_ID", "")
	const budgetID = "11111111-1111-4111-8111-111111111111"
	const signaturePath = "assinaturas-orcamento/11111111-1111-4111-8111-111111111111.png"
	var patched map[string]string
	var uploaded []byte
	var uploadContentType, uploadUpsert string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case r.URL.Path == "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		case r.URL.Path == "/rest/v1/budgets" && r.Method == http.MethodGet && r.Header.Get("Authorization") == "Bearer user-access":
			_, _ = io.WriteString(w, `[{"id":"`+budgetID+`","cliente_id":"customer-1","descricao":"{\"clientName\":\"João\",\"totalValue\":125.5,\"campo_legado\":{\"preservar\":true}}","status":"ENVIADO"}]`)
		case r.URL.Path == "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1"}]`)
		case r.URL.Path == "/storage/v1/object/documentos-inovar/"+signaturePath && r.Method == http.MethodPost:
			if r.Header.Get("Authorization") != "Bearer service-role" || r.Header.Get("apikey") != "service-role" {
				t.Errorf("unexpected storage authorization: %q %q", r.Header.Get("Authorization"), r.Header.Get("apikey"))
			}
			uploadContentType, uploadUpsert = r.Header.Get("Content-Type"), r.Header.Get("x-upsert")
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			uploaded = body
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/rest/v1/budgets" && r.Method == http.MethodPatch:
			if r.Header.Get("Authorization") != "Bearer service-role" || r.Header.Get("Prefer") != "return=minimal" {
				t.Errorf("unexpected patch authorization/prefer: %q %q", r.Header.Get("Authorization"), r.Header.Get("Prefer"))
			}
			if err := json.NewDecoder(r.Body).Decode(&patched); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == budgetResponseConfigPath:
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	notifier := &recordingTeamNotifier{}
	handler := BudgetResponseHandler{Supabase: client, Notifier: notifier, Now: func() time.Time {
		return time.Date(2026, 10, 3, 12, 13, 14, 123000000, time.FixedZone("BRT", -3*60*60))
	}}
	req := httptest.NewRequest(http.MethodPost, "/api/orcamento-resposta", strings.NewReader(`{"orcamento_id":"`+budgetID+`","acao":"APROVAR","assinatura":"`+testSignatureDataURL(t)+`"}`))
	req.Header.Set("Authorization", "Bearer user-access")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["status"] != "APROVADO" || result["assinado_em"] != "2026-10-03T15:13:14.123Z" || result["whatsapp_enfileirado"] != false || result["mensagem"] != "Orçamento aprovado e assinado! A Inovar foi notificada. O status foi salvo, mas a notificação do WhatsApp não entrou na fila." {
		t.Fatalf("response = %#v", result)
	}
	if len(notifier.notices) != 1 || notifier.notices[0] != (recordedPushNotice{title: "Orçamento aprovado pelo cliente!", body: "Assinatura registrada — agende o serviço."}) {
		t.Fatalf("team notices=%+v", notifier.notices)
	}
	if patched["status"] != "APROVADO" {
		t.Fatalf("patch = %#v", patched)
	}
	// The PNG bytes must reach private Storage, not the description column.
	if uploadContentType != "image/png" || uploadUpsert != "true" || !bytes.HasPrefix(uploaded, []byte("\x89PNG\r\n\x1a\n")) || len(uploaded) < 100 {
		t.Fatalf("storage upload contentType=%q upsert=%q bytes=%d", uploadContentType, uploadUpsert, len(uploaded))
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal([]byte(patched["descricao"]), &metadata); err != nil {
		t.Fatal(err)
	}
	if string(metadata["assinatura"]) != "null" || string(metadata["assinatura_path"]) != `"`+signaturePath+`"` || string(metadata["assinatura_em"]) != `"2026-10-03T15:13:14.123Z"` || string(metadata["resposta_cliente"]) != `"APROVAR"` {
		t.Fatalf("response metadata = %s", patched["descricao"])
	}
	var legacy map[string]bool
	if err := json.Unmarshal(metadata["campo_legado"], &legacy); err != nil || !legacy["preservar"] {
		t.Fatalf("legacy metadata lost: %s", patched["descricao"])
	}
}

func TestBudgetResponseRejectsOversizedSignature(t *testing.T) {
	server := budgetResponseAuthServer(t, `[{"id":"budget-1","cliente_id":"customer-1","descricao":"{}","status":"ENVIADO"}]`, `[{"id":"customer-1"}]`)
	defer server.Close()
	client, _ := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	handler := BudgetResponseHandler{Supabase: client}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"orcamento_id":"budget-1","acao":"APROVAR","assinatura":"data:image/png;base64,`+strings.Repeat("A", 400000)+`"}`))
	req.Header.Set("Authorization", "Bearer user-access")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusRequestEntityTooLarge || !strings.Contains(response.Body.String(), "Assinatura muito grande") {
		t.Fatalf("status/body = %d %s", response.Code, response.Body)
	}
}

func TestBudgetResponseRejectsMalformedSignature(t *testing.T) {
	for _, signature := range []string{"not-a-data-url", "data:image/png;base64,!!!", "data:image/gif;base64,R0lGODdh"} {
		server := budgetResponseAuthServer(t, `[{"id":"budget-1","cliente_id":"customer-1","descricao":"{}","status":"ENVIADO"}]`, `[{"id":"customer-1"}]`)
		client, _ := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
		handler := BudgetResponseHandler{Supabase: client}
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"orcamento_id":"budget-1","acao":"APROVAR","assinatura":"`+signature+`"}`))
		req.Header.Set("Authorization", "Bearer user-access")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		server.Close()
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Assinatura inválida") {
			t.Fatalf("signature %q: status/body = %d %s", signature, response.Code, response.Body)
		}
	}
}

func TestBudgetResponseApprovalFailsWhenSignatureStorageFails(t *testing.T) {
	t.Setenv("EVOLUTION_URL", "")
	t.Setenv("EVOLUTION_API_KEY", "")
	t.Setenv("WHATSAPP_TOKEN", "")
	t.Setenv("WHATSAPP_PHONE_ID", "")
	const budgetID = "11111111-1111-4111-8111-111111111111"
	patches := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case r.URL.Path == "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		case r.URL.Path == "/rest/v1/budgets" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"`+budgetID+`","cliente_id":"customer-1","descricao":"{}","status":"ENVIADO"}]`)
		case r.URL.Path == "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1"}]`)
		case strings.HasPrefix(r.URL.Path, "/storage/v1/object/documentos-inovar/assinaturas-orcamento/"):
			http.Error(w, "storage unavailable", http.StatusInternalServerError)
		case r.URL.Path == "/rest/v1/budgets" && r.Method == http.MethodPatch:
			patches++
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == budgetResponseConfigPath:
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	handler := BudgetResponseHandler{Supabase: client}
	req := httptest.NewRequest(http.MethodPost, "/api/orcamento-resposta", strings.NewReader(`{"orcamento_id":"`+budgetID+`","acao":"APROVAR","assinatura":"`+testSignatureDataURL(t)+`"}`))
	req.Header.Set("Authorization", "Bearer user-access")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "Falha ao salvar a assinatura") {
		t.Fatalf("status/body = %d %s", response.Code, response.Body)
	}
	if patches != 0 {
		t.Fatalf("status must not change when the signature cannot be stored, patches=%d", patches)
	}
}

func TestBudgetResponseRejectsMissingSignatureForCustomer(t *testing.T) {
	server := budgetResponseAuthServer(t, `[{"id":"budget-1","cliente_id":"customer-1","descricao":"{}","status":"ENVIADO"}]`, `[{"id":"customer-1"}]`)
	defer server.Close()
	client, _ := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	handler := BudgetResponseHandler{Supabase: client}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"orcamento_id":"budget-1","acao":"APROVAR"}`))
	req.Header.Set("Authorization", "Bearer user-access")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Assinatura desenhada obrigatoria") {
		t.Fatalf("status/body = %d %s", response.Code, response.Body)
	}
}

func TestBudgetResponseRefusalNotifiesTheTeamAfterSuccessfulMutation(t *testing.T) {
	server := budgetResponseAuthServer(t, `[{"id":"budget-1","cliente_id":"customer-1","descricao":"{}","status":"ENVIADO"}]`, `[{"id":"customer-1"}]`)
	defer server.Close()
	client, _ := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	notifier := &recordingTeamNotifier{}
	handler := BudgetResponseHandler{Supabase: client, Notifier: notifier}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"orcamento_id":"budget-1","acao":"RECUSAR"}`))
	req.Header.Set("Authorization", "Bearer user-access")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK || len(notifier.notices) != 1 || notifier.notices[0] != (recordedPushNotice{title: "Orçamento recusado", body: "O cliente recusou a proposta."}) {
		t.Fatalf("response=%d %s notices=%+v", response.Code, response.Body.String(), notifier.notices)
	}
}

func TestBudgetResponseRejectsBudgetOwnedByAnotherCustomer(t *testing.T) {
	server := budgetResponseAuthServer(t, `[{"id":"budget-1","cliente_id":"someone-else","descricao":"{}","status":"ENVIADO"}]`, `[{"id":"customer-1"}]`)
	defer server.Close()
	client, _ := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
	handler := BudgetResponseHandler{Supabase: client}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"orcamento_id":"budget-1","acao":"RECUSAR"}`))
	req.Header.Set("Authorization", "Bearer user-access")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status/body = %d %s", response.Code, response.Body)
	}
}

func TestBudgetResponseOnlyUsesOwnerCheckedFallbackAfterSuccessfulEmptyRLSRead(t *testing.T) {
	cases := []struct {
		name              string
		rlsStatus         int
		fallbackClientID  string
		wantStatus        int
		wantFallbackReads int
		wantMessage       string
	}{
		{"own answered budget is idempotent when RLS hides it", http.StatusOK, "customer-1", http.StatusConflict, 1, "Este orçamento já foi aprovado"},
		{"another customer's hidden budget remains not found", http.StatusOK, "someone-else", http.StatusNotFound, 1, "Orçamento não encontrado para este usuário"},
		{"RLS error never falls back to service role", http.StatusForbidden, "customer-1", http.StatusNotFound, 0, "Orçamento não encontrado para este usuário"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var fallbackReads, patches int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/auth/v1/user":
					_, _ = io.WriteString(w, `{"id":"user-1"}`)
				case "/rest/v1/profiles":
					_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
				case "/rest/v1/budgets":
					if r.Method == http.MethodPatch {
						patches++
						t.Errorf("answered/hidden budget must not be patched")
						w.WriteHeader(http.StatusNoContent)
						return
					}
					if r.Header.Get("Authorization") == "Bearer user-access" {
						w.WriteHeader(test.rlsStatus)
						if test.rlsStatus == http.StatusOK {
							_, _ = io.WriteString(w, `[]`)
						}
						return
					}
					fallbackReads++
					if r.Header.Get("Authorization") != "Bearer service-role" {
						t.Errorf("fallback authorization = %q", r.Header.Get("Authorization"))
					}
					_, _ = io.WriteString(w, `[{"id":"budget-1","cliente_id":"`+test.fallbackClientID+`","descricao":"{}","status":"APROVADO"}]`)
				case "/rest/v1/customers":
					if r.Header.Get("Authorization") != "Bearer user-access" {
						t.Errorf("customer lookup did not use caller JWT: %q", r.Header.Get("Authorization"))
					}
					_, _ = io.WriteString(w, `[{"id":"customer-1"}]`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon-key", ServiceRoleKey: "service-role", HTTPClient: server.Client()})
			if err != nil {
				t.Fatal(err)
			}
			handler := BudgetResponseHandler{Supabase: client}
			req := httptest.NewRequest(http.MethodPost, "/api/orcamento-resposta", strings.NewReader(`{"orcamento_id":"budget-1","acao":"RECUSAR"}`))
			req.Header.Set("Authorization", "Bearer user-access")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantMessage) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
			if fallbackReads != test.wantFallbackReads || patches != 0 {
				t.Fatalf("fallback reads=%d (want %d), patches=%d", fallbackReads, test.wantFallbackReads, patches)
			}
		})
	}
}

func budgetResponseAuthServer(t *testing.T, budgetRows, customerRows string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"user-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/budgets":
			_, _ = io.WriteString(w, budgetRows)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, customerRows)
		case budgetResponseConfigPath:
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
}
