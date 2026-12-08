package webapp

import (
	"os"
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/domain"
)

// A-05: focus outlines use #0284c7 (4,6:1 on white, 4,7:1 on the dark navy
// nav — above the WCAG 2.4.11 3:1 minimum) instead of #38bdf8 (2,14:1),
// and no navigation link suppresses its outline.
func TestFocusOutlinesMeetContrast(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	if strings.Contains(text, "outline: 3px solid #38bdf8") {
		t.Errorf("focus outline still uses low-contrast #38bdf8")
	}
	if strings.Contains(text, "outline: 3px solid rgb(56 189 248 / 24%)") {
		t.Errorf("soft focus outline still uses low-contrast #38bdf8 at 24%%")
	}
	if !strings.Contains(text, "outline: 3px solid #0284c7") {
		t.Errorf("expected the global #0284c7 focus outline")
	}
	if strings.Contains(text, "outline: none") {
		t.Errorf("a rule still suppresses the focus outline (outline: none)")
	}
}

// A-07: the service-card eyebrow uses #047857 (5,21:1 on white) instead of
// #059669 (3,77:1).
func TestServiceCardEyebrowMeetsContrast(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	if !strings.Contains(text, ".service-card__eyebrow { margin: 0; color: #047857;") {
		t.Errorf("service-card eyebrow should use #047857")
	}
}

// A-32: the empty state text is #e2e8f0 (4,51:1 on the worst-case blended
// background — rgb(15 23 42 / 65%) over white — and 14,48:1 on dark navy),
// replacing #94a3b8 (2,17:1 on the blended background). Visual check
// stays pending post-deploy.
func TestPortalEmptyStateMeetsContrast(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	if !strings.Contains(text, ".portal-section__empty, .portal-section__error { margin: 0; padding: 22px; border: 1px solid rgb(148 163 184 / 14%); border-radius: 14px; background: rgb(15 23 42 / 65%); color: #e2e8f0;") {
		t.Errorf("portal empty state should use #e2e8f0")
	}
}

// A-28: cancel and delete are visually distinct — cancel is neutral
// (status change, record kept), delete is solid danger (permanent
// removal) and pushed to the far end of the budget card actions.
// Visual confirmation stays pending post-deploy.
func TestCancelAndDeleteActionsAreVisuallyDistinct(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	for _, want := range []string{
		".team-budget-card-actions > .team-budget-delete-action {",
		"margin-left: auto;",
		".team-service-delete-action { border: 1px solid #b42332; background: #b42332; color: #fff; }",
		".team-service-cancel-action { border: 1px solid #cbd5e1; background: #f8fafc; color: #475569; }",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("inovar.css missing %q", want)
		}
	}
	if strings.Contains(text, ".team-budget-card-actions > .team-budget-cancel-action,\n.inovar-app--team .team-budget-card-actions > .team-budget-delete-action") {
		t.Errorf("budget card cancel/delete must no longer share one red style")
	}

	approved := domain.BudgetEstimate{ID: "b1", Status: domain.BudgetApproved, ClientName: "Ana"}
	markup := app.HTMLString((&serviceCatalogPage{}).detailedTeamBudgetCard(approved))
	for _, want := range []string{"team-budget-cancel-action", "team-budget-delete-action"} {
		if !strings.Contains(markup, want) {
			t.Errorf("budget card missing class %q", want)
		}
	}
	agenda := (&serviceCatalogPage{}).teamAgendaCard(teamAgendaItem{ID: "s1", Status: "AGENDADO", Source: map[string]any{"id": "s1", "status": "AGENDADO"}})
	markup = app.HTMLString(agenda)
	for _, want := range []string{"team-service-cancel-action", "team-service-delete-action"} {
		if !strings.Contains(markup, want) {
			t.Errorf("agenda card missing class %q", want)
		}
	}
}

// A-24: the weekly calendar scroll region is keyboard-reachable, and the
// mobile workspace keeps its bottom clearance above the 72px bottom menu
// including the safe-area inset. Visual check of the menu coverage stays
// pending post-deploy.
func TestWeeklyCalendarScrollRegionIsKeyboardReachable(t *testing.T) {
	p := &serviceCatalogPage{teamAgendaWeek: "2026-10-05"}
	markup := app.HTMLString(p.teamWeeklyCalendar(nil))
	for _, want := range []string{
		`class="team-calendar__week"`,
		`tabindex="0"`,
		`role="region"`,
		`aria-label="Semana da agenda — role para ver os demais dias"`,
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("weekly calendar missing %q", want)
		}
	}
}

func TestMobileWorkspaceClearsBottomMenuWithSafeArea(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	if !strings.Contains(string(css), "padding-bottom: calc(82px + env(safe-area-inset-bottom))") {
		t.Errorf("mobile workspace padding-bottom must clear the bottom menu including the safe area")
	}
}

// A-23: explicit tablet breakpoints at 1024px and 768px for the team
// grids. Visual verification at those widths stays pending post-deploy.
func TestTabletBreakpointsExist(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	for _, want := range []string{
		"@media (max-width: 1024px)",
		"@media (max-width: 768px)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("inovar.css missing breakpoint %q", want)
		}
	}
}

// A-14: on mobile the quick actions stay visible — only the "Novo
// Orçamento" button is hidden (the quick-budget button already covers it),
// so the "＋ Cliente" shortcut survives at <=900px.
func TestMobileNavKeepsClientShortcut(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	if strings.Contains(text, ".topbar--team .team-workspace-nav__actions { display: none; }") {
		t.Errorf("mobile nav must not hide the quick actions entirely")
	}
	if !strings.Contains(text, ".topbar--team .team-workspace-nav__action--primary { display: none; }") {
		t.Errorf("mobile nav should hide only the duplicate budget action")
	}
}

// A-13: the mobile bottom nav signals that it scrolls (fade at the right
// edge) instead of hiding the overflow silently; labels grow from 9px.
func TestMobileNavSignalsHorizontalScroll(t *testing.T) {
	css, err := os.ReadFile("static/web/inovar.css")
	if err != nil {
		t.Fatalf("read inovar.css: %v", err)
	}
	text := string(css)
	if !strings.Contains(text, "mask-image: linear-gradient(to right, #000 calc(100% - 28px), transparent)") {
		t.Errorf("mobile nav links should fade at the right edge to signal more items")
	}
	if strings.Contains(text, ".topbar--team .team-workspace-nav__link { min-height: 50px; font-size: 9px; }") {
		t.Errorf("mobile nav labels should be larger than 9px")
	}
}
