//go:build !js || !wasm

package webapp

// pushTeamSectionURL is a no-op outside the browser (A-12); history only
// exists in the WebAssembly build.
func pushTeamSectionURL(fragment string) {}
