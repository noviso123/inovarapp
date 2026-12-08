package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// A-03: every search/interval field has an accessible label.
func TestBudgetSearchInputHasAccessibleLabel(t *testing.T) {
	p := &serviceCatalogPage{}
	markup := app.HTMLString(p.detailedTeamBudgetsPanel())
	if !strings.Contains(markup, `aria-label="Buscar por cliente, aparelho ou telefone"`) {
		t.Errorf("budget search input missing aria-label: %s", markup)
	}
}

func TestCustomerSearchInputIsLabelled(t *testing.T) {
	p := &serviceCatalogPage{}
	markup := app.HTMLString(p.teamCustomerRegistry())
	if !strings.Contains(markup, "Buscar cliente ou aparelho") {
		t.Errorf("customer search label missing: %s", markup)
	}
	if !strings.Contains(markup, `type="search"`) {
		t.Errorf("customer search input missing: %s", markup)
	}
}

func TestMessageIntervalInputHasAccessibleLabel(t *testing.T) {
	p := &serviceCatalogPage{caller: &supabase.Caller{Role: domain.RoleAdmin}}
	markup := app.HTMLString(p.teamMessageCenter())
	if !strings.Contains(markup, `aria-label="Intervalo do lembrete de ciclo vencido, em dias"`) {
		t.Errorf("reminder interval input missing aria-label: %s", markup)
	}
}
