//go:build js && wasm

package webapp

import "inovarapp/core/adapter/httpapi"

func configuredNativePushSenders() (httpapi.AndroidPushSender, httpapi.IOSPushSender) {
	return nil, nil
}

// nativePushStatus no navegador: o push nativo é configurado no servidor;
// no WASM as duas plataformas estão sempre desabilitadas.
func nativePushStatus() (android, ios string) {
	return "disabled", "disabled"
}
