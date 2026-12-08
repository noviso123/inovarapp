package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// A-16: locked fields of an issued budget name the lock in their label,
// like the client field already did.
func TestBudgetDialogLabelsLockedFields(t *testing.T) {
	customers := []map[string]any{{
		"id": "c1", "nome": "Ana",
		"appliances": []any{map[string]any{"id": "a1", "marca": "LG", "modelo": "Dual", "btus": "12000", "ambiente": "Sala"}},
	}}
	p := &serviceCatalogPage{teamCustomers: customers, teamBudgetForm: &teamBudgetForm{ID: "b1", ClientID: "c1"}}
	markup := app.HTMLString(p.teamBudgetDialog())
	for _, want := range []string{
		"Equipamento (não pode ser alterado após a emissão)",
		"Descrição do equipamento (não pode ser alterado após a emissão)",
		"Aparelho vinculado (não pode ser alterado após a emissão)",
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("issued budget dialog missing label %q", want)
		}
	}
	fresh := &serviceCatalogPage{teamCustomers: customers, teamBudgetForm: &teamBudgetForm{ClientID: "c1"}}
	if markup := app.HTMLString(fresh.teamBudgetDialog()); strings.Contains(markup, "não pode ser alterado após a emissão") {
		t.Errorf("new budget must not label fields as locked")
	}
}

// A-15: the nav link's accessible name carries its count, so the badge a
// sighted user sees is announced to screen readers too.
func TestTeamNavigationAccessibleLabel(t *testing.T) {
	for _, tc := range []struct {
		item teamNavigationItem
		want string
	}{
		{teamNavigationItem{label: "Painel"}, "Painel"},
		{teamNavigationItem{label: "Central de Atendimento", count: 3, countSingular: "retorno pendente", countPlural: "retornos pendentes"}, "Central de Atendimento, 3 retornos pendentes"},
		{teamNavigationItem{label: "Propostas", count: 1, countSingular: "proposta", countPlural: "propostas"}, "Propostas, 1 proposta"},
		{teamNavigationItem{label: "Clientes", count: 0, countSingular: "cliente", countPlural: "clientes"}, "Clientes"},
	} {
		if got := teamNavigationAccessibleLabel(tc.item); got != tc.want {
			t.Errorf("label %q, want %q", got, tc.want)
		}
	}
}

func TestTeamNavigationRendersCountedLabels(t *testing.T) {
	p := &serviceCatalogPage{teamActiveSection: "dashboard"}
	p.teamDashboard.ReturnsOverdue = 2
	p.teamDashboard.ReturnsThisWeek = 1
	markup := app.HTMLString(p.teamWorkspaceNavigation())
	if !strings.Contains(markup, `aria-label="Central de Atendimento, 3 retornos pendentes"`) {
		t.Errorf("nav missing counted aria-label; markup=%.400s", markup)
	}
	if !strings.Contains(markup, `aria-label="Painel"`) {
		t.Errorf("nav missing plain aria-label for the count-less link")
	}
}

// A-25: aria-current is only present on the active link ("page"); inactive
// links omit the attribute instead of carrying aria-current="false".
func TestTeamNavigationOmitsAriaCurrentWhenInactive(t *testing.T) {
	p := &serviceCatalogPage{teamActiveSection: "dashboard"}
	markup := app.HTMLString(p.teamWorkspaceNavigation())
	if strings.Contains(markup, `aria-current="false"`) {
		t.Errorf("inactive nav links must not carry aria-current=\"false\"")
	}
	if strings.Count(markup, `aria-current="page"`) != 1 {
		t.Errorf("exactly one nav link should carry aria-current=\"page\"")
	}
}
func TestPushTeamSectionURLIsSafeWithoutDOM(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("pushTeamSectionURL panicked without a DOM: %v", r)
		}
	}()
	pushTeamSectionURL("team-budgets")
}

func TestTeamSectionFromURLFragment(t *testing.T) {
	for fragment, want := range map[string]string{
		"team-budgets":           "budgets",
		"team-dashboard-metrics": "dashboard",
		"/team-calendar":         "calendar",
		"":                       "dashboard",
		"unknown":                "dashboard",
	} {
		if got := teamSectionFromURLFragment(fragment); got != want {
			t.Errorf("fragment %q -> %q, want %q", fragment, got, want)
		}
	}
}

func TestSyncTeamSectionFromURLIsClientOnly(t *testing.T) {
	p := &serviceCatalogPage{teamActiveSection: "budgets"}
	p.syncTeamSectionFromURL()
	if p.teamActiveSection != "budgets" {
		t.Errorf("sync must not run outside the browser, got %q", p.teamActiveSection)
	}
}
