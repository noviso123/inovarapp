package domain

import (
	"strings"
	"testing"
)

func TestWhatsAppTemplateRegistryIsConsistent(t *testing.T) {
	if problems := ValidateWhatsAppTemplates(); len(problems) > 0 {
		t.Fatalf("template registry problems: %v", problems)
	}
	if _, ok := WhatsAppTemplateByKey("status_agendado"); ok {
		t.Fatal("status_agendado must be removed: no flow sends it")
	}
	if _, ok := WhatsAppTemplateByKey("os_status_atualizado"); ok {
		t.Fatal("os_status_atualizado must be removed: no flow sends it")
	}
}

func TestRedefinicaoSenhaTemplate(t *testing.T) {
	model, ok := WhatsAppTemplateByKey("redefinicao_senha")
	if !ok {
		t.Fatal("redefinicao_senha template missing")
	}
	text, missing := ResolveAndApplyWhatsAppTemplate(nil, "redefinicao_senha", map[string]string{
		"cliente": "Maria", "email": "maria@example.com", "senha": "Temp#4821", "app": AppPublicURL,
	})
	if len(missing) > 0 {
		t.Fatalf("missing placeholders: %v", missing)
	}
	for _, want := range []string{"Maria", "maria@example.com", "Temp#4821", AppPublicURL, "Acesso temporário"} {
		if !strings.Contains(text, want) {
			t.Errorf("reset message %q lacks %q", text, want)
		}
	}
	if strings.Contains(text, "{{") {
		t.Errorf("reset message has unfilled placeholder: %q", text)
	}
	_ = model
}

func TestAgendamentoCriadoHasHora(t *testing.T) {
	text, missing := ResolveAndApplyWhatsAppTemplate(nil, "agendamento_criado", map[string]string{
		"cliente": "João", "data": "10/09/2026", "hora": "09:00", "servico": "Limpeza de Ar", "empresa": "Inovar Refrigeração", "app": AppPublicURL,
	})
	if len(missing) > 0 {
		t.Fatalf("missing placeholders: %v", missing)
	}
	if !strings.Contains(text, "10/09/2026 às 09:00") {
		t.Errorf("agendamento_criado lacks date+hour: %q", text)
	}
}

func TestMissingPlaceholders(t *testing.T) {
	if got := MissingPlaceholders("Olá {{cliente}}, às {{hora}}", map[string]string{"cliente": "João"}); len(got) != 1 || got[0] != "hora" {
		t.Fatalf("MissingPlaceholders = %v, want [hora]", got)
	}
	if got := MissingPlaceholders("Olá {{cliente}}", map[string]string{"cliente": "João"}); len(got) != 0 {
		t.Fatalf("MissingPlaceholders = %v, want []", got)
	}
	if text, missing := ResolveAndApplyWhatsAppTemplate(nil, "lembrete_uma_hora", map[string]string{"cliente": "João", "empresa": "Inovar", "data": "10/09/2026", "servico": "Limpeza"}); text != "" || len(missing) == 0 {
		t.Fatalf("incomplete template must render empty with missing list, got text=%q missing=%v", text, missing)
	}
}
