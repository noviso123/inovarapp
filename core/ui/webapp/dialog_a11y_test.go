package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/domain"
)

// A-27: busy regions carry aria-busy="true" while loading or saving, and
// omit it when idle. go-app renders Attr(..., "true") as a bare attribute
// in HTMLString; in the live DOM setAttribute writes aria-busy="true".
func TestBusyRegionsCarryAriaBusy(t *testing.T) {
	// formHasBusy renders the given UI and checks the <form> tag.
	formHasBusy := func(t *testing.T, name string, markup string) {
		t.Helper()
		start := strings.Index(markup, "<form")
		if start < 0 {
			t.Fatalf("%s: no <form> in markup", name)
		}
		tag := markup[start : start+strings.Index(markup[start:], ">")]
		if !strings.Contains(tag, "aria-busy") {
			t.Errorf("%s: busy form must carry aria-busy, got tag %q", name, tag)
		}
	}
	formLacksBusy := func(t *testing.T, name string, markup string) {
		t.Helper()
		if strings.Contains(markup, "aria-busy") {
			t.Errorf("%s: idle form must not carry aria-busy", name)
		}
	}

	budget := &serviceCatalogPage{teamBudgetForm: &teamBudgetForm{Saving: true}}
	formHasBusy(t, "budget", app.HTMLString(budget.teamBudgetDialog()))
	formLacksBusy(t, "budget idle", app.HTMLString((&serviceCatalogPage{teamBudgetForm: &teamBudgetForm{}}).teamBudgetDialog()))

	customer := &serviceCatalogPage{teamCustomerForm: &teamCustomerForm{Saving: true}}
	formHasBusy(t, "customer", app.HTMLString(customer.teamCustomerDialog()))
	formLacksBusy(t, "customer idle", app.HTMLString((&serviceCatalogPage{teamCustomerForm: &teamCustomerForm{}}).teamCustomerDialog()))

	appointment := &serviceCatalogPage{teamNewAppointment: &teamAppointmentForm{}, teamNewAppointmentSaving: true}
	formHasBusy(t, "appointment", app.HTMLString(appointment.teamAppointmentDialog()))

	completion := &serviceCatalogPage{teamCompletion: &teamCompletionForm{service: map[string]any{}, checklist: map[string]any{}, saving: true}}
	formHasBusy(t, "completion", app.HTMLString(completion.teamCompletionDialog()))

	catalog := &serviceCatalogPage{teamCatalogForm: &teamCatalogForm{}, teamCatalogSaving: true}
	formHasBusy(t, "catalog", app.HTMLString(catalog.teamCatalogDialog()))

	direct := &serviceCatalogPage{teamDirectServiceForm: &teamDirectServiceForm{}, teamDirectServiceSaving: true}
	formHasBusy(t, "direct service", app.HTMLString(direct.teamDirectServiceDialog()))

	loading := &serviceCatalogPage{teamActiveSection: "dashboard", teamLoading: true}
	markup := app.HTMLString(loading.teamOperationsSection())
	start := strings.Index(markup, "<section")
	if start < 0 {
		t.Fatalf("team section: no <section> in markup")
	}
	tag := markup[start : start+strings.Index(markup[start:], ">")]
	if !strings.Contains(tag, "aria-busy") {
		t.Errorf("loading team section must carry aria-busy, got tag %q", tag)
	}
	idle := &serviceCatalogPage{teamActiveSection: "dashboard"}
	if strings.Contains(app.HTMLString(idle.teamOperationsSection()), "aria-busy") {
		t.Errorf("idle team section must not carry aria-busy")
	}
}

// A-20: disabled primary buttons explain why, through the shared
// disabledReasonHint helper (same pattern as the appointment save hint).
func TestDisabledButtonsExplainWhy(t *testing.T) {
	budget := &serviceCatalogPage{teamBudgetForm: &teamBudgetForm{Saving: true}}
	if markup := app.HTMLString(budget.teamBudgetDialog()); !strings.Contains(markup, "Salvando orçamento...") || !strings.Contains(markup, `aria-describedby="team-budget-save-hint"`) {
		t.Errorf("saving budget dialog must explain the disabled save button")
	}
	readyBudget := &serviceCatalogPage{teamBudgetForm: &teamBudgetForm{}}
	if markup := app.HTMLString(readyBudget.teamBudgetDialog()); strings.Contains(markup, "team-budget-save-hint") {
		t.Errorf("ready budget dialog must not show a disabled reason")
	}

	customer := &serviceCatalogPage{teamCustomerForm: &teamCustomerForm{Saving: true}}
	if markup := app.HTMLString(customer.teamCustomerDialog()); !strings.Contains(markup, "Salvando cliente...") || !strings.Contains(markup, `aria-describedby="team-customer-save-hint"`) {
		t.Errorf("saving customer dialog must explain the disabled save button")
	}

	completion := &serviceCatalogPage{teamCompletion: &teamCompletionForm{service: map[string]any{}, checklist: map[string]any{}, saving: true}}
	if markup := app.HTMLString(completion.teamCompletionDialog()); !strings.Contains(markup, "Concluindo ordem de serviço...") || !strings.Contains(markup, `aria-describedby="team-completion-save-hint"`) {
		t.Errorf("saving completion dialog must explain the disabled submit button")
	}

	// The "start service" button is disabled without an appliance; the
	// reason names the missing link instead of a busy state.
	noAppliance := domain.BudgetEstimate{ID: "b1", Status: domain.BudgetApproved, ClientName: "Ana"}
	if markup := app.HTMLString((&serviceCatalogPage{}).detailedTeamBudgetCard(noAppliance)); !strings.Contains(markup, "Vincule um aparelho ao orçamento para iniciar a ordem de serviço.") || !strings.Contains(markup, `aria-describedby="team-budget-start-hint-b1"`) {
		t.Errorf("budget card without appliance must explain the disabled start button")
	}
	withAppliance := domain.BudgetEstimate{ID: "b2", Status: domain.BudgetApproved, ClientName: "Ana", ApplianceID: strptr("a1")}
	if markup := app.HTMLString((&serviceCatalogPage{}).detailedTeamBudgetCard(withAppliance)); strings.Contains(markup, "team-budget-start-hint-b2") {
		t.Errorf("budget card with appliance must not show the start hint")
	}
}

func strptr(s string) *string { return &s }

// A-18: the wizard items step already shows "Trocar cliente" in the
// selected-client banner (reconciliation premise was outdated — verified by
// render). Regression guard: the button must stay visible next to the
// "Cancelar" that discards the whole budget.
func TestBudgetWizardItemsStepKeepsChangeClient(t *testing.T) {
	p := &serviceCatalogPage{teamBudgetForm: &teamBudgetForm{Wizard: true, WizardStep: "items", ClientName: "Ana", ClientPhone: "27999990000", Items: newTeamBudgetItems()}}
	markup := app.HTMLString(p.teamBudgetDialog())
	if !strings.Contains(markup, "Trocar cliente") {
		t.Errorf("budget wizard items step must offer 'Trocar cliente'")
	}
	if !strings.Contains(markup, "CLIENTE DO ORÇAMENTO") {
		t.Errorf("budget wizard items step must show the selected-client banner")
	}
}

// A-06: the nine remaining team dialogs expose dialog semantics, move focus
// inside on open, trap Tab, close on Escape and on backdrop click.
func TestTeamDialogsExposeAccessibleDialogSemantics(t *testing.T) {
	p := &serviceCatalogPage{
		teamNewAppointment:    &teamAppointmentForm{},
		teamCatalogForm:       &teamCatalogForm{},
		teamCustomerForm:      &teamCustomerForm{},
		teamDirectServiceForm: &teamDirectServiceForm{},
		teamHistoryForm:       &teamHistoryForm{},
		teamCompletion:        &teamCompletionForm{service: map[string]any{}, checklist: map[string]any{}},
		teamServiceDetail:     map[string]any{"id": "svc-1", "status": "PENDENTE"},
		teamServiceEdit:       &teamServiceEditForm{},
		teamBudgetForm:        &teamBudgetForm{},
		teamBudgetPrompt:      &teamBudgetPrompt{Budget: domain.BudgetEstimate{Number: "2026-0001"}},
	}
	dialogs := []struct {
		name   string
		markup string
		id     string
	}{
		{"appointment", app.HTMLString(p.teamAppointmentDialog()), "team-appointment-dialog"},
		{"catalog", app.HTMLString(p.teamCatalogDialog()), "team-catalog-dialog"},
		{"customer", app.HTMLString(p.teamCustomerDialog()), "team-customer-dialog"},
		{"direct service", app.HTMLString(p.teamDirectServiceDialog()), "team-direct-service-dialog"},
		{"history", app.HTMLString(p.teamHistoryDialog()), "team-history-dialog"},
		{"completion", app.HTMLString(p.teamCompletionDialog()), "team-completion-dialog"},
		{"service detail", app.HTMLString(p.teamServiceDetailDialog()), "team-service-detail-dialog"},
		{"service edit", app.HTMLString(p.teamServiceEditDialog()), "team-service-edit-dialog"},
		{"budget", app.HTMLString(p.teamBudgetDialog()), "team-budget-dialog"},
		{"budget wizard", app.HTMLString(p.teamBudgetWizardDialog(p.teamBudgetForm)), "team-budget-wizard-dialog"},
		{"budget prompt", app.HTMLString(p.teamBudgetPromptDialog()), "team-budget-prompt-dialog"},
	}
	for _, d := range dialogs {
		// go-app renders Attr(..., "true") as a bare attribute in HTMLString;
		// in the live DOM setAttribute writes aria-modal="true".
		for _, want := range []string{
			`role="dialog"`,
			`aria-modal`,
			`aria-labelledby="` + d.id + `-title"`,
			`id="` + d.id + `"`,
			`tabindex="-1"`,
			`id="` + d.id + `-title"`,
		} {
			if !strings.Contains(d.markup, want) {
				t.Errorf("dialog %s (%s) missing %q", d.name, d.id, want)
			}
		}
	}
}

func TestDialogTitleID(t *testing.T) {
	if got := dialogTitleID("team-catalog-dialog"); got != "team-catalog-dialog-title" {
		t.Errorf("dialogTitleID = %q", got)
	}
}

func TestDialogHandlerConstructors(t *testing.T) {
	// The handlers touch the DOM only behind Truthy guards; here we only
	// assert they construct. Live Esc/backdrop/Tab behavior is verified in
	// the browser, not with zero-value test events (whose Value is nil).
	if dialogKeyHandler("team-catalog-dialog", nil) == nil {
		t.Error("dialogKeyHandler returned nil")
	}
	if dialogBackdropClick(nil) == nil {
		t.Error("dialogBackdropClick returned nil")
	}
}

func TestDialogFocusAnchorRendersHidden(t *testing.T) {
	markup := app.HTMLString(&dialogFocusAnchor{dialogID: "team-catalog-dialog"})
	if !strings.Contains(markup, "aria-hidden") {
		t.Errorf("dialog focus anchor should be hidden: %s", markup)
	}
}
