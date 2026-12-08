package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyBundledConfigPublishesBundledValues(t *testing.T) {
	t.Setenv("SUPABASE_URL", "")
	t.Setenv("SUPABASE_ANON_KEY", "")
	t.Setenv("GOAPP_API_BASE_URL", "")

	bundledSupabaseURL = "https://example.supabase.co"
	bundledSupabaseAnonKey = "public-anon"
	bundledAPIBaseURL = "https://api.example.com"
	t.Cleanup(func() {
		bundledSupabaseURL = ""
		bundledSupabaseAnonKey = ""
		bundledAPIBaseURL = ""
	})

	applyBundledConfig()

	if got := os.Getenv("SUPABASE_URL"); got != "https://example.supabase.co" {
		t.Fatalf("SUPABASE_URL=%q", got)
	}
	if got := os.Getenv("SUPABASE_ANON_KEY"); got != "public-anon" {
		t.Fatalf("SUPABASE_ANON_KEY=%q", got)
	}
	if got := os.Getenv("GOAPP_API_BASE_URL"); got != "https://api.example.com" {
		t.Fatalf("GOAPP_API_BASE_URL=%q", got)
	}
}

func TestApplyBundledConfigDoesNotClearExistingEnvironment(t *testing.T) {
	t.Setenv("SUPABASE_URL", "https://kept.supabase.co")
	t.Setenv("SUPABASE_ANON_KEY", "kept-anon")
	t.Setenv("GOAPP_API_BASE_URL", "https://kept.example.com")

	bundledSupabaseURL = ""
	bundledSupabaseAnonKey = ""
	bundledAPIBaseURL = ""

	applyBundledConfig()

	if got := os.Getenv("SUPABASE_URL"); got != "https://kept.supabase.co" {
		t.Fatalf("SUPABASE_URL=%q", got)
	}
	if got := os.Getenv("SUPABASE_ANON_KEY"); got != "kept-anon" {
		t.Fatalf("SUPABASE_ANON_KEY=%q", got)
	}
	if got := os.Getenv("GOAPP_API_BASE_URL"); got != "https://kept.example.com" {
		t.Fatalf("GOAPP_API_BASE_URL=%q", got)
	}
}

func TestDesktopPackageShipsNoDotEnvFile(t *testing.T) {
	packageScript := readDesktopScript(t, "package-desktop.ps1")
	installScript := readDesktopScript(t, "install-desktop.ps1")

	for name, content := range map[string]string{
		"package-desktop.ps1": packageScript,
		"install-desktop.ps1": installScript,
	} {
		// Proibido: escrever ou copiar um arquivo .env para dentro do pacote
		// ou da instalação. A leitura do .env.local do desenvolvedor em
		// tempo de build (package-desktop.ps1, origem dos valores do
		// -ldflags) continua permitida e é a única referência restante.
		if strings.Contains(content, "$package '.env") || strings.Contains(content, "$installDir '.env") {
			t.Fatalf("%s ainda escreve ou copia arquivo .env no pacote desktop", name)
		}
		for _, secret := range []string{"SERVICE_ROLE", "SECRET_KEY", "VAPID_PRIVATE", "WHATSAPP_OWN_TOKEN"} {
			if strings.Contains(content, secret) {
				t.Fatalf("%s referencia credencial %s, que nunca pode ir para o pacote desktop", name, secret)
			}
		}
	}

	// A única fonte de configuração do pacote continua sendo o valor embutido
	// no binário via -ldflags.
	if !strings.Contains(packageScript, "-X main.bundledSupabaseURL=") ||
		!strings.Contains(packageScript, "-X main.bundledSupabaseAnonKey=") ||
		!strings.Contains(packageScript, "-X main.bundledAPIBaseURL=") {
		t.Fatal("package-desktop.ps1 deixou de embutir a configuração pública via -ldflags")
	}
	if strings.Contains(packageScript, "WriteAllText") {
		t.Fatal("package-desktop.ps1 ainda escreve arquivo de ambiente dentro do pacote")
	}
	// O script falha em vez de empacotar se algum arquivo .env cair no pacote.
	if !strings.Contains(packageScript, ".env*") {
		t.Fatal("package-desktop.ps1 perdeu a guarda contra arquivos .env no pacote portátil")
	}
}

func readDesktopScript(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "scripts", name))
	if err != nil {
		t.Fatalf("não foi possível ler scripts/%s: %v", name, err)
	}
	return string(content)
}
