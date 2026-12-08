//go:build js && wasm

package webapp

import "inovarapp/core/adapter/whatsapp"

// directWhatsAppSender is a stub for the WASM build: the serverless
// whatsmeow sender (whatsmeow + pgx) must never be compiled into
// app.wasm. The browser build always uses the legacy transport; the
// server build (whatsapp_direct_native.go) provides the real sender.
func directWhatsAppSender() whatsapp.MessageSender {
	return nil
}
