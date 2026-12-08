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
	var healthBody map[string]string
	if err := json.Unmarshal(health.Body.Bytes(), &healthBody); err != nil {
		t.Fatalf("GET /api/health não retornou JSON válido: %v", err)
	}
	if healthBody["status"] != "ok" {
		t.Fatalf("GET /api/health body=%v", healthBody)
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
