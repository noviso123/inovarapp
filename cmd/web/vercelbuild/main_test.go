package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestValidateExportedBundleRequiresCompleteGoShell(t *testing.T) {
	root := t.TempDir()
	files := map[string][]byte{
		"favicon.ico":                       []byte("icon"),
		"index.html":                        []byte(`<html><head><meta name="apple-mobile-web-app-capable" content="yes"><meta name="apple-mobile-web-app-status-bar-style" content="black-translucent"><meta name="apple-mobile-web-app-title" content="InovarApp"><link rel="apple-touch-startup-image" href="/web/apple-touch-startup-image.png"></head><script src="/wasm_exec.js"></script><script src="/app.js"></script><link href="/web/inovar.css"><script src="/web/clean-auth-query.js"></script></html>`),
		"app.css":                           []byte("body{}"),
		"app.js":                            []byte(`load web/app.wasm; requestIdleCallback(startWasm, { timeout: 1500 }); "pointerdown"`),
		"wasm_exec.js":                      []byte("runtime"),
		"manifest.webmanifest":              []byte(`{"icons":[{"src":"/web/icon-192.png","sizes":"192x192","type":"image/png"},{"src":"/web/apple-touch-icon.png","sizes":"180x180","type":"image/png"},{"src":"/web/favicon.svg","sizes":"any","type":"image/svg+xml"}],"screenshots":[{"src":"/web/screenshot-narrow.png","sizes":"540x720","form_factor":"narrow"},{"src":"/web/screenshot-wide.png","sizes":"1280x720","form_factor":"wide"}],"categories":["business"]}`),
		"app-worker.js":                     []byte("worker"),
		"web/app.wasm":                      {0x00, 0x61, 0x73, 0x6d},
		"web/inovar.css":                    []byte(":root { color: black; } body{}"),
		"web/clean-auth-query.js":           []byte("sanitize URL credentials"),
		"web/icon-192.png":                  []byte("icon"),
		"web/icon-512.png":                  []byte("icon"),
		"web/og-image.png":                  []byte("og"),
		"web/screenshot-narrow.png":         []byte("shot"),
		"web/screenshot-wide.png":           []byte("shot"),
		"web/apple-touch-startup-image.png": []byte("splash"),
		"inovar-brand/INOVAR_SIGNATURE_GABRIEL.png":     []byte("signature"),
		"inovar-brand/INOVAR_SIGNATURE_GABRIEL_PDF.png": []byte("signature"),
		"downloads/index.html":                          []byte("downloads"),
		"robots.txt":                                    []byte("User-agent: *"),
		"sitemap.xml":                                   []byte("<urlset"),
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateExportedBundle(root); err != nil {
		t.Fatalf("valid bundle rejected: %v", err)
	}
	cssPath := filepath.Join(root, "web", "inovar.css")
	if err := os.WriteFile(cssPath, []byte("Warning: truncated output\n:root { color: black; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateExportedBundle(root); err == nil {
		t.Fatal("truncated stylesheet accepted")
	}
	if err := os.WriteFile(cssPath, files["web/inovar.css"], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.js"), []byte("react-dom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateExportedBundle(root); err == nil {
		t.Fatal("React runtime marker accepted in Go-only frontend bundle")
	}
}

func TestCopyPublicAssetsIncludesBrandAndDownloadAssets(t *testing.T) {
	root := t.TempDir()
	output := filepath.Join(root, "dist")
	files := map[string][]byte{
		"favicon.ico": []byte("icon"),
		"inovar-brand/INOVAR_SIGNATURE_GABRIEL.png": []byte("signature"),
		"downloads/index.html":                      []byte("downloads"),
		"downloads/InovarApp-Android.apk":           []byte("apk"),
	}
	for name, content := range files {
		path := filepath.Join(root, "public", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyPublicAssets(root, output); err != nil {
		t.Fatalf("copy public assets: %v", err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(output, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("read copied asset %s: %v", name, err)
		}
		if string(got) != string(want) {
			t.Errorf("asset %s = %q, want %q", name, got, want)
		}
	}
}

func TestInjectAppleMetaTagsInsertsOnceBeforeHeadClose(t *testing.T) {
	root := t.TempDir()
	indexPath := filepath.Join(root, "index.html")
	original := "<html><head><title>x</title></head><body></body></html>"
	if err := os.WriteFile(indexPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := injectAppleMetaTags(root); err != nil {
		t.Fatalf("inject Apple meta tags: %v", err)
	}
	injected, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`apple-mobile-web-app-capable`,
		`apple-mobile-web-app-status-bar-style`,
		`apple-mobile-web-app-title`,
		`/web/apple-touch-startup-image.png`,
	} {
		if !strings.Contains(string(injected), want) {
			t.Errorf("injected HTML missing %q", want)
		}
	}
	if strings.Index(string(injected), "apple-mobile-web-app-capable") > strings.Index(string(injected), "</head>") {
		t.Error("Apple meta tags were not inserted before </head>")
	}
	// Segunda injeção não duplica.
	if err := injectAppleMetaTags(root); err != nil {
		t.Fatalf("second inject Apple meta tags: %v", err)
	}
	again, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(again), "apple-mobile-web-app-capable") != 1 {
		t.Error("Apple meta tags duplicated on second injection")
	}
}

// TestPublicSEODiscoveryFiles trava a L-05: robots.txt e sitemap.xml
// existem em public/ (copiados para a raiz do deploy) e as páginas
// estáticas carregam description, OG/Twitter e canonical absolutos.
func TestPublicSEODiscoveryFiles(t *testing.T) {
	root := filepath.Join("..", "..", "..", "public")
	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("read public/%s: %v", name, err)
		}
		return string(content)
	}
	robots := read("robots.txt")
	if !strings.Contains(robots, "Sitemap: https://inovarapp.vercel.app/sitemap.xml") {
		t.Errorf("robots.txt missing absolute sitemap URL: %q", robots)
	}
	sitemap := read("sitemap.xml")
	for _, loc := range []string{
		"https://inovarapp.vercel.app/",
		"https://inovarapp.vercel.app/downloads/",
		"https://inovarapp.vercel.app/termos.html",
		"https://inovarapp.vercel.app/privacidade.html",
	} {
		if !strings.Contains(sitemap, "<loc>"+loc+"</loc>") {
			t.Errorf("sitemap.xml missing <loc>%s</loc>", loc)
		}
	}
	for _, page := range []string{"termos.html", "privacidade.html", "downloads/index.html"} {
		body := read(page)
		for _, want := range []string{
			`name="description"`,
			`property="og:title"`,
			`property="og:description"`,
			`property="og:url"`,
			`content="https://inovarapp.vercel.app/web/og-image.png"`,
			`property="og:site_name"`,
			`name="twitter:card"`,
			`name="twitter:image"`,
			`rel="canonical"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("public/%s missing %q", page, want)
			}
		}
	}
}

// TestPublicHasNoDuplicatedPackagedIcons trava a L-08: os ícones da PWA
// têm uma única fonte (core/ui/webapp/static/web) copiada pelo build —
// public/ não pode voltar a duplicá-los (nada referencia /icon-*.png na
// raiz; tudo usa /web/*).
func TestPublicHasNoDuplicatedPackagedIcons(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	for _, name := range []string{"icon-192.png", "icon-512.png", "icon-512-maskable.png", "apple-touch-icon.png", "favicon.svg"} {
		if _, err := os.Stat(filepath.Join(root, "public", name)); !os.IsNotExist(err) {
			t.Errorf("public/%s duplicates the single icon source in core/ui/webapp/static/web", name)
		}
	}
	for _, name := range []string{"icon-192.png", "icon-512.png", "icon-512-maskable.png", "apple-touch-icon.png", "favicon.svg", "og-image.png", "screenshot-narrow.png", "screenshot-wide.png"} {
		if info, err := os.Stat(filepath.Join(root, "core", "ui", "webapp", "static", "web", name)); err != nil || info.Size() == 0 {
			t.Errorf("single icon source core/ui/webapp/static/web/%s missing: %v", name, err)
		}
	}
}

// TestCopyPackagedWebAssetsCopiesSingleSource prova que o build copia a
// fonte única de ícones byte a byte para web/.
func TestCopyPackagedWebAssetsCopiesSingleSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "core", "ui", "webapp", "static", "web")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	icon := []byte("fake-icon-bytes")
	if err := os.WriteFile(filepath.Join(source, "icon-192.png"), icon, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyPackagedWebAssets(root, filepath.Join(root, "web", "app.wasm")); err != nil {
		t.Fatalf("copy packaged web assets: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "web", "icon-192.png"))
	if err != nil {
		t.Fatalf("read copied icon: %v", err)
	}
	if string(got) != string(icon) {
		t.Errorf("copied icon = %q, want %q", got, icon)
	}
}

// TestMinifyFrontendCSSReducesStylesheet trava a O-13: o build minifica
// web/inovar.css com o esbuild e o resultado continua válido (prefixo
// :root, sem marcador de truncamento) e menor que o original.
func TestMinifyFrontendCSSReducesStylesheet(t *testing.T) {
	esbuild, err := filepath.Abs(filepath.Join("..", "..", "..", "node_modules", ".bin", "esbuild"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(esbuild); err != nil {
		t.Skip("esbuild binary not available (run npm ci)")
	}
	root := t.TempDir()
	binDir := filepath.Join(root, "node_modules", ".bin")
	webDir := filepath.Join(root, "web")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// O binário .bin/esbuild resolve ../esbuild/bin/esbuild relativo ao
	// próprio diretório: linkar o pacote inteiro, não só o binário.
	repoModules, err := filepath.Abs(filepath.Join("..", "..", "..", "node_modules"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repoModules, "esbuild"), filepath.Join(root, "node_modules", "esbuild")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repoModules, ".bin", "esbuild"), filepath.Join(binDir, "esbuild")); err != nil {
		t.Fatal(err)
	}
	original := ":root {\n  --brand-navy: #0B2D4E;\n  color-scheme: light;\n}\n\n/* comentário removido */\nbody {\n  margin: 0;\n  background: var(--brand-navy);\n}\n"
	if err := os.WriteFile(filepath.Join(webDir, "inovar.css"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := minifyFrontendCSS(root); err != nil {
		t.Fatalf("minify: %v", err)
	}
	minified, err := os.ReadFile(filepath.Join(webDir, "inovar.css"))
	if err != nil {
		t.Fatal(err)
	}
	if len(minified) >= len(original) {
		t.Errorf("minified CSS %d bytes, want < %d (original)", len(minified), len(original))
	}
	if !strings.HasPrefix(string(minified), ":root{") || strings.Contains(string(minified), "comentário") {
		t.Errorf("minified CSS invalid: %q", minified)
	}
}

// TestDeferWasmLoadDelaysWasmPastFirstPaint trava a O-03: o app.js
// exportado agenda o WASM para o primeiro idle (até 1500 ms) ou a
// primeira interação, sem chamá-lo de imediato no top level; sem a
// âncora exata o build deve falhar em vez de publicar.
func TestDeferWasmLoadDelaysWasmPastFirstPaint(t *testing.T) {
	root := t.TempDir()
	original := "goappInitServiceWorker();\ngoappInitWebAssembly();\n\nasync function goappInitWebAssembly() {}\n"
	if err := os.WriteFile(filepath.Join(root, "app.js"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := deferWasmLoad(root); err != nil {
		t.Fatalf("defer WASM load: %v", err)
	}
	deferred, err := os.ReadFile(filepath.Join(root, "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"requestIdleCallback(startWasm, { timeout: 1500 })",
		`"pointerdown"`, `"keydown"`, `"touchstart"`,
		"setTimeout(startWasm, 300)",
	} {
		if !strings.Contains(string(deferred), want) {
			t.Errorf("deferred app.js missing %q", want)
		}
	}
	if strings.Count(string(deferred), "goappInitWebAssembly();") != 1 {
		t.Errorf("deferred app.js must call goappInitWebAssembly() exactly once (inside startWasm)")
	}
	// Sem a âncora, falha.
	if err := os.WriteFile(filepath.Join(root, "app.js"), []byte("\ngoappInitWebAssembly();\n\ngoappInitWebAssembly();\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := deferWasmLoad(root); err == nil {
		t.Error("deferWasmLoad accepted an app.js with a duplicated anchor")
	}
}

func TestWasmBuildEnvironmentOverridesExistingTargetValues(t *testing.T) {
	environment := wasmBuildEnvironment([]string{"PATH=bin", "GOOS=windows", "GOARCH=amd64", "OTHER=value"})
	var goos, goarch int
	for _, entry := range environment {
		if entry == "GOOS=js" {
			goos++
		}
		if entry == "GOARCH=wasm" {
			goarch++
		}
		if entry == "GOOS=windows" || entry == "GOARCH=amd64" {
			t.Fatalf("stale target environment retained: %q", entry)
		}
	}
	if goos != 1 || goarch != 1 {
		t.Fatalf("expected one js/wasm target, got environment %#v", environment)
	}
}

// TestGoModVersionHasPinnedChecksum impõe o alinhamento de versão única do
// Go (P2-3): a versão do go.mod é a fonte única e o script de build
// (scripts/vercel-go-toolchain.mjs) precisa ter o checksum SHA256 oficial
// fixado para ela, como fallback quando a lista oficial do Go Team não
// responde. Se a versão do go.mod mudar sem atualizar PINNED_SHA256, o
// build da Vercel falha com erro claro em vez de baixar sem verificação.
func TestGoModVersionHasPinnedChecksum(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	goMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	versionMatch := regexp.MustCompile(`(?m)^go\s+(\d+\.\d+\.\d+)$`).FindSubmatch(goMod)
	if versionMatch == nil {
		t.Fatal("go.mod does not declare a pinned go x.y.z version")
	}
	version := string(versionMatch[1])

	toolchain, err := os.ReadFile(filepath.Join(root, "scripts", "vercel-go-toolchain.mjs"))
	if err != nil {
		t.Fatalf("read vercel-go-toolchain.mjs: %v", err)
	}
	key := "'go" + version + "': {"
	if !strings.Contains(string(toolchain), key) {
		t.Fatalf("PINNED_SHA256 in scripts/vercel-go-toolchain.mjs has no entry for go%s "+
			"(go.mod version); update the pinned official SHA256 values when changing the Go version", version)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		filename := "'go" + version + ".linux-" + arch + ".tar.gz':"
		if !strings.Contains(string(toolchain), filename) {
			t.Fatalf("PINNED_SHA256 has no checksum for %s", filename)
		}
	}
}
