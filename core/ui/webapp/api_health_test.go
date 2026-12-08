package webapp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Os endpoints de observabilidade não dependem do Supabase: sem nenhuma
// credencial configurada, /api/health e /api/version continuam
// respondendo 200 com JSON válido.
func TestAPIHealthAndVersionWithoutSupabase(t *testing.T) {
	t.Setenv("SUPABASE_URL", "")
	t.Setenv("VITE_SUPABASE_URL", "")
	t.Setenv("SUPABASE_ANON_KEY", "")
	t.Setenv("SUPABASE_PUBLISHABLE_KEY", "")
	t.Setenv("VITE_SUPABASE_ANON_KEY", "")
	t.Setenv("SUPABASE_SERVICE_ROLE_KEY", "")
	t.Setenv("SUPABASE_SECRET_KEY", "")
	t.Setenv("VERCEL_GIT_COMMIT_SHA", "")

	handler := NewAPIHandler()

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("GET /api/health status=%d body=%q", health.Code, health.Body.String())
	}
	var healthBody struct {
		Status   string `json:"status"`
		Database string `json:"database"`
		WhatsApp string `json:"whatsapp"`
		Cron     string `json:"cron"`
		Push     struct {
			Android string `json:"android"`
			IOS     string `json:"ios"`
			Web     string `json:"web"`
		} `json:"push"`
	}
	if err := json.Unmarshal(health.Body.Bytes(), &healthBody); err != nil {
		t.Fatalf("GET /api/health não retornou JSON válido: %v", err)
	}
	if healthBody.Status != "ok" {
		t.Fatalf("GET /api/health body=%v", healthBody)
	}
	// O-20: sem credenciais de push, as três plataformas são "disabled".
	for platform, state := range map[string]string{"android": healthBody.Push.Android, "ios": healthBody.Push.IOS, "web": healthBody.Push.Web} {
		if state != "disabled" {
			t.Errorf("push %s=%q without credentials, want disabled", platform, state)
		}
	}
	// O-27: sem nenhuma integração configurada, tudo é "disabled".
	for name, state := range map[string]string{"database": healthBody.Database, "whatsapp": healthBody.WhatsApp, "cron": healthBody.Cron} {
		if state != "disabled" {
			t.Errorf("health %s=%q without configuration, want disabled", name, state)
		}
	}

	version := httptest.NewRecorder()
	handler.ServeHTTP(version, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if version.Code != http.StatusOK {
		t.Fatalf("GET /api/version status=%d body=%q", version.Code, version.Body.String())
	}
	var versionBody map[string]any
	if err := json.Unmarshal(version.Body.Bytes(), &versionBody); err != nil {
		t.Fatalf("GET /api/version não retornou JSON válido: %v", err)
	}
	if versionBody["version"] == nil || versionBody["version"] == "" {
		t.Fatalf("GET /api/version sem version: %v", versionBody)
	}
	// Sem VERCEL_GIT_COMMIT_SHA, nenhum SHA é inventado: o campo é omitido.
	if _, ok := versionBody["commit"]; ok {
		t.Fatalf("GET /api/version inventou commit sem VERCEL_GIT_COMMIT_SHA: %v", versionBody)
	}

	for _, path := range []string{"/api/health", "/api/version"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, nil))
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s status=%d, want %d", path, recorder.Code, http.StatusMethodNotAllowed)
		}
	}
}

func TestAPIVersionReportsVercelCommitWhenAvailable(t *testing.T) {
	t.Setenv("VERCEL_GIT_COMMIT_SHA", "abc123def456")
	handler := NewAPIHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/version status=%d body=%q", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["commit"] != "abc123def456" {
		t.Fatalf("GET /api/version commit=%v, want abc123def456", body["commit"])
	}
}

// TestAPIHealthProbesDatabaseWhatsAppAndCron trava a O-27: com as
// integrações configuradas, o health sonda o banco (Supabase /auth/v1/health)
// e o WhatsApp (/healthz) e reporta ok/unreachable; o cron só reporta
// configured (não há como verificar os jobs pg_cron a partir daqui).
func TestAPIHealthProbesDatabaseWhatsAppAndCron(t *testing.T) {
	supabase := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/health" {
			t.Errorf("supabase probe path=%s, want /auth/v1/health", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer supabase.Close()
	whatsapp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("whatsapp probe path=%s, want /healthz", r.URL.Path)
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer whatsapp.Close()

	t.Setenv("SUPABASE_URL", supabase.URL)
	t.Setenv("VITE_SUPABASE_URL", "")
	t.Setenv("SUPABASE_ANON_KEY", "test-anon")
	t.Setenv("WHATSAPP_OWN_URL", whatsapp.URL)
	t.Setenv("CRON_SECRET", "test-secret")

	handler := NewAPIHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/health status=%d body=%q", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Status   string `json:"status"`
		Database string `json:"database"`
		WhatsApp string `json:"whatsapp"`
		Cron     string `json:"cron"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "ok" || body.Database != "ok" || body.WhatsApp != "unreachable" || body.Cron != "configured" {
		t.Fatalf("health=%+v, want status ok, database ok, whatsapp unreachable, cron configured", body)
	}
}
