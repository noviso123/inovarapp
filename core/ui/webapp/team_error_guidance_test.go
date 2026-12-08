package webapp

import (
	"os"
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/domain"
)

// EXTRA: the portal refreshes every 45s (scheduleCustomerPortalRefresh),
// so the intro must not claim "tempo real".
func TestCustomerPortalIntroStatesRefreshInterval(t *testing.T) {
	markup := app.HTMLString((&serviceCatalogPage{}).customerPortalSection())
	if !strings.Contains(markup, "atualizado a cada 45 segundos") {
		t.Errorf("portal intro must state the 45-second refresh interval")
	}
	if strings.Contains(markup, "tempo real") {
		t.Errorf("portal intro must not claim real-time status")
	}
}

// A-31: the save button says what it saves ("Salvar cliente" / "Salvar
// serviço", never "Salvar no Banco"), and the completion checklist
// explains its technical terms in the placeholder.
func TestSaveLabelsNameWhatTheySave(t *testing.T) {
	if got := teamCustomerSaveLabel(&teamCustomerForm{Editing: true}); got != "Salvar cliente" {
		t.Errorf("editing customer save label = %q, want 'Salvar cliente'", got)
	}
	if got := teamCustomerSaveLabel(&teamCustomerForm{}); got != "Salvar cliente" {
		t.Errorf("new customer save label = %q, want 'Salvar cliente'", got)
	}
	if got := teamCustomerSaveLabel(&teamCustomerForm{Editing: true, Saving: true}); got != "Salvando..." {
		t.Errorf("saving customer save label = %q, want 'Salvando...'", got)
	}
	for _, markup := range []string{
		app.HTMLString((&serviceCatalogPage{teamServiceEdit: &teamServiceEditForm{}}).teamServiceEditDialog()),
	} {
		if !strings.Contains(markup, "Salvar serviço") {
			t.Errorf("service edit dialog must say 'Salvar serviço'")
		}
		if strings.Contains(markup, "Salvar no Banco") {
			t.Errorf("no save button may say 'Salvar no Banco' anymore")
		}
	}
}

func TestCompletionChecklistExplainsTechnicalTerms(t *testing.T) {
	cleaning := &serviceCatalogPage{teamCompletion: &teamCompletionForm{serviceType: string(domain.ServiceCleaning), service: map[string]any{}, checklist: map[string]any{}}}
	if markup := app.HTMLString(cleaning.teamCompletionDialog()); !strings.Contains(markup, "Diferença entre o ar que entra e o ar que sai (°C)") {
		t.Errorf("cleaning checklist must explain Delta T")
	}
	installation := &serviceCatalogPage{teamCompletion: &teamCompletionForm{serviceType: string(domain.ServiceInstallation), service: map[string]any{}, checklist: map[string]any{}}}
	markup := app.HTMLString(installation.teamCompletionDialog())
	for _, want := range []string{
		"Valor medido em microns",
		"gás acima da temperatura de evaporação",
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("installation checklist missing help %q", want)
		}
	}
}

// A-30: error messages name the next step (check the connection / check
// the data and retry), following the customer-form pattern
// ("Não foi possível cadastrar o cliente. Confira os dados e tente
// novamente.").
func TestErrorMessagesNameNextStep(t *testing.T) {
	cases := []struct {
		file string
		want string
		gone string
	}{
		{"appliance_photos_ui.go", "Não foi possível carregar as fotos. Verifique sua conexão e tente novamente.", "p.teamPhotoNotice = \"Não foi possível carregar as fotos.\""},
		{"customer_budgets_ui.go", "Não foi possível responder ao orçamento. Verifique sua conexão e tente novamente.", "p.budgetFeedback = \"Não foi possível responder ao orçamento.\""},
		{"team_service_detail_ui.go", "Não foi possível carregar as fotos da OS. Verifique sua conexão e tente novamente.", "p.teamServicePhotoNotice = \"Não foi possível carregar as fotos da OS.\""},
		{"auth_ui.go", "Erro ao criar sua conta. Confira os dados e tente novamente.", "Erro ao criar sua conta. Tente novamente."},
	}
	for _, tc := range cases {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		text := string(raw)
		if !strings.Contains(text, tc.want) {
			t.Errorf("%s missing guided message %q", tc.file, tc.want)
		}
		if strings.Contains(text, tc.gone) {
			t.Errorf("%s still has the bare message %q", tc.file, tc.gone)
		}
	}
}
