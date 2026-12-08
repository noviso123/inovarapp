package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// A-04: icon-only buttons have an accessible name; decorative glyphs are
// hidden from assistive technology.
func TestDialogCloseButtonsHaveAccessibleName(t *testing.T) {
	p := &serviceCatalogPage{}
	for name, markup := range map[string]string{
		"password dialog":  app.HTMLString(p.customerPasswordDialog()),
		"appliance dialog": app.HTMLString(p.portalApplianceDialog()),
	} {
		if !strings.Contains(markup, `aria-label="Fechar"`) {
			t.Errorf("%s: close button missing aria-label=\"Fechar\": %s", name, markup)
		}
		if strings.Count(markup, "✕") != 1 {
			t.Errorf("%s: expected exactly one close glyph: %s", name, markup)
		}
	}
}

func TestPhotoRemoveButtonsHaveAccessibleName(t *testing.T) {
	team := &serviceCatalogPage{caller: &supabase.Caller{Role: domain.RoleAdmin}, session: &supabase.AuthSession{AccessToken: "token"}, teamProfilePhotoURL: "https://example.com/foto.jpg"}
	if markup := app.HTMLString(team.accountControl()); !strings.Contains(markup, `aria-label="Remover foto"`) {
		t.Errorf("team photo remove button missing aria-label: %s", markup)
	}
	portal := &serviceCatalogPage{portalProfilePhotoURL: "https://example.com/foto.jpg"}
	if markup := app.HTMLString(portal.customerPortalProfileHeader()); !strings.Contains(markup, `aria-label="Remover foto"`) {
		t.Errorf("portal photo remove button missing aria-label: %s", markup)
	}
}

func TestNotificationToastCloseAndIcon(t *testing.T) {
	p := &serviceCatalogPage{notificationToastTitle: "Orçamento gerado", notificationToastText: "Proposta nº 12 criada."}
	markup := app.HTMLString(p.notificationToast())
	if !strings.Contains(markup, `aria-label="Fechar aviso"`) {
		t.Errorf("toast close button missing aria-label: %s", markup)
	}
	if !strings.Contains(markup, `aria-hidden`) {
		t.Errorf("toast decorative dot missing aria-hidden: %s", markup)
	}
	if !strings.Contains(markup, `role="status"`) {
		t.Errorf("toast missing role=status: %s", markup)
	}
}

func TestNavigationIconsAreHiddenFromAssistiveTech(t *testing.T) {
	p := &serviceCatalogPage{}
	markup := app.HTMLString(p.teamWorkspaceNavigation())
	// 9 nav icons + mobile chevron + quick-budget icon, all decorative.
	// go-app renders Attr("aria-hidden", "true") as a bare aria-hidden.
	if got := strings.Count(markup, `aria-hidden`); got < 11 {
		t.Errorf("expected >=11 aria-hidden decorative glyphs in navigation, got %d: %s", got, markup)
	}
	if got := strings.Count(markup, `team-workspace-nav__icon`); got != 9 {
		t.Errorf("expected 9 navigation icons, got %d", got)
	}
}
