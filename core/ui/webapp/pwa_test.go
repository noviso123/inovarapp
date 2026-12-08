package webapp

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/png"
	"io/fs"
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

// TestServedManifestIsPublicManifest trava a L-04: o manifest servido em
// produção é o público (public/manifest.webmanifest), copiado por cima do
// gerado em memória pelo copyPublicAssets — então é o arquivo público que
// precisa ser validado, não só o gerado em memória. Exige ícone 180, SVG,
// screenshots narrow/wide e categories, e que cada /web/* referenciado
// exista na fonte única de assets (core/ui/webapp/static/web/).
func TestServedManifestIsPublicManifest(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	raw, err := os.ReadFile(filepath.Join(root, "public", "manifest.webmanifest"))
	if err != nil {
		t.Fatalf("read public manifest: %v", err)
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
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
		Screenshots []struct {
			Src        string `json:"src"`
			Sizes      string `json:"sizes"`
			FormFactor string `json:"form_factor"`
		} `json:"screenshots"`
		Categories []string `json:"categories"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("public manifest is not valid JSON: %v", err)
	}
	if manifest.Name != "InovarApp • Inovar Refrigeração" || manifest.ShortName != "InovarApp" || manifest.Display != "standalone" || manifest.StartURL != "/" || manifest.Theme != "#0B2D4E" || manifest.Background != "#0B2D4E" {
		t.Fatalf("public manifest=%#v", manifest)
	}
	wantIcons := map[string]bool{"192x192": false, "512x512": false, "180x180": false, "any": false}
	for _, icon := range manifest.Icons {
		if icon.Sizes == "512x512" && icon.Purpose == "maskable" {
			wantIcons["512x512"] = true
		} else if _, ok := wantIcons[icon.Sizes]; ok {
			wantIcons[icon.Sizes] = true
		}
		if icon.Type == "image/svg+xml" && icon.Src != "/web/favicon.svg" {
			t.Errorf("SVG icon must be /web/favicon.svg, got %q", icon.Src)
		}
	}
	for sizes, found := range wantIcons {
		if !found {
			t.Errorf("public manifest missing icon %s", sizes)
		}
	}
	var narrow, wide bool
	for _, shot := range manifest.Screenshots {
		if shot.FormFactor == "narrow" && shot.Sizes == "540x720" {
			narrow = true
		}
		if shot.FormFactor == "wide" && shot.Sizes == "1280x720" {
			wide = true
		}
	}
	if !narrow || !wide {
		t.Errorf("public manifest needs narrow 540x720 and wide 1280x720 screenshots, got %#v", manifest.Screenshots)
	}
	if len(manifest.Categories) == 0 {
		t.Error("public manifest has no categories")
	}
	assets := filepath.Join(root, "core", "ui", "webapp", "static", "web")
	for _, icon := range manifest.Icons {
		if info, err := os.Stat(filepath.Join(assets, filepath.Base(icon.Src))); err != nil || info.Size() == 0 {
			t.Errorf("manifest icon %s missing from packaged assets: %v", icon.Src, err)
		}
	}
	for _, shot := range manifest.Screenshots {
		if info, err := os.Stat(filepath.Join(assets, filepath.Base(shot.Src))); err != nil || info.Size() == 0 {
			t.Errorf("manifest screenshot %s missing from packaged assets: %v", shot.Src, err)
		}
	}
}

// TestBrandBlueIsSingleConstant trava a L-07: o azul de marca tem uma
// única constante — --brand-navy no CSS e brandNavy no Go — e os azuis
// divergentes #071124 e #0b1329 não existem mais em CSS, HTML ou Go.
func TestBrandBlueIsSingleConstant(t *testing.T) {
	packaged, err := packagedWebFS()
	if err != nil {
		t.Fatalf("packaged web FS: %v", err)
	}
	css, err := fs.ReadFile(packaged, "inovar.css")
	if err != nil {
		t.Fatalf("read embedded inovar.css: %v", err)
	}
	cssText := strings.ToLower(string(css))
	if !strings.Contains(cssText, "--brand-navy: #0b2d4e;") {
		t.Error("inovar.css does not define --brand-navy: #0B2D4E in :root")
	}
	for _, dead := range []string{"#071124", "#0b1329"} {
		if strings.Contains(cssText, dead) {
			t.Errorf("inovar.css still contains divergent brand blue %s", dead)
		}
	}
	if count := strings.Count(cssText, "#0b2d4e"); count != 1 {
		t.Errorf("inovar.css has %d literal #0B2D4E occurrences, want exactly 1 (the --brand-navy definition)", count)
	}
	if !strings.Contains(string(css), "var(--brand-navy)") {
		t.Error("inovar.css never uses var(--brand-navy)")
	}
	mainGo, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	if !strings.Contains(string(mainGo), `const brandNavy = "#0B2D4E"`) {
		t.Error("main.go does not define const brandNavy")
	}
	if count := strings.Count(string(mainGo), `"#0B2D4E"`); count != 1 {
		t.Errorf("main.go has %d literal \"#0B2D4E\" occurrences, want exactly 1 (the brandNavy const)", count)
	}
	root := filepath.Join("..", "..", "..")
	for _, path := range []string{"public/downloads/index.html", "public/termos.html", "public/privacidade.html", "public/manifest.webmanifest"} {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		lower := strings.ToLower(string(body))
		for _, dead := range []string{"#071124", "#0b1329"} {
			if strings.Contains(lower, dead) {
				t.Errorf("%s still contains divergent brand blue %s", path, dead)
			}
		}
	}
}

// TestBrandPresentationIsSingleSourced trava a L-10: o chrome da UI usa
// as constantes brandName/brandCompany/brandWordmark/brandCompanyUpper
// (main.go) — nenhum literal solto de marca nos arquivos de chrome.
// (Os literais "Inovar Refrigeração" em fallbacks de perfil, mensagens de
// WhatsApp e PDFs são dados, não apresentação da marca, e ficam fora.)
func TestBrandPresentationIsSingleSourced(t *testing.T) {
	read := func(name string) string {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(body)
	}
	mainGo := read("main.go")
	for _, want := range []string{
		`brandName         = "InovarApp"`,
		`brandCompany      = "Inovar Refrigeração"`,
		`brandWordmark     = "INOVAR APP"`,
		`brandCompanyUpper = "INOVAR REFRIGERAÇÃO"`,
	} {
		if !strings.Contains(mainGo, want) {
			t.Errorf("main.go missing brand const %q", want)
		}
	}
	if count := strings.Count(mainGo, `"INOVAR APP"`); count != 1 {
		t.Errorf("main.go has %d literals \"INOVAR APP\", want exactly 1 (brandWordmark)", count)
	}
	if strings.Contains(mainGo, `"InovarApp • Inovar Refrigeração"`) {
		t.Error("main.go still has a literal \"InovarApp • Inovar Refrigeração\" (use brandName + brandCompany)")
	}
	for _, file := range []string{"auth_ui.go", "team_budgets_ui.go", "team_service_detail_ui.go", "customer_portal_ui.go"} {
		body := read(file)
		for _, literal := range []string{`"INOVAR APP"`, `"INOVAR REFRIGERAÇÃO"`, `"InovarApp • Inovar Refrigeração"`} {
			if strings.Contains(body, literal) {
				t.Errorf("%s still has literal brand string %s (use the brand consts)", file, literal)
			}
		}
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

// TestPackagedPWAAssetsFallbackWhenDiskIsStale trava o overlay de
// newPWAResources (L-04): com web/ em disco desatualizado (só inovar.css),
// um asset novo que só existe embutido (static/web) continua servido.
func TestPackagedPWAAssetsFallbackWhenDiskIsStale(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "web", "inovar.css"), []byte("body{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := newPWAResources(root)
	for _, path := range []string{"/web/inovar.css", "/web/screenshot-narrow.png", "/web/screenshot-wide.png", "/web/og-image.png"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.Len() == 0 {
			t.Errorf("asset %s status=%d bytes=%d (expected disk or embedded fallback)", path, response.Code, response.Body.Len())
		}
	}
	// O que não existe em lugar nenhum continua 404.
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/web/nao-existe.png", nil))
	if response.Code != http.StatusNotFound {
		t.Errorf("missing asset status=%d, want 404", response.Code)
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
	assertTagAttr(`<meta[^>]*property="og:image"[^>]*>`, `content="https://inovarapp.vercel.app/web/og-image.png"`)
	assertTagAttr(`<meta[^>]*name="twitter:card"[^>]*>`, `content="summary_large_image"`)
	assertTagAttr(`<meta[^>]*name="twitter:image"[^>]*>`, `content="https://inovarapp.vercel.app/web/og-image.png"`)
	assertTagAttr(`<meta[^>]*name="twitter:title"[^>]*>`, `content="InovarApp • Inovar Refrigeração"`)
	assertTagAttr(`<meta[^>]*property="og:site_name"[^>]*>`, `content="Inovar Refrigeração"`)
	assertTagAttr(`<meta[^>]*property="og:locale"[^>]*>`, `content="pt_BR"`)
	assertTagAttr(`<link[^>]*rel="canonical"[^>]*>`, `href="https://inovarapp.vercel.app/"`)
	// L-06: o favicon.ico existe em public/ mas nunca era linkado. O
	// go-app emite primeiro o link do SVG; casar pelo href do .ico.
	assertTagAttr(`<link[^>]*href="/favicon.ico"[^>]*>`, `rel="icon"`)
	assertTagAttr(`<link[^>]*rel="apple-touch-icon"[^>]*>`, `href="/web/apple-touch-icon.png"`)
	// A imagem OG precisa ter 1200×630 (summary_large_image) e ser servida.
	ogRequest := httptest.NewRequest(http.MethodGet, "/web/og-image.png", nil)
	ogResponse := httptest.NewRecorder()
	handler.ServeHTTP(ogResponse, ogRequest)
	if ogResponse.Code != http.StatusOK || ogResponse.Body.Len() == 0 {
		t.Fatalf("OG image status=%d bytes=%d", ogResponse.Code, ogResponse.Body.Len())
	}
	ogConfig, format, err := image.DecodeConfig(bytes.NewReader(ogResponse.Body.Bytes()))
	if err != nil {
		t.Fatalf("OG image is not decodable: %v", err)
	}
	if format != "png" || ogConfig.Width != 1200 || ogConfig.Height != 630 {
		t.Fatalf("OG image format=%s size=%dx%d, want png 1200x630", format, ogConfig.Width, ogConfig.Height)
	}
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
