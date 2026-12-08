package webapp

import (
	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// teamSectionTitleID identifies the main heading of the current team view.
// Every team view renders its heading with this ID so that, when the user
// changes sections, keyboard focus can move to the new section (A-01).
// Only one view is rendered at a time, so the ID is unique in the DOM.
const teamSectionTitleID = "team-section-title"

// teamSectionHeading renders the main heading of a team view and, when the
// page flag teamFocusSectionOnMount is set (i.e. the user just changed
// sections from the navigation), moves keyboard focus to it once mounted.
// The heading is focusable with tabindex="-1" so focusing it does not add
// it to the natural tab order.
type teamSectionHeading struct {
	app.Compo

	page      *serviceCatalogPage
	level     int // 1 = H1, 2 = H2
	className string
	text      string
	// focusTarget marks the view's main heading: only it carries
	// id="team-section-title" and tabindex="-1". Secondary headings
	// (e.g. the contact center embedded in the dashboard) render the
	// same text without the ID so the DOM never has duplicate IDs.
	focusTarget bool
}

func (h *teamSectionHeading) OnMount(ctx app.Context) {
	if !app.IsClient {
		return
	}
	if h.page != nil && h.page.teamFocusSectionOnMount {
		h.page.teamFocusSectionOnMount = false
		focusTeamSectionTitle()
	}
}

func (h *teamSectionHeading) Render() app.UI {
	if h.level == 1 {
		if h.focusTarget {
			return app.H1().ID(teamSectionTitleID).TabIndex(-1).Class(h.className).Body(app.Text(h.text))
		}
		return app.H1().Class(h.className).Body(app.Text(h.text))
	}
	if h.focusTarget {
		return app.H2().ID(teamSectionTitleID).TabIndex(-1).Class(h.className).Body(app.Text(h.text))
	}
	return app.H2().Class(h.className).Body(app.Text(h.text))
}

// focusTeamSectionTitle moves keyboard focus to the current section heading,
// falling back to the section container when the view has no heading yet.
// Safe to call outside the browser: without a DOM the lookup is falsy and
// nothing happens.
func focusTeamSectionTitle() {
	if el := app.Window().GetElementByID(teamSectionTitleID); el.Truthy() {
		el.Call("focus")
		return
	}
	if el := app.Window().GetElementByID("team-operations"); el.Truthy() {
		el.Call("focus")
	}
}
