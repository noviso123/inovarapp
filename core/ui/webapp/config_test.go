package webapp

import (
	"os"
	"testing"
)

func TestPublicAppEnvironmentExposesOnlyBrowserSafePushConfiguration(t *testing.T) {
	t.Setenv("GOAPP_API_BASE_URL", "https://api.example.com")
	t.Setenv("SUPABASE_URL", "https://example.supabase.co")
	t.Setenv("SUPABASE_ANON_KEY", "public-anon")
	t.Setenv("SUPABASE_SERVICE_ROLE_KEY", "private-service-role")
	t.Setenv("VAPID_PUBLIC_KEY", "public-vapid")
	t.Setenv("VAPID_PRIVATE_KEY", "private-vapid")
	values := publicSupabaseEnvironment()
	if values["VAPID_PUBLIC_KEY"] != "public-vapid" || values["SUPABASE_ANON_KEY"] != "public-anon" {
		t.Fatalf("browser-safe config=%v", values)
	}
	if values["API_BASE_URL"] != "https://api.example.com" {
		t.Fatalf("public API base URL missing from app runtime config: %v", values)
	}
	if _, ok := values["VAPID_PRIVATE_KEY"]; ok {
		t.Fatal("VAPID private key leaked to PWA configuration")
	}
	if _, ok := values["SUPABASE_SERVICE_ROLE_KEY"]; ok {
		t.Fatal("service-role key leaked to PWA configuration")
	}
}

func TestPublicAppEnvironmentAcceptsNewPublishableKeyWithoutExposingSecret(t *testing.T) {
	t.Setenv("SUPABASE_URL", "https://example.supabase.co")
	t.Setenv("SUPABASE_ANON_KEY", "")
	t.Setenv("SUPABASE_PUBLISHABLE_KEY", "sb_publishable_test")
	t.Setenv("SUPABASE_SERVICE_ROLE_KEY", "")
	t.Setenv("SUPABASE_SECRET_KEY", "sb_secret_private_test")

	values := publicSupabaseEnvironment()
	if values["SUPABASE_URL"] != "https://example.supabase.co" || values["SUPABASE_ANON_KEY"] != "sb_publishable_test" {
		t.Fatalf("new browser-safe Supabase configuration was not mapped: %v", values)
	}
	if _, ok := values["SUPABASE_SECRET_KEY"]; ok {
		t.Fatal("Supabase secret key leaked to PWA configuration")
	}
}

func TestConfiguredValuePrefersEnvironmentOverDotEnvFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env.local", []byte("SUPABASE_URL=https://decoy.supabase.co\nSUPABASE_ANON_KEY=decoy-anon\n"), 0o600); err != nil {
		t.Fatalf("write .env.local: %v", err)
	}

	// Com variáveis de ambiente definidas (o caso do desktop, cujos valores
	// embutidos via -ldflags são publicados no ambiente antes do servidor
	// subir), o arquivo .env.local ao lado do executável nunca é consultado:
	// é por isso que o pacote portátil não precisa mais levá-lo.
	t.Setenv("SUPABASE_URL", "https://example.supabase.co")
	t.Setenv("SUPABASE_ANON_KEY", "public-anon")
	values := publicSupabaseEnvironment()
	if values["SUPABASE_URL"] != "https://example.supabase.co" || values["SUPABASE_ANON_KEY"] != "public-anon" {
		t.Fatalf("environment did not win over .env.local: %v", values)
	}

	// Sem variáveis de ambiente, o fallback de desenvolvimento pelo arquivo
	// continua funcionando.
	t.Setenv("SUPABASE_URL", "")
	t.Setenv("SUPABASE_ANON_KEY", "")
	values = publicSupabaseEnvironment()
	if values["SUPABASE_URL"] != "https://decoy.supabase.co" || values["SUPABASE_ANON_KEY"] != "decoy-anon" {
		t.Fatalf(".env.local fallback stopped working: %v", values)
	}
}
