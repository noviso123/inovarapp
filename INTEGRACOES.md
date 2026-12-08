# INTEGRACOES.md — InovarApp: o que está conectado, como verificar, o que fazer quando quebrar

> Escrito em 2026-12-08 (fase de otimização total), a partir de auditoria do código
> versionado e dos prints do painel Vercel do usuário (14:11 -03).
> Fonte da verdade do agendamento: `CRON.md`. Este arquivo cobre só as ligações entre serviços.
> Nada aqui foi validado ao vivo após deploy — a validação ao vivo acontece depois do upload do lote.

## 1. Mapa das integrações

| Ligação | Mecanismo | Estado em 2026-12-08 |
|---|---|---|
| GitHub → Vercel (auto-deploy) | GitHub App da Vercel; push em `main` dispara build (`npm run build` → Go/WASM → `dist-go`) + função `api/go.go` | **Divergência local:** `main` local está 18 commits à frente e 1 atrás de `origin/main` (4afaedb) — históricos divergidos. Nada do lote local está no ar até resolver com o upload via navegador (branch nova a partir de `origin/main`, PR, merge). A integração em si não está quebrada. |
| Vercel → Supabase (dados/auth) | Env vars manuais na Vercel: `VITE_SUPABASE_URL`, `VITE_SUPABASE_ANON_KEY` (aliases; os nomes canônicos `SUPABASE_URL`/`SUPABASE_ANON_KEY` não existem na Vercel) + `SUPABASE_SERVICE_ROLE_KEY`. Lidas em `core/adapter/supabase/client.go:125-127` e `core/ui/webapp/config.go:20-39` | OK via alias. Consolidação pendente: criar os nomes canônicos com os mesmos valores, redeploy, confirmar login, só então remover os `VITE_*` (ver §5). |
| Supabase (pg_cron) → Vercel (crons) | Jobs pg_cron (migration `20261007130000_persistent_whatsapp_message_queue.sql:220-289`) chamam `POST https://inovarapp.vercel.app/api/cron/*` com `Bearer` = segredo do Vault `inovar_vercel_cron_secret`, que **precisa ter o mesmo valor do `CRON_SECRET` da Vercel** | Confirmado ativo na extração de 2026-12-08: 4 jobs `inovar-*` ativos. Verificação do valor igualado é passo pós-deploy (ver §4). |
| Vercel cron (fallback) | `vercel.json`: `/api/cron/alertas` `0 12 * * *` (12:00 UTC = 09:00 BRT). Hobby: 1 cron/dia — só cabe o essencial | OK |
| WhatsApp próprio | `WHATSAPP_OWN_URL` + `WHATSAPP_OWN_TOKEN` + `WHATSAPP_OWN_SESSION` (default `inovar`) — `core/ui/webapp/config.go:44-54` | Vars lidas; o serviço persistente de envio **não** foi confirmado pareado em produção (`ESCOPO.md`) — ver Fase 3 (W-01/W-02). |
| E-mail | Ordem: Gmail OAuth (refresh token no DB) → Resend (`EMAIL_API_KEY`+`EMAIL_FROM`) → SMTP (`EMAIL_GMAIL_USER`/`EMAIL_GMAIL_PASS`) — `core/adapter/email/resend.go:50-75` | Depende de P1-4: conectar o Google em InovarApp → Settings. Hoje o caminho vivo é o Resend. |
| Google Calendar/Contatos | `GOOGLE_CLIENT_ID`/`GOOGLE_CLIENT_SECRET` — `core/ui/webapp/main.go:417-423` | Mesmo P1-4 pendente. |
| Web Push | VAPID (`VAPID_PUBLIC_KEY` pública; `VAPID_PRIVATE_KEY`+`VAPID_SUBJECT` server-only) — `core/ui/webapp/main.go:411,452` | Verificar o selo "Needs Attention" em `VAPID_PRIVATE_KEY` no painel (ver §5). |
| Push nativo (FCM/APNs) | `FIREBASE_SERVICE_ACCOUNT_JSON`, `APNS_*` — `core/ui/webapp/nativepush_config_server.go:19-31` | **Desligado** (vars ausentes na Vercel). Só criar quando for ligar push nativo. |
| Integração Vercel↔Supabase (Marketplace) | **Não instalada.** Viável no plano Hobby, mas cria vars `NEXT_PUBLIC_*`/`POSTGRES_*` que o código Go não lê — não instalar sem revisar a lista de vars na tela de instalação | Ação no painel, só após o lote no ar (ver §5). |

## 2. Variáveis de ambiente

Regras (auditoria de 2026-12-08, evidência por arquivo:linha no relatório de otimização):

- Nomes canônicos lidos primeiro: `SUPABASE_URL`, `SUPABASE_ANON_KEY`,
  `SUPABASE_SERVICE_ROLE_KEY`. Aliases aceitos: `VITE_SUPABASE_URL`,
  `SUPABASE_PUBLISHABLE_KEY`/`VITE_SUPABASE_ANON_KEY`, `SUPABASE_SECRET_KEY`.
  `VITE_VAPID_PUBLIC_KEY` **não é lida por nada** (0 ocorrências no código) — não criar.
- Segredos server-only (nunca vão ao browser): `SUPABASE_SERVICE_ROLE_KEY`,
  `VAPID_PRIVATE_KEY`, `GOOGLE_CLIENT_SECRET`, `WHATSAPP_OWN_TOKEN`, `CRON_SECRET`,
  `EMAIL_API_KEY`, `EMAIL_GMAIL_PASS`. Públicas: `SUPABASE_URL`, `SUPABASE_ANON_KEY`,
  `VAPID_PUBLIC_KEY`.
- Defaults sem var: `WHATSAPP_OWN_SESSION=inovar`, `ALERTA_MESES=3`,
  `ALERTA_MAX_ATRASO_DIAS=180`, `PORT=:8080` (a Vercel injeta sozinha).
- Somente local (nunca no painel): `SUPABASE_MANAGEMENT_TOKEN`, `SUPPORT_ADMIN_EMAIL`,
  `SUPPORT_ADMIN_PASSWORD`, `VERCEL_TOKEN`, `GOAPP_API_BASE_URL`/`API_BASE_URL`/
  `VITE_API_BASE_URL`, `INOVAR_PDF_PREVIEW`, `INOVAR_BUDGET_PDF_PREVIEW`.

## 3. Como verificar cada integração

- **Deploy:** Vercel → Deployments → último deploy de `main` = Ready; `git log origin/main`
  reflete o lote após o upload via navegador + merge do PR.
- **Supabase:** login no app funciona (anon key/URL); `GET /api/cron/alertas` sem token → 401
  (não 500 — 500 indicaria `CRON_SECRET`/Supabase não configurado).
- **Crons:** Supabase SQL Editor → `select jobname, schedule, active from cron.job where
  jobname like 'inovar-%'` → 4 jobs ativos; Vault contém `inovar_vercel_cron_secret` com o
  mesmo valor do `CRON_SECRET` da Vercel.
- **E-mail:** enviar e-mail de teste pelo app; ver logs da função `api/go` (Resend vs OAuth vs SMTP).
- **Push:** inscrever push no app (exige `VAPID_PUBLIC_KEY` no `goappEnv`); envio de teste sem o
  erro "VAPID private key is not configured correctly".
- **WhatsApp:** `GET /api/whatsapp` → status da sessão; QR/pareamento conforme `ESCOPO.md`.

## 4. O que fazer quando quebrar

- **Deploy não dispara:** conferir divergência `main` local vs `origin/main`; conferir Vercel →
  Settings → Git (repo `noviso123/inovarapp`, branch de produção `main`); conferir `vercel.json`
  (build `npm run build`, output `dist-go`).
- **401 nos crons:** `CRON_SECRET` da Vercel ≠ Vault `inovar_vercel_cron_secret` — igualar os
  dois e redeploy.
- **500 em `/api/cron/*`:** `CRON_SECRET` ou Supabase não configurados — ver logs da função e §2.
- **Login falha:** conferir `VITE_SUPABASE_URL`/`VITE_SUPABASE_ANON_KEY` (ou canônicos) na
  Vercel + redeploy.
- **"Needs Attention" numa var:** ler o motivo no selo; checar valor nos 3 ambientes; redeploy
  se a var foi editada após o último deploy; testar a função correspondente (ver §5).
- **Push nativo não chega:** esperado — vars FCM/APNs ausentes; criar só quando for ligar o recurso.

## 5. Pendências no painel / do usuário (não resolvidas em código)

1. **`VITE_VAPID_PUBLIC_KEY` — remover.** Não é lida por nada (0 ocorrências no código).
   Vercel → Settings → Environment Variables → `VITE_VAPID_PUBLIC_KEY` → Delete.
   Não precisa redeploy (nada a lia).
2. **`WHATSAPP_OWN_SESSION` — remover (opcional, efeito zero).** O código usa `"inovar"` como
   fallback quando vazia (`core/ui/webapp/config.go:44-47`). Só manter se quiser a sessão
   explícita no painel.
3. **Consolidar `VITE_SUPABASE_URL`/`VITE_SUPABASE_ANON_KEY` → canônicos (2 passos, NÃO remover
   direto — hoje são os únicos nomes de URL/anon key na Vercel e remover quebra o login).**
   Passo 1: criar `SUPABASE_URL` e `SUPABASE_ANON_KEY` com os **mesmos valores**, em
   Production/Preview/Development, e redeploy. Passo 2: confirmar login funcionando e só então
   apagar as `VITE_*`.
4. **"Needs Attention" em 4 vars — verificar no painel** (`VAPID_PRIVATE_KEY`,
   `GOOGLE_CLIENT_SECRET`, `EMAIL_API_KEY`, `SUPABASE_SERVICE_ROLE_KEY`). O selo normalmente
   indica: valor vazio/ausente num dos ambientes; var editada após o último deploy; ou formato
   inválido (ex.: `VAPID_PRIVATE_KEY` precisa decodificar para exatos 32 bytes base64url;
   `SUPABASE_SERVICE_ROLE_KEY` no formato novo `sb_secret_*` vs JWT legado — o código aceita
   os dois). Passos: clicar na var e ler o motivo literal do selo → conferir os 3 ambientes →
   redeploy se a var foi editada após o último deploy → teste funcional por var (push de teste;
   conectar Google; e-mail de teste com OAuth desconectado; `/api/cron/alertas` sem token = 401).
5. **Integração Vercel↔Supabase (Marketplace) — decidir após o lote no ar.** Vercel →
   Integrations → Marketplace → Supabase → Add Integration → na tela de revisão, anotar
   exatamente quais vars ela vai criar e comparar com §2; só confirmar se nenhuma var viva for
   sobrescrita com valor diferente; depois, redeploy + teste de login.
6. **P1-4 (usuário):** conectar o Google em InovarApp → Settings → "E-mail do sistema · Google" →
   "Conectar com Google"; depois remover `EMAIL_GMAIL_PASS` da Vercel e revogar a senha de app no Google.
7. **Rotação da chave secreta do Supabase (usuário):** a secret key apareceu em screenshots em
   2026-12-08 — girar em Supabase → Settings → API Keys após o deploy.
8. **Logo do projeto na Vercel — L-11 (só no painel; a API da Vercel não expõe campo de logo,
   não é verificável em código nem por deploy).** Vercel → projeto `inovarapp` → Settings →
   General → secção do nome/logo do projeto → subir
   `core/ui/webapp/static/web/icon-512.png` (512×512, floco amarelo sobre `#0B2D4E`, a
   mesma marca do favicon/OG/manifest). Não precisa redeploy (é metadado do projeto, não
   do deploy). Conferência: o logo passa a aparecer no dashboard da Vercel e nos
   e-mails/notificações do projeto.
9. **URLs e proteção de preview — O-15 (decisões; `vercel.json` é JSON estrito e não aceita
   comentários).** `cleanUrls` e `trailingSlash` ficam DESLIGADOS (padrão): o único caminho
   com barra final é `/downloads/` (redirect 301 explícito em `vercel.json`, travado por
   teste em `api/go_test.go`); `trailingSlash: true` global redirecionaria `/d/:code` e
   `/api/*` e quebraria os rewrites; `cleanUrls: true` criaria variantes duplicadas de
   `/termos.html` e `/privacidade.html` (linkadas com `.html` no sitemap e no canonical)
   sem benefício. **Proteção de preview (painel):** Vercel → projeto `inovarapp` →
   Settings → Deployment Protection → Vercel Authentication (exige login para ver
   deployments de preview; a produção continua pública). Não precisa redeploy.
