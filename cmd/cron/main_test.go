package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvHelpersTrimAndFallback(t *testing.T) {
	t.Setenv("INOVAR_TEST_CRON_PRESENT", "  valor  ")
	if got := env("INOVAR_TEST_CRON_PRESENT"); got != "valor" {
		t.Fatalf("env=%q, want trimmed value", got)
	}
	if got := env("INOVAR_TEST_CRON_MISSING"); got != "" {
		t.Fatalf("env missing=%q, want empty", got)
	}
	if got := envDefault("INOVAR_TEST_CRON_MISSING", "padrao"); got != "padrao" {
		t.Fatalf("envDefault=%q, want fallback", got)
	}
	if got := envDefault("INOVAR_TEST_CRON_PRESENT", "padrao"); got != "valor" {
		t.Fatalf("envDefault present=%q, want value", got)
	}
}

func TestEnvIntFallsBackOnMissingOrInvalid(t *testing.T) {
	t.Setenv("INOVAR_TEST_CRON_INT_OK", "42")
	t.Setenv("INOVAR_TEST_CRON_INT_BAD", "doze")
	if got := envInt("INOVAR_TEST_CRON_INT_OK", 3); got != 42 {
		t.Fatalf("envInt ok=%d, want 42", got)
	}
	if got := envInt("INOVAR_TEST_CRON_INT_BAD", 3); got != 3 {
		t.Fatalf("envInt invalid=%d, want fallback 3", got)
	}
	if got := envInt("INOVAR_TEST_CRON_INT_MISSING", 7); got != 7 {
		t.Fatalf("envInt missing=%d, want fallback 7", got)
	}
}

func TestLoadLocalEnvReadsDotEnvFilesWithoutOverwriting(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// .env.local tem precedência (lido primeiro); .env complementa.
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("INOVAR_TEST_CRON_A=local\nINOVAR_TEST_CRON_SHARED=local\n# comentário\nINOVAR_TEST_CRON_QUOTED=\"com espaços\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("INOVAR_TEST_CRON_B=env\nINOVAR_TEST_CRON_SHARED=env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOVAR_TEST_CRON_A", "")
	t.Setenv("INOVAR_TEST_CRON_B", "")
	t.Setenv("INOVAR_TEST_CRON_SHARED", "")
	t.Setenv("INOVAR_TEST_CRON_QUOTED", "")
	// Variável já presente no ambiente não é sobrescrita pelo arquivo.
	t.Setenv("INOVAR_TEST_CRON_KEEP", "ambiente")

	loadLocalEnv()

	if got := os.Getenv("INOVAR_TEST_CRON_A"); got != "local" {
		t.Errorf("A=%q, want local", got)
	}
	if got := os.Getenv("INOVAR_TEST_CRON_B"); got != "env" {
		t.Errorf("B=%q, want env", got)
	}
	if got := os.Getenv("INOVAR_TEST_CRON_SHARED"); got != "local" {
		t.Errorf("SHARED=%q, want local (first file wins)", got)
	}
	if got := os.Getenv("INOVAR_TEST_CRON_QUOTED"); got != "com espaços" {
		t.Errorf("QUOTED=%q, want unquoted value", got)
	}
	if got := os.Getenv("INOVAR_TEST_CRON_KEEP"); got != "ambiente" {
		t.Errorf("KEEP=%q, want ambiente (existing env wins)", got)
	}
}

func TestLoadLocalEnvWithoutFilesIsNoop(t *testing.T) {
	t.Chdir(t.TempDir())
	loadLocalEnv() // sem .env/.env.local: não pode falhar
}
