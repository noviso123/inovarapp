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
		"app.js":                            []byte("load web/app.wasm"),
		"wasm_exec.js":                      []byte("runtime"),
		"manifest.webmanifest":              []byte("{}"),
		"app-worker.js":                     []byte("worker"),
		"web/app.wasm":                      {0x00, 0x61, 0x73, 0x6d},
		"web/inovar.css":                    []byte(":root { color: black; } body{}"),
		"web/clean-auth-query.js":           []byte("sanitize URL credentials"),
		"web/icon-192.png":                  []byte("icon"),
		"web/icon-512.png":                  []byte("icon"),
		"web/apple-touch-startup-image.png": []byte("splash"),
		"inovar-brand/INOVAR_SIGNATURE_GABRIEL.png":     []byte("signature"),
		"inovar-brand/INOVAR_SIGNATURE_GABRIEL_PDF.png": []byte("signature"),
		"downloads/index.html":                          []byte("downloads"),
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
