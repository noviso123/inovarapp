// Command vercelbuild creates the shared Go/WASM frontend bundle for Vercel's
// static output directory. The existing Vercel API functions remain separate
// serverless handlers and are routed through api/go.go.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"inovarapp/core/ui/webapp"
)

func main() {
	root, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	wasmPath := filepath.Join(root, "web", "app.wasm")
	// Do not let a previous local or cached build shadow the current embedded
	// CSS and PWA assets during ExportStatic. Only app.wasm is generated here.
	if err := os.RemoveAll(filepath.Dir(wasmPath)); err != nil {
		log.Fatalf("clear stale web build assets: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(wasmPath), 0o755); err != nil {
		log.Fatal(err)
	}
	// The builder may receive an incomplete Git checkout. Vercel records the
	// release commit separately; Go must not require Git metadata to compile.
	// Go's content-addressed cache also tracks embedded assets, so avoid -a.
	// O build WASM usa as flags mínimas de tamanho (O-01, medido 2026-12-08):
	// -trimpath, -ldflags=-s -w. O binário resultante tem 20.748.125 bytes
	// (gzip -9: 4.824.965 bytes — o tamanho que a Vercel de fato transfere,
	// pois ela comprime a resposta). O build js/wasm NÃO embute os assets
	// de static/web (pwa_assets_wasm.go retorna nil), então não há
	// gordura de assets embutidos para cortar.
	// Tentativas de redução registradas (não adotadas):
	// - TinyGo 0.36.0: exige Go 1.19–1.24 e o repo fixa Go 1.26.0
	//   (go.mod); além disso o TinyGo emite sua própria ABI WASM com
	//   wasm_exec.js próprio, incompatível com o loader do go-app
	//   (app.js usa a classe Go oficial) — o app não iniciaria sem
	//   trocar o loader, o que não é provável sem navegador.
	// - wasm-opt -Oz (Binaryen 123): falha com "error validating input"
	//   no binário gerado pelo Go 1.26 — não adotado.
	// O que resta seria dividir o app em módulos ou remover dependências
	// (reescrita — fora de escopo); o ganho prático veio da O-03 (lazy
	// load: o WASM sai do caminho crítico do primeiro paint).
	command := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", wasmPath, "./cmd/web")
	command.Dir = root
	command.Env = wasmBuildEnvironment(os.Environ())
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		log.Fatalf("compile Go frontend to WebAssembly: %v", err)
	}
	if err := copyPackagedWebAssets(root, wasmPath); err != nil {
		log.Fatalf("prepare current PWA assets: %v", err)
	}
	// Minificar o CSS antes do ExportStatic, para que web/ e dist-go/web/
	// recebam a versão minificada (O-13).
	if err := minifyFrontendCSS(root); err != nil {
		log.Fatalf("minify frontend stylesheet: %v", err)
	}

	output := os.Getenv("VERCEL_OUTPUT_DIR")
	if output == "" {
		output = filepath.Join(root, "dist-go")
	}
	if err := webapp.ExportStatic(output); err != nil {
		log.Fatalf("export Go frontend for Vercel: %v", err)
	}
	if err := copyPublicAssets(root, output); err != nil {
		log.Fatalf("copy public assets: %v", err)
	}
	// O go-app não emite as metas Apple (apple-mobile-web-app-capable,
	// status-bar, título e startup image); injetá-las no HTML gerado,
	// no mesmo padrão de pós-processamento do inject-mobile-contacts-bridge.
	if err := injectAppleMetaTags(output); err != nil {
		log.Fatalf("inject Apple PWA meta tags: %v", err)
	}
	// Adiar o carregamento do WASM para fora do caminho crítico do
	// primeiro paint (O-03): só no bundle exportado (produção); o
	// servidor local de desenvolvimento continua com o app.js original.
	if err := deferWasmLoad(output); err != nil {
		log.Fatalf("defer WASM load: %v", err)
	}
	if err := validateExportedBundle(output); err != nil {
		log.Fatalf("validate Go frontend bundle: %v", err)
	}
}

// appleMetaTags são as metas iOS que o go-app não gera: capacidade de app
// em tela cheia, estilo da barra de status, título e imagem de splash.
const appleMetaTags = `<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
<meta name="apple-mobile-web-app-title" content="InovarApp">
<link rel="apple-touch-startup-image" href="/web/apple-touch-startup-image.png">`

// injectAppleMetaTags insere as metas Apple antes de </head> no index.html
// exportado. Idempotente: se já estiverem presentes, não duplica.
func injectAppleMetaTags(output string) error {
	path := filepath.Join(output, "index.html")
	index, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Contains(index, []byte("apple-mobile-web-app-capable")) {
		return nil
	}
	headEnd := bytes.Index(index, []byte("</head>"))
	if headEnd < 0 {
		return fmt.Errorf("exported index.html has no </head> for Apple meta tags")
	}
	injected := make([]byte, 0, len(index)+len(appleMetaTags)+1)
	injected = append(injected, index[:headEnd]...)
	injected = append(injected, []byte(appleMetaTags+"\n")...)
	injected = append(injected, index[headEnd:]...)
	return os.WriteFile(path, injected, 0o644)
}

// copyPackagedWebAssets copia os assets da PWA para web/ a partir da
// FONTE ÚNICA core/ui/webapp/static/web (L-08): os ícones não existem mais
// duplicados em public/ (nada referenciava /icon-*.png na raiz; tudo usa
// /web/*) nem são editados em web/ — web/ é saída de build, regenerada
// aqui a cada build (RemoveAll no início do main) a partir desta fonte,
// que também é embutida no binário (go:embed em pwa_assets_native.go).
func copyPackagedWebAssets(root, wasmPath string) error {
	source := filepath.Join(root, "core", "ui", "webapp", "static", "web")
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Clean(path) == filepath.Clean(filepath.Join(source, "app.wasm")) {
			return nil
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(filepath.Dir(wasmPath), relative)
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0o644)
	})
}

func copyPublicAssets(root, output string) error {
	source := filepath.Join(root, "public")
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(output, relative)
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0o644)
	})
}

// minifyFrontendCSS minifica web/inovar.css com o esbuild (devDependency do
// package.json) depois da cópia dos assets e antes do ExportStatic, para que
// web/ e dist-go/web/ recebam a versão minificada (O-13). Sem o binário do
// esbuild (ex.: `go run` direto, sem npm), avisa e segue sem minificar —
// na Vercel o node_modules sempre existe (npm ci roda antes do build).
func minifyFrontendCSS(root string) error {
	cssPath := filepath.Join(root, "web", "inovar.css")
	before, err := os.ReadFile(cssPath)
	if err != nil {
		return err
	}
	esbuild := findEsbuild(root)
	if esbuild == "" {
		log.Print("esbuild not found; skipping CSS minification (run npm ci to enable it)")
		return nil
	}
	command := exec.Command(esbuild, cssPath, "--minify", "--allow-overwrite", "--outfile="+cssPath)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("esbuild minify %s: %w", cssPath, err)
	}
	after, err := os.ReadFile(cssPath)
	if err != nil {
		return err
	}
	if len(after) == 0 || len(after) >= len(before) {
		return fmt.Errorf("esbuild minify did not shrink %s (%d -> %d bytes)", cssPath, len(before), len(after))
	}
	log.Printf("inovar.css minified: %d -> %d bytes (%.1f%%)", len(before), len(after), 100*float64(len(before)-len(after))/float64(len(before)))
	return nil
}

func findEsbuild(root string) string {
	for _, candidate := range []string{
		filepath.Join(root, "node_modules", ".bin", "esbuild"),
		filepath.Join(root, "node_modules", ".bin", "esbuild.cmd"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	if path, err := exec.LookPath("esbuild"); err == nil {
		return path
	}
	return ""
}

// deferWasmLoad adia o carregamento do WASM (O-03) no app.js exportado:
// o go-app chama goappInitWebAssembly() assim que o app.js avalia, o que
// põe o fetch de ~20 MB no caminho crítico do primeiro paint. A troca
// agenda o início para o primeiro momento ocioso (até 1500 ms) ou para a
// primeira interação do usuário, o que vier primeiro. O ?wasm=false e o
// bloqueio de bots continuam valendo dentro de goappInitWebAssembly(); o
// service worker continua pré-cacheando o WASM para uso offline, só que
// depois do primeiro paint. Se a âncora não aparecer exatamente 1 vez, o
// build falha em vez de publicar um app.js quebrado ou não adiado.
func deferWasmLoad(output string) error {
	path := filepath.Join(output, "app.js")
	runtime, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	const anchor = "\ngoappInitWebAssembly();\n"
	if bytes.Count(runtime, []byte(anchor)) != 1 {
		return fmt.Errorf("exported app.js must call goappInitWebAssembly() exactly once at top level")
	}
	deferred := `
(function () {
  var started = false;
  function startWasm() {
    if (started) return;
    started = true;
    goappInitWebAssembly();
  }
  ["pointerdown", "keydown", "touchstart"].forEach(function (event) {
    window.addEventListener(event, startWasm, { once: true, passive: true });
  });
  if ("requestIdleCallback" in window) {
    requestIdleCallback(startWasm, { timeout: 1500 });
  } else {
    setTimeout(startWasm, 300);
  }
})();
`
	return os.WriteFile(path, bytes.Replace(runtime, []byte(anchor), []byte(deferred), 1), 0o644)
}

func wasmBuildEnvironment(current []string) []string {
	environment := make([]string, 0, len(current)+2)
	for _, entry := range current {
		key, _, _ := strings.Cut(entry, "=")
		if key != "GOOS" && key != "GOARCH" {
			environment = append(environment, entry)
		}
	}
	return append(environment, "GOOS=js", "GOARCH=wasm")
}

func validateExportedBundle(output string) error {
	css, err := os.ReadFile(filepath.Join(output, "web", "inovar.css"))
	if err != nil {
		return err
	}
	// O CSS minificado começa com ":root{" (sem espaço): aceitar as duas
	// formas; o conteúdo continua validado pelo prefixo e pelo marcador.
	if !bytes.HasPrefix(bytes.TrimSpace(css), []byte(":root")) || bytes.Contains(css, []byte("Warning: truncated output")) {
		return fmt.Errorf("frontend stylesheet is incomplete or contains truncated tool output")
	}
	for _, name := range []string{
		"index.html", "app.css", "app.js", "wasm_exec.js", "manifest.webmanifest", "app-worker.js",
		"web/app.wasm", "web/inovar.css", "web/clean-auth-query.js", "web/icon-192.png", "web/icon-512.png", "web/apple-touch-startup-image.png", "favicon.ico",
		"inovar-brand/INOVAR_SIGNATURE_GABRIEL.png", "inovar-brand/INOVAR_SIGNATURE_GABRIEL_PDF.png",
		"downloads/index.html", "robots.txt", "sitemap.xml",
		"web/og-image.png", "web/screenshot-narrow.png", "web/screenshot-wide.png",
	} {
		info, err := os.Stat(filepath.Join(output, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		if info.Size() == 0 {
			return fmt.Errorf("exported asset %s is empty", name)
		}
	}
	index, err := os.ReadFile(filepath.Join(output, "index.html"))
	if err != nil {
		return err
	}
	for _, reference := range []string{"/app.js", "/wasm_exec.js", "/web/inovar.css", "/web/clean-auth-query.js"} {
		if !bytes.Contains(index, []byte(reference)) {
			return fmt.Errorf("Go shell does not reference %s", reference)
		}
	}
	for _, reference := range []string{"apple-mobile-web-app-capable", "apple-mobile-web-app-status-bar-style", "apple-mobile-web-app-title", "/web/apple-touch-startup-image.png"} {
		if !bytes.Contains(index, []byte(reference)) {
			return fmt.Errorf("Go shell is missing Apple PWA meta %s", reference)
		}
	}
	runtime, err := os.ReadFile(filepath.Join(output, "app.js"))
	if err != nil {
		return err
	}
	if !bytes.Contains(runtime, []byte("web/app.wasm")) || strings.Contains(strings.ToLower(string(runtime)), "react-dom") {
		return fmt.Errorf("runtime does not load the Go WASM bundle or contains a React runtime")
	}
	// O-03: o WASM precisa estar adiado para fora do primeiro paint.
	if !bytes.Contains(runtime, []byte("requestIdleCallback(startWasm")) || !bytes.Contains(runtime, []byte(`"pointerdown"`)) {
		return fmt.Errorf("runtime does not defer the WASM load past first paint")
	}
	wasm, err := os.ReadFile(filepath.Join(output, "web", "app.wasm"))
	if err != nil {
		return err
	}
	if len(wasm) < 4 || !bytes.Equal(wasm[:4], []byte{0x00, 0x61, 0x73, 0x6d}) {
		return fmt.Errorf("web/app.wasm is not a WebAssembly module")
	}
	// O manifest servido em produção é o público (public/manifest.webmanifest,
	// copiado por cima do gerado em memória pelo copyPublicAssets): validar
	// o conteúdo do arquivo final, não só a existência dele (L-04).
	return validateServedManifest(filepath.Join(output, "manifest.webmanifest"))
}

// validateServedManifest exige do manifest final os campos que o manifest
// gerado em memória pelo go-app não tem: ícone 180, ícone SVG, screenshots
// (narrow + wide) e categories.
func validateServedManifest(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var manifest struct {
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
		Screenshots []struct {
			Src        string `json:"src"`
			Sizes      string `json:"sizes"`
			FormFactor string `json:"form_factor"`
		} `json:"screenshots"`
		Categories []string `json:"categories"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("served manifest is not valid JSON: %w", err)
	}
	var has180, hasSVG bool
	for _, icon := range manifest.Icons {
		if icon.Sizes == "180x180" {
			has180 = true
		}
		if icon.Type == "image/svg+xml" {
			hasSVG = true
		}
	}
	if !has180 {
		return fmt.Errorf("served manifest has no 180x180 icon")
	}
	if !hasSVG {
		return fmt.Errorf("served manifest has no SVG icon")
	}
	var narrow, wide bool
	for _, shot := range manifest.Screenshots {
		if shot.FormFactor == "narrow" {
			narrow = true
		}
		if shot.FormFactor == "wide" {
			wide = true
		}
	}
	if !narrow || !wide {
		return fmt.Errorf("served manifest needs narrow and wide screenshots")
	}
	if len(manifest.Categories) == 0 {
		return fmt.Errorf("served manifest has no categories")
	}
	return nil
}
