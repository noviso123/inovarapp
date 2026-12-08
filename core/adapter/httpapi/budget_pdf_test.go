package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"inovarapp/core/adapter/supabase"
)

// F-22: the download filename transliterates accents for the ASCII
// fallback (João → Joao), keeps the UTF-8 name in filename* (RFC 5987),
// and states the exact Content-Length.
func TestBudgetPDFDownloadFilenameTransliteratesAndStatesLength(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"staff-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"staff-1","tipo":"TECNICO"}]`)
		case "/rest/v1/budgets":
			_, _ = io.WriteString(w, `[{"id":"11111111-1111-4111-8111-111111111111","numero":"2026-0042","cliente_id":"customer-1","data":"2026-10-03","validade":"2026-10-18","tipo_servico":"Limpeza de Ar","valor_mao_obra":250,"valor_material":20,"valor_total":270,"status":"ENVIADO","descricao":"{\"clientName\":\"João Silva\",\"clientPhone\":\"5527999999999\",\"clientAddress\":\"Vitória\",\"equipmentName\":\"LG Inverter\",\"items\":[{\"id\":\"i1\",\"description\":\"Limpeza de serpentina\",\"quantity\":1,\"unitPrice\":270,\"totalPrice\":270,\"category\":\"servico\"}],\"warrantyTerms\":\"90 dias\"}"}]`)
		case technicianSettingsPath:
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/orcamento-pdf", strings.NewReader(`{"budget_id":"11111111-1111-4111-8111-111111111111"}`))
	request.Header.Set("Authorization", "Bearer <redacted>")
	response := httptest.NewRecorder()
	BudgetPDFHandler{Supabase: client}.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	disposition := response.Header().Get("Content-Disposition")
	if !strings.Contains(disposition, `filename="ORCAMENTO_INOVAR_Joao_Silva_2026-0042.pdf"`) {
		t.Errorf("ASCII filename must transliterate João to Joao: %q", disposition)
	}
	if !strings.Contains(disposition, "filename*=UTF-8''ORCAMENTO_INOVAR_Jo%C3%A3o_Silva_2026-0042.pdf") {
		t.Errorf("filename* must carry the UTF-8 name percent-encoded: %q", disposition)
	}
	if got := response.Header().Get("Content-Length"); got != strconv.Itoa(response.Body.Len()) {
		t.Errorf("Content-Length=%q, body is %d bytes", got, response.Body.Len())
	}
}

func TestSafeFileNamePartTransliterates(t *testing.T) {
	for value, want := range map[string]string{
		"João da Silva":      "Joao_da_Silva",
		"André Müller":       "Andre_Muller",
		"Orçamento 2026/10":  "Orcamento_2026_10",
		"João":               "Joao",
		"Çédille Ñoño":       "Cedille_Nono",
		"  espaços  extras ": "_espacos_extras_",
	} {
		if got := safeFileNamePart(value); got != want {
			t.Errorf("safeFileNamePart(%q)=%q, want %q", value, got, want)
		}
	}
	if got := rfc5987Value("João_Silva.pdf"); got != "Jo%C3%A3o_Silva.pdf" {
		t.Errorf("rfc5987Value=%q", got)
	}
	if got := fileNamePartUTF8("João da Silva!"); got != "João_da_Silva_" {
		t.Errorf("fileNamePartUTF8=%q", got)
	}
}

func TestBudgetPDFRequiresTeamAndUsesBudgetFromRLS(t *testing.T) {
	var budgetReadToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"staff-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"staff-1","tipo":"TECNICO"}]`)
		case "/rest/v1/budgets":
			budgetReadToken = r.Header.Get("Authorization")
			_, _ = io.WriteString(w, `[{"id":"11111111-1111-4111-8111-111111111111","numero":"2026-0042","cliente_id":"customer-1","data":"2026-10-03","validade":"2026-10-18","tipo_servico":"Limpeza de Ar","valor_mao_obra":250,"valor_material":20,"valor_total":270,"status":"ENVIADO","descricao":"{\"clientName\":\"João Silva\",\"clientPhone\":\"5527999999999\",\"clientAddress\":\"Vitória\",\"equipmentName\":\"LG Inverter\",\"items\":[{\"id\":\"i1\",\"description\":\"Limpeza de serpentina\",\"quantity\":1,\"unitPrice\":270,\"totalPrice\":270,\"category\":\"servico\"}],\"warrantyTerms\":\"90 dias\"}"}]`)
		case technicianSettingsPath:
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/orcamento-pdf", strings.NewReader(`{"budget_id":"11111111-1111-4111-8111-111111111111"}`))
	request.Header.Set("Authorization", "Bearer staff-token")
	response := httptest.NewRecorder()
	BudgetPDFHandler{Supabase: client}.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(response.Body.String(), "%PDF-") {
		t.Fatalf("status=%d headers=%v body=%q", response.Code, response.Header(), response.Body.String()[:min(len(response.Body.String()), 40)])
	}
	if budgetReadToken != "Bearer staff-token" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("budget read token=%q cache=%q", budgetReadToken, response.Header().Get("Cache-Control"))
	}
}

func TestBudgetPDFRejectsCustomer(t *testing.T) {
	// F-07: a customer is no longer blanket-forbidden; a budget that is not
	// theirs (or not visible to them) answers 404, never 403.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"customer-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"customer-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/budgets":
			_, _ = io.WriteString(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/orcamento-pdf", strings.NewReader(`{"budget_id":"11111111-1111-4111-8111-111111111111"}`))
	request.Header.Set("Authorization", "Bearer customer-token")
	response := httptest.NewRecorder()
	BudgetPDFHandler{Supabase: client}.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

// F-07: the owning customer downloads their own budget PDF.
func TestBudgetPDFAllowsOwnerCustomer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"customer-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"customer-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/budgets":
			_, _ = io.WriteString(w, `[{"id":"11111111-1111-4111-8111-111111111111","numero":"2026-0042","cliente_id":"customer-1","data":"2026-10-03","validade":"2026-10-18","tipo_servico":"Limpeza de Ar","valor_mao_obra":250,"valor_material":20,"valor_total":270,"status":"ENVIADO","descricao":"{\"clientName\":\"João Silva\",\"clientPhone\":\"5527999999999\",\"clientAddress\":\"Vitória\",\"equipmentName\":\"LG Inverter\",\"items\":[{\"id\":\"i1\",\"description\":\"Limpeza de serpentina\",\"quantity\":1,\"unitPrice\":270,\"totalPrice\":270,\"category\":\"servico\"}],\"warrantyTerms\":\"90 dias\"}"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1"}]`)
		case technicianSettingsPath:
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/orcamento-pdf", strings.NewReader(`{"budget_id":"11111111-1111-4111-8111-111111111111"}`))
	request.Header.Set("Authorization", "Bearer customer-token")
	response := httptest.NewRecorder()
	BudgetPDFHandler{Supabase: client}.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.HasPrefix(response.Body.String(), "%PDF-") {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String()[:min(len(response.Body.String()), 40)])
	}
}

// F-07: a customer asking for someone else's budget gets 404, not the PDF.
func TestBudgetPDFRejectsNonOwnerCustomer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/user":
			_, _ = io.WriteString(w, `{"id":"customer-1"}`)
		case "/rest/v1/profiles":
			_, _ = io.WriteString(w, `[{"id":"customer-1","tipo":"CLIENTE"}]`)
		case "/rest/v1/budgets":
			_, _ = io.WriteString(w, `[{"id":"11111111-1111-4111-8111-111111111111","numero":"2026-0042","cliente_id":"customer-2","data":"2026-10-03","validade":"2026-10-18","tipo_servico":"Limpeza de Ar","valor_total":270,"status":"ENVIADO","descricao":"{\"clientName\":\"Outra Pessoa\",\"items\":[]}"}]`)
		case "/rest/v1/customers":
			_, _ = io.WriteString(w, `[{"id":"customer-1"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/orcamento-pdf", strings.NewReader(`{"budget_id":"11111111-1111-4111-8111-111111111111"}`))
	request.Header.Set("Authorization", "Bearer customer-token")
	response := httptest.NewRecorder()
	BudgetPDFHandler{Supabase: client}.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
