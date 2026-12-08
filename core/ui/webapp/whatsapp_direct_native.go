//go:build !js || !wasm

package webapp

import (
	"log"

	"inovarapp/core/adapter/whatsapp"
	"inovarapp/core/adapter/whatsappsender"
)

// directWhatsAppSender builds the serverless whatsmeow sender (Fase 3,
// W-01) from WHATSAPP_DB_DSN, or nil when the env is absent/invalid — in
// which case the app keeps the legacy HTTP transport (Render).
//
// This file is server-only on purpose: whatsmeow and pgx must never enter
// the WASM binary (see whatsapp_direct_wasm.go). The same instance is
// shared by the queue drain and the /api/whatsapp status/health endpoint.
func directWhatsAppSender() whatsapp.MessageSender {
	dsn := configuredValue("WHATSAPP_DB_DSN")
	if dsn == "" {
		return nil
	}
	sender, err := whatsappsender.New(whatsappsender.Config{
		DSN:       dsn,
		SessionID: configuredValue("WHATSAPP_OWN_SESSION"),
	})
	if err != nil {
		// Never log the DSN value: New only returns validation errors,
		// and this message carries no credential.
		log.Printf("whatsapp direto indisponível: %v", err)
		return nil
	}
	return sender
}
