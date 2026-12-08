# Scripts — O-17

## Cross-platform (Windows, macOS e Linux)

| Script | Uso |
|---|---|
| `vercel-build.mjs` | Build de produção (`npm run build`) |
| `run-dev.mjs` | Dev local (`npm run dev`, `dev:go`, `preview`): despacha para `run-go.ps1` no Windows e `run-go.sh` nos demais |
| `run-go.sh` / `build-web.sh` | Dev local POSIX (compila o WASM e sobe `go run ./cmd/web`, porta `PORT` ou 8080) |
| `build-ios-cloud.mjs` | Build iOS na nuvem |
| `generate-og-image.py`, `generate-pwa-screenshots.py` | Geração de assets de marca (PIL) |

## Windows-only (PowerShell)

Estes scripts dependem de caminhos e ferramentas do Windows
(`LOCALAPPDATA`, `Program Files`, `.exe`, Android Studio) e não têm
equivalente POSIX — rodar neles fora do Windows não é suportado:

- `run-go.ps1`, `build-web.ps1` — dev local no Windows (espelhos de
  `run-go.sh` / `build-web.sh`)
- `build-android.ps1`, `build-android-release.ps1` — build Android
  (requer Android SDK Platform 36 + JDK 21+)
- `build-ios.ps1`, `build-mobile.ps1` — sync/build Capacitor
- `install-desktop.ps1`, `package-desktop.ps1`, `uninstall-desktop.ps1` —
  empacotamento desktop (Wails/Windows)
- `prepare-downloads.ps1` — preparação de downloads

Os comandos `npm run mobile:*` (exceto `mobile:android`, que é só
`cap open android`) usam esses scripts e, portanto, também são
Windows-only. Mobile nativo é PWA-only (ver O-21): o iOS compila sem
assinatura no CI (`.github/workflows/ios-build.yml`, artefato
`InovarApp-iOS-unsigned-build-*`, retenção de 3 dias), mas esse arquivo
não é instalável — falta assinatura Apple Developer + App Store/TestFlight.
O APK Android nunca teve um build comprovado (sem CI de Android; o script
`build-android.ps1` exige Windows + Android SDK 36 + JDK 21 e nunca foi
executado com prova). O canal suportado é a Web/PWA, declarado em
`public/downloads/index.html`.
