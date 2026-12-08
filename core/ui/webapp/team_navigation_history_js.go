//go:build js && wasm

package webapp

import (
	"syscall/js"
)

// pushTeamSectionURL records a team section change in the browser history
// with pushState (A-12), so the back button returns to the previous section
// instead of leaving the app. go-app only exposes ReplaceURL, which cannot
// create a history entry, so this uses the History API directly.
// app.Window().URL() reads location.href live, so go-app stays in sync.
func pushTeamSectionURL(fragment string) {
	history := js.Global().Get("history")
	if !history.Truthy() {
		return
	}
	history.Call("pushState", nil, "", "#"+fragment)
	if meta := js.Global().Get("document").Call("querySelector", `meta[property="og:url"]`); meta.Truthy() {
		meta.Call("setAttribute", "content", js.Global().Get("location").Get("href").String())
	}
}
