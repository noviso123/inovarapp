package webapp

import (
	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// dialogFocusableSelector lists the elements Tab can reach inside a dialog.
const dialogFocusableSelector = `a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])`

// dialogTitleID returns the id of a dialog's title element, referenced by
// the dialog's aria-labelledby (A-06).
func dialogTitleID(dialogID string) string {
	return dialogID + "-title"
}

// disabledReasonHint renders the reason a button is disabled (A-20), in
// the same pattern as the appointment save hint (A-11): a status paragraph
// the button references via aria-describedby. It renders nothing when the
// button is enabled.
func disabledReasonHint(id, reason string, disabled bool) app.UI {
	if !disabled || reason == "" {
		return app.Div()
	}
	return app.P().ID(id).Class("auth-dialog__intro").Role("status").Body(app.Text(reason))
}

// dialogKeyHandler handles Escape (close the dialog) and Tab (keep the
// focus inside the dialog) for an accessible dialog (A-06). It is safe to
// call outside the browser: without a DOM the key lookup is empty and the
// trap finds no elements.
func dialogKeyHandler(dialogID string, onClose app.EventHandler) app.EventHandler {
	return func(ctx app.Context, event app.Event) {
		switch event.Get("key").String() {
		case "Escape":
			event.PreventDefault()
			if onClose != nil {
				onClose(ctx, event)
			}
		case "Tab":
			trapDialogTab(event, dialogID)
		}
	}
}

// trapDialogTab wraps Tab navigation inside the dialog: Tab on the last
// focusable element moves to the first, Shift+Tab on the first moves to
// the last. With no focusable elements the Tab is swallowed.
func trapDialogTab(event app.Event, dialogID string) {
	dialog := app.Window().GetElementByID(dialogID)
	if !dialog.Truthy() {
		return
	}
	items := dialog.Call("querySelectorAll", dialogFocusableSelector)
	if !items.Truthy() {
		return
	}
	count := items.Get("length").Int()
	if count == 0 {
		event.PreventDefault()
		return
	}
	active := app.Window().Get("document").Get("activeElement")
	index := -1
	for i := 0; i < count; i++ {
		if items.Index(i).Equal(active) {
			index = i
			break
		}
	}
	switch {
	case event.Get("shiftKey").Bool() && index <= 0:
		event.PreventDefault()
		items.Index(count - 1).Call("focus")
	case !event.Get("shiftKey").Bool() && index == count-1:
		event.PreventDefault()
		items.Index(0).Call("focus")
	}
}

// dialogBackdropClick closes the dialog only when the click lands on the
// backdrop itself, not on content bubbling up from the panel (A-06).
func dialogBackdropClick(onClose app.EventHandler) app.EventHandler {
	return func(ctx app.Context, event app.Event) {
		if onClose == nil {
			return
		}
		target, current := event.Get("target"), event.Get("currentTarget")
		if target.Truthy() && current.Truthy() && target.Equal(current) {
			onClose(ctx, event)
		}
	}
}

// dialogFocusAnchor mounts with the dialog and moves keyboard focus to the
// dialog panel itself (tabindex="-1"), so screen readers announce the
// dialog title referenced by aria-labelledby (A-06).
type dialogFocusAnchor struct {
	app.Compo

	dialogID string
}

func (a *dialogFocusAnchor) OnMount(ctx app.Context) {
	if !app.IsClient {
		return
	}
	if el := app.Window().GetElementByID(a.dialogID); el.Truthy() {
		el.Call("focus")
	}
}

func (a *dialogFocusAnchor) Render() app.UI {
	return app.Span().Attr("aria-hidden", "true")
}
