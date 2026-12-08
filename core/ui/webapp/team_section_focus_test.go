package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// A-01: changing team sections moves keyboard focus to the new section
// heading (tabindex="-1", id="team-section-title"), with the section
// container as fallback.
func TestTeamSectionHeadingRendersFocusableTitle(t *testing.T) {
	for _, tc := range []struct {
		section string
		heading string
	}{
		{"services", "Serviços de Climatização &amp; Refrigeração"},
		{"calendar", "Agenda de Atendimentos"},
		{"customers", "Clientes e aparelhos"},
		{"finance", "Financeiro"},
		{"budgets", "Propostas comerciais"},
		{"contact", "Central de Atendimento"},
		{"whatsapp", "Agendamentos e fila do WhatsApp"},
		{"qr-code", "QR Code da empresa"},
	} {
		p := &serviceCatalogPage{teamActiveSection: tc.section, caller: &supabase.Caller{Role: domain.RoleAdmin}}
		markup := app.HTMLString(p.teamOperationsSection())
		if !strings.Contains(markup, `id="team-section-title"`) {
			t.Errorf("section %q: missing focusable heading id", tc.section)
		}
		if !strings.Contains(markup, `tabindex="-1"`) {
			t.Errorf("section %q: heading missing tabindex=\"-1\"", tc.section)
		}
		if !strings.Contains(markup, tc.heading) {
			t.Errorf("section %q: missing heading %q", tc.section, tc.heading)
		}
	}
}

func TestTeamSectionHeadingRendersH1WhenLevelOne(t *testing.T) {
	markup := app.HTMLString(&teamSectionHeading{level: 1, className: "catalog__title", text: "Painel", focusTarget: true})
	// Attribute order in the rendered tag is not stable; assert each one.
	for _, want := range []string{`<h1`, `class="catalog__title"`, `id="team-section-title"`, `tabindex="-1"`, `>Painel<`} {
		if !strings.Contains(markup, want) {
			t.Errorf("level-1 heading missing %q: %s", want, markup)
		}
	}
}

func TestTeamSectionHeadingWithoutFocusTargetHasNoID(t *testing.T) {
	markup := app.HTMLString(&teamSectionHeading{level: 2, className: "catalog__title", text: "Central de Atendimento"})
	if strings.Contains(markup, `id="team-section-title"`) || strings.Contains(markup, `tabindex=`) {
		t.Errorf("secondary heading must not carry the focus-target id: %s", markup)
	}
}

// A-02: the dashboard has a visible H1 "Painel" as its main heading, and
// the embedded contact center heading must not duplicate the focus id.
func TestDashboardRendersH1PainelWithoutDuplicateFocusID(t *testing.T) {
	p := &serviceCatalogPage{teamActiveSection: "dashboard", caller: &supabase.Caller{Role: domain.RoleAdmin}}
	markup := app.HTMLString(p.teamOperationsSection())
	// Attribute order in the rendered tag is not stable; assert each one.
	for _, want := range []string{`<h1`, `id="team-section-title"`, `tabindex="-1"`, `>Painel<`} {
		if !strings.Contains(markup, want) {
			t.Errorf("dashboard missing H1 Painel part %q: %s", want, markup)
		}
	}
	if got := strings.Count(markup, `id="team-section-title"`); got != 1 {
		t.Errorf("dashboard has %d focus-target ids, want exactly 1", got)
	}
}

func TestTeamOperationsSectionIsFocusableFallback(t *testing.T) {
	p := &serviceCatalogPage{teamActiveSection: "dashboard"}
	markup := app.HTMLString(p.teamOperationsSection())
	if !strings.Contains(markup, `id="team-operations"`) || !strings.Contains(markup, `tabindex="-1"`) {
		t.Errorf("team section container should be a focusable fallback: %s", markup)
	}
}

func TestFocusTeamSectionTitleIsSafeWithoutDOM(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("focusTeamSectionTitle panicked without a DOM: %v", r)
		}
	}()
	focusTeamSectionTitle()
}
