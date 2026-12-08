package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// A-19: the skip link is the first focusable element and targets the
// main workspace.
func TestSkipLinkIsFirstFocusableElement(t *testing.T) {
	p := &serviceCatalogPage{
		caller:            &supabase.Caller{Role: domain.RoleAdmin},
		session:           &supabase.AuthSession{AccessToken: "token"},
		teamActiveSection: "dashboard",
	}
	markup := app.HTMLString(p.Render())
	skipIndex := strings.Index(markup, `class="skip-link"`)
	if skipIndex < 0 {
		t.Fatalf("page missing the skip link")
	}
	if strings.Index(markup, `href="#main-content"`) < 0 {
		t.Errorf("skip link must target #main-content")
	}
	if !strings.Contains(markup, `id="main-content"`) {
		t.Errorf("main workspace must carry id=main-content")
	}
	firstLink := strings.Index(markup, "<a")
	if firstLink < 0 {
		t.Fatalf("page has no links at all")
	}
	// Attribute order in go-app output is unstable (map iteration), so
	// check the whole opening tag, not a fixed prefix.
	tagEnd := strings.Index(markup[firstLink:], ">")
	if tagEnd < 0 || !strings.Contains(markup[firstLink:firstLink+tagEnd], `class="skip-link"`) {
		t.Errorf("skip link must be the first link (first focusable element) in the page")
	}
}

// A-09: team action messages (save confirmations, sync notices) are shown
// in the global toast (role="status"), visible in every team view, instead
// of a plain paragraph that screen readers never announced.
func TestTeamActionMessageSurfacesAsGlobalToast(t *testing.T) {
	p := &serviceCatalogPage{
		caller:            &supabase.Caller{Role: domain.RoleAdmin},
		session:           &supabase.AuthSession{AccessToken: "token"},
		teamActiveSection: "customers",
		teamActionMessage: "Cliente e aparelho salvos neste dispositivo e serão sincronizados quando a conexão voltar.",
	}
	markup := app.HTMLString(p.Render())
	if !strings.Contains(markup, `class="notification-toast"`) {
		t.Errorf("team action message should render the global toast: %s", markup)
	}
	if !strings.Contains(markup, `role="status"`) {
		t.Errorf("team action toast missing role=status")
	}
	if !strings.Contains(markup, "Cliente e aparelho salvos") {
		t.Errorf("team action toast missing the message text")
	}
	// The old plain paragraph must not duplicate the message in the view.
	if strings.Contains(markup, `<p class="portal-section__intro">Cliente e aparelho salvos`) {
		t.Errorf("team action message should not also render as a plain paragraph")
	}
}

func TestTeamActionToastRendersMessageWithoutTitlePrefix(t *testing.T) {
	p := &serviceCatalogPage{teamActionMessage: "Agendamento salvo."}
	markup := app.HTMLString(p.teamActionToast())
	if !strings.Contains(markup, "Agendamento salvo.") || strings.Contains(markup, "— Agendamento salvo.") {
		t.Errorf("action toast should show just the message: %s", markup)
	}
	if !strings.Contains(markup, `aria-label="Fechar aviso"`) {
		t.Errorf("action toast close button missing aria-label: %s", markup)
	}
}

func TestNotificationToastKeepsTitlePrefix(t *testing.T) {
	p := &serviceCatalogPage{notificationToastTitle: "Orçamento gerado", notificationToastText: "Proposta nº 12 criada."}
	markup := app.HTMLString(p.notificationToast())
	if !strings.Contains(markup, "Orçamento gerado — Proposta nº 12 criada.") {
		t.Errorf("notification toast should keep the title prefix: %s", markup)
	}
}
