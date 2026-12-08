//go:build !js || !wasm

package webapp

import (
	"log"
	"sync"

	"inovarapp/core/adapter/httpapi"
	"inovarapp/core/adapter/nativepush"
)

var platformPushSenderOnce sync.Once
var configuredAndroidSender httpapi.AndroidPushSender
var configuredIOSSender httpapi.IOSPushSender

// Estado do push nativo por plataforma (O-20): antes os senders viravam
// nil em silêncio — sem credenciais e com credenciais inválidas eram
// indistinguíveis, e /api/health não mostrava nada.
//   - "disabled": sem credenciais configuradas;
//   - "configured": sender pronto;
//   - "error": credenciais presentes mas inválidas (ver o log do servidor).
var androidPushState = "disabled"
var iosPushState = "disabled"

// nativePushStatus devolve o estado do push nativo por plataforma, para o
// /api/health. Chama configuredNativePushSenders para garantir que o Once
// já rodou antes de ler o estado.
func nativePushStatus() (android, ios string) {
	configuredNativePushSenders()
	return androidPushState, iosPushState
}

func configuredNativePushSenders() (httpapi.AndroidPushSender, httpapi.IOSPushSender) {
	platformPushSenderOnce.Do(func() {
		if credentials := configuredValue("FIREBASE_SERVICE_ACCOUNT_JSON"); credentials != "" {
			sender, err := nativepush.New([]byte(credentials), nil)
			if err != nil {
				androidPushState = "error"
				log.Printf("Android push disabled: invalid Firebase service account (%v)", err)
			} else {
				androidPushState = "configured"
				configuredAndroidSender = sender
			}
		}
		if configuredValue("APNS_TEAM_ID") != "" || configuredValue("APNS_KEY_ID") != "" || configuredValue("APNS_AUTH_KEY") != "" {
			sender, err := nativepush.NewAPNs(nativepush.APNsConfig{
				TeamID: configuredValue("APNS_TEAM_ID"), KeyID: configuredValue("APNS_KEY_ID"),
				BundleID: configuredValue("APNS_BUNDLE_ID"), PrivateKey: configuredValue("APNS_AUTH_KEY"),
				Environment: configuredValue("APNS_ENVIRONMENT"),
			}, nil)
			if err != nil {
				iosPushState = "error"
				log.Printf("iOS push disabled: invalid APNs configuration (%v)", err)
			} else {
				iosPushState = "configured"
				configuredIOSSender = sender
			}
		}
	})
	return configuredAndroidSender, configuredIOSSender
}
