package webapp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestGoAppPWAProvidesLocalManifestIconsAndOfflineShell(t *testing.T) {
	registerAppRoutes()
	handler := newAppHandler()
	manifestRequest := httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil)
	manifestResponse := httptest.NewRecorder()
	handler.ServeHTTP(manifestResponse, manifestRequest)
	if manifestResponse.Code != http.StatusOK || !strings.Contains(manifestResponse.Header().Get("Content-Type"), "manifest+json") {
		t.Fatalf("manifest status=%d type=%q", manifestResponse.Code, manifestResponse.Header().Get("Content-Type"))
	}
	var manifest struct {
		Name       string `json:"name"`
		ShortName  string `json:"short_name"`
		Display    string `json:"display"`
		StartURL   string `json:"start_url"`
		Theme      string `json:"theme_color"`
		Background string `json:"background_color"`
		Icons      []struct {
			Src     string `json:"src"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(manifestResponse.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "InovarApp • Inovar Refrigeração" || manifest.ShortName != "InovarApp" || manifest.Display != "standalone" || manifest.StartURL != "/" || manifest.Theme != "#0B2D4E" || manifest.Background != "#0B2D4E" {
		t.Fatalf("PWA manifest=%#v", manifest)
	}
	for _, want := range []string{"/web/icon-192.png", "/web/icon-512.png", "/web/favicon.svg"} {
		found := false
		for _, icon := range manifest.Icons {
			if icon.Src == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("manifest missing local icon %q: %#v", want, manifest.Icons)
		}
	}
	for _, path := range []string{"/web/icon-192.png", "/web/icon-512.png", "/web/favicon.svg", "/web/apple-touch-icon.png", "/web/inovar.css"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || response.Body.Len() == 0 {
			t.Errorf("PWA asset %s status=%d bytes=%d", path, response.Code, response.Body.Len())
		}
	}
	workerRequest := httptest.NewRequest(http.MethodGet, "/app-worker.js", nil)
	workerResponse := httptest.NewRecorder()
	handler.ServeHTTP(workerResponse, workerRequest)
	worker := workerResponse.Body.String()
	for _, resource := range []string{"/web/app.wasm", "/web/inovar.css", "/web/clean-auth-query.js", "/web/icon-192.png", "/web/icon-512.png", "/web/apple-touch-icon.png", "/web/favicon.svg"} {
		if !strings.Contains(worker, resource) {
			t.Errorf("offline worker does not precache %s", resource)
		}
	}
	if strings.Contains(worker, "/api/") || strings.Contains(worker, "cache.put(") {
		t.Fatal("offline worker must not persist API responses or customer data")
	}
	// O go-app já pré-caching /web/app.wasm por padrão: listá-lo também
	// em CacheableResources duplicava a entrada no worker (O9).
	if count := strings.Count(worker, "/web/app.wasm"); count != 1 {
		t.Errorf("offline worker lists /web/app.wasm %d times, want exactly 1", count)
	}
	rootRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	rootResponse := httptest.NewRecorder()
	handler.ServeHTTP(rootResponse, rootRequest)
	if rootResponse.Code != http.StatusOK || !strings.Contains(rootResponse.Body.String(), `/manifest.webmanifest`) || !strings.Contains(rootResponse.Body.String(), `/app.js`) {
		t.Fatalf("Go PWA shell status=%d body missing runtime elements", rootResponse.Code)
	}
}

func TestPWAResourceHandlerCannotReadOutsideWebDirectory(t *testing.T) {
	root := t.TempDir()
	webRoot := filepath.Join(root, "web")
	if err := os.MkdirAll(webRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("PRIVATE_TEST_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webRoot, "inovar.css"), []byte("body{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := newPWAResources(root)

	for _, path := range []string{"/web/inovar.css", "/web/../.env", "/web/%2e%2e/.env"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if strings.Contains(response.Body.String(), "PRIVATE_TEST_SECRET") {
			t.Fatalf("resource handler exposed a file outside web directory via %s", path)
		}
		if path == "/web/inovar.css" && (response.Code != http.StatusOK || response.Body.String() != "body{}") {
			t.Fatalf("web asset status=%d body=%q", response.Code, response.Body.String())
		}
	}
}

func TestPackagedPWAAssetsFallbackOutsideWorkspace(t *testing.T) {
	handler := newPWAResources(t.TempDir())
	for _, path := range []string{"/web/inovar.css", "/web/icon-192.png"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.Len() == 0 {
			t.Errorf("embedded asset %s status=%d bytes=%d", path, response.Code, response.Body.Len())
		}
	}
}

func TestServerListenAddressSupportsAssignedPort(t *testing.T) {
	t.Setenv("PORT", "8787")
	if got := serverListenAddress(); got != ":8787" {
		t.Fatalf("listen address=%q", got)
	}
	t.Setenv("PORT", ":9123")
	if got := serverListenAddress(); got != ":9123" {
		t.Fatalf("listen address=%q", got)
	}
}

func TestFrontendVersionChangesWhenBundleChanges(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "web")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(directory, "app.wasm")
	if err := os.WriteFile(wasm, []byte("first bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := frontendAssetVersion(root, "same-release-label")
	if first != frontendAssetVersion(root, "same-release-label") {
		t.Fatal("version must be stable for identical assets")
	}
	if err := os.WriteFile(wasm, []byte("updated bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	if first == frontendAssetVersion(root, "same-release-label") {
		t.Fatal("changed WASM must invalidate the offline cache")
	}
}

// TestRootHTMLIncludesVercelAnalyticsAndSpeedInsights trava o O8: os
// scripts do Web Analytics e do Speed Insights são emitidos no HTML da
// raiz com defer, via RawHeaders (não via Scripts — Scripts entram no
// pré-cache do worker e, com os produtos desabilitados, o 404 quebraria
// a instalação do service worker). Eles só coletam dados depois de
// habilitados nas Settings do projeto Vercel (ação no painel); sem isso,
// os caminhos respondem 404 no deploy.
func TestRootHTMLIncludesVercelAnalyticsAndSpeedInsights(t *testing.T) {
	registerAppRoutes()
	handler := newAppHandler()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("root status=%d", response.Code)
	}
	body := response.Body.String()
	for _, script := range []string{"/_vercel/insights/script.js", "/_vercel/speed-insights/script.js"} {
		re := regexp.MustCompile(`<script[^>]*src="` + regexp.QuoteMeta(script) + `"[^>]*>`)
		tag := re.FindString(body)
		if tag == "" {
			t.Errorf("root HTML missing script %s", script)
			continue
		}
		if !strings.Contains(tag, "defer") {
			t.Errorf("script %s must load deferred: %q", script, tag)
		}
	}
	// Os scripts da Vercel NÃO podem estar no pré-cache do worker.
	workerRequest := httptest.NewRequest(http.MethodGet, "/app-worker.js", nil)
	workerResponse := httptest.NewRecorder()
	handler.ServeHTTP(workerResponse, workerRequest)
	if strings.Contains(workerResponse.Body.String(), "/_vercel/") {
		t.Error("offline worker must not precache Vercel analytics scripts (404 while disabled would break worker install)")
	}
}

// TestGoAppSEOTagsProvideRealURLsAndOrganizationJSONLD trava a correção da
// logo (L-01): og:url e og:image ficavam literalmente "https://" porque o
// Handler não preenchia Domain nem Image. Também trava o JSON-LD da
// organização e o apple-touch-icon 180×180 opaco.
func TestGoAppSEOTagsProvideRealURLsAndOrganizationJSONLD(t *testing.T) {
	registerAppRoutes()
	handler := newAppHandler()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("root status=%d", response.Code)
	}
	body := response.Body.String()
	// O encoder do go-app emite os atributos da meta em ordem aleatória
	// (iteração de map do Go): localizar a tag pela property/rel e só
	// então conferir o content/href, em vez de casar a tag inteira.
	assertTagAttr := func(tagPattern, wantAttr string) {
		t.Helper()
		re := regexp.MustCompile(tagPattern)
		tag := re.FindString(body)
		if tag == "" {
			t.Errorf("root HTML missing tag matching %q", tagPattern)
			return
		}
		if !strings.Contains(tag, wantAttr) {
			t.Errorf("tag %q missing %q", tag, wantAttr)
		}
	}
	assertTagAttr(`<meta[^>]*property="og:url"[^>]*>`, `content="https://inovarapp.vercel.app"`)
	assertTagAttr(`<meta[^>]*property="og:image"[^>]*>`, `content="https://inovarapp.vercel.app/web/icon-512.png"`)
	assertTagAttr(`<link[^>]*rel="apple-touch-icon"[^>]*>`, `href="/web/apple-touch-icon.png"`)
	for _, want := range []string{
		`<script type="application/ld+json">`,
		`"@type":"Organization"`,
		`"name":"Inovar Refrigeração"`,
		`"logo":"https://inovarapp.vercel.app/web/icon-512.png"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("root HTML missing %q", want)
		}
	}
	if strings.Contains(body, `content="https://"`) {
		t.Error("root HTML still contains a bare https:// OG URL")
	}
	// O ícone maskable dedicado precisa estar no pré-cache do worker.
	workerRequest := httptest.NewRequest(http.MethodGet, "/app-worker.js", nil)
	workerResponse := httptest.NewRecorder()
	handler.ServeHTTP(workerResponse, workerRequest)
	if !strings.Contains(workerResponse.Body.String(), "/web/icon-512-maskable.png") {
		t.Error("offline worker does not precache /web/icon-512-maskable.png")
	}
}
