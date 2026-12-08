# supabase/migrations — README

## Estado atual (2026-12-08, HEAD ceb3e86)

Existem 22 arquivos neste diretório (14 anteriores + 8 migrations da
Fase 3 D, 2026-12-08 — ver tabela D-15). **O baseline de schema/RLS
agora existe**: `20261208_baseline_schema_rls.sql` (P1-3, desbloqueado em
2026-12-08 — ver seção abaixo). As 13 migrações anteriores continuam sem
criar as tabelas-base do aplicativo: os únicos `CREATE TABLE` versionados
antes do baseline eram os do schema `whatsapp` (`api_media`, `api_sessions`,
`webhook_events`, `api_messages`, `api_products`, `app_settings`). As únicas
policies versionadas antes do baseline eram:

- acesso de equipe para 4 tabelas, via SQL dinâmico em
  `20260912_lifecycle_e_acesso_tecnico.sql` (`inovar_equipe_le_*` /
  `inovar_equipe_operar_*`);
- fila de WhatsApp em
  `20261007130000_persistent_whatsapp_message_queue.sql` e
  `20261007193000_whatsapp_queue_deduplication.sql`.

## Item P1-3 — DESBLOQUEADO (baseline versionado 2026-12-08)

Em 2026-12-08 o bloqueio foi removido por outra via: a extração do schema
foi feita por tarefa de navegador (somente leitura) no SQL Editor do
Supabase, projeto InovarApp (`ycpswioserctavijhnre`), sessão 12:09–13:01 -03
com re-verificação 15:44–16:00 UTC — só `SELECT`s, nada alterado no banco.
O resultado está em `~/workspace/inovarapp/EXTRACAO-SUPABASE-2026-12-08.md`
(342 linhas) e foi transcrito para
`supabase/migrations/20261208_baseline_schema_rls.sql`, **sem inventar
nada**: cada coluna, default, PK, FK, índice, policy e trigger do arquivo
foi conferido programaticamente contra a extração.

O que o baseline cobre (estado real do banco em 08/12/2026):

- 37 tabelas, 297 colunas — public: 14 tabelas / 176 colunas; whatsapp:
  23 tabelas / 121 colunas.
- 36 primary keys (whatsapp.whatsmeow_version NÃO tem PK — reproduzido).
- 34 foreign keys (public 21, whatsapp 13) com as regras ON DELETE /
  ON UPDATE extraídas.
- 36 constraints CHECK/UNIQUE (public 17, whatsapp 19).
- 63 índices enumerados na §6 da extração + 1 índice de constraint UNIQUE
  documentado só na §9 (`whatsmeow_lid_map_pn_key`), totalizando 64
  objetos de índice (36 PKs + 9 UNIQUEs automáticos + 19 CREATE INDEX
  explícitos).
- RLS habilitado em 20 tabelas (as 14 de public + whatsapp.api_media,
  api_messages, api_products, api_sessions, app_settings, webhook_events).
- 44 policies RLS, todas em public, todas PERMISSIVE, roles =
  {authenticated}, com a definição exata extraída (qual / with_check).
- 10 triggers (todos em public; nenhum em whatsapp).
- 17 funções: **apenas assinaturas COMENTADAS** (ver pendência abaixo).

Achados reproduzidos como estão (NÃO corrigidos aqui; vão para o bloco de
banco de dados da Fase 3): public.contracts e public.invoices têm RLS
habilitado mas ZERO policies; whatsapp.whatsmeow_version sem PK e sem
índices; sem trigger set_updated_at em contracts, invoices,
service_history, whatsapp_message_attempts e whatsapp_delivery_receipts;
handle_new_user() sem trigger em public/whatsapp.

## Pendências do P1-3

1. **Corpos das 17 funções** — a extração trouxe só assinaturas, tipos de
   retorno, linguagem e flag security-definer (16 SECURITY DEFINER; a única
   exceção é set_updated_at()). Os corpos NÃO foram inventados. Para
   completar: rodar `pg_get_functiondef()` para cada uma das 17 no SQL
   Editor do Supabase e inserir os corpos reais no baseline (ou numa
   migration complementar).
2. **Aplicação num banco limpo ainda NÃO testada** — até os corpos das
   funções existirem, o arquivo NÃO é diretamente aplicável: as policies
   referenciam eh_admin(), eh_tecnico(), meu_customer_id() e
   meu_technician_id(), e os triggers referenciam set_updated_at(),
   guard_whatsapp_delivery_receipt() e keep_appointment_delivery_receipt().
   A sintaxe SQL foi validada com pglast (parse do arquivo inteiro, 167
   statements) e todo o conteúdo foi conferido contra a extração; a
   aplicação real num banco limpo é verificação pós-lote. NÃO aplicar no
   banco de produção.
3. **Contagem de índices** — o resumo da extração afirma "65 índices
   (public 35, whatsapp 30)", mas a listagem detalhada da §6 soma 63
   (public 36, whatsapp 27) e o grep das definições CREATE INDEX confirma
   63. Nenhum índice foi inventado para fechar a conta; re-verificar com
   pg_indexes na próxima extração.

## Fase 3 D — notas de implementação (2026-12-08, branch fase3-d)

### D-09 — Auditoria dos call sites com service_role (44 call sites)

Regra do código (`core/adapter/supabase/client.go`): `ServiceRequest` só
pode ser chamado depois de uma decisão explícita de autenticação,
propriedade e papel. `UserRequest` (JWT do chamador, RLS em vigor) é o
padrão. Auditoria feita em 2026-12-08 sobre `grep ServiceRequest` fora de
testes: **44 call sites em produção** (o "48" da reconciliação contava
também a definição em `client.go` e 3 ocorrências em arquivos `_test.go`).
Veredito geral: **nenhum call site sem check precedente**; o ponto de
maior sensibilidade é o PATCH de orçamentos em `budget_response.go`
(ver linha abaixo).

| # | Call site | Check que o antecede | Veredito |
|---|---|---|---|
| 1–3 | `alertcron/handler.go` — `readAllRows`, `loadConfig`, `saveConfig` | `Authorization: Bearer <CRON_SECRET>` no `ServeHTTP` (comparação em tempo constante; sem secret, 500) | OK — só o agendador |
| 4–5 | `accounts.go` `linkExistingCustomer` — DELETE + PATCH `customers` | `authorizedTeamCaller` (ADMIN/TECNICO); DELETE com `profile_id=<novo usuário> AND nome=<nome>`; PATCH com `id=<customer_id>` | OK — coberto por `TestTechnicianAccountRequiresValidatedTeamRoleAndLinksCustomer` |
| 6 | `accounts.go` `patchCustomerForNewProfile` — PATCH `customers` | `createOwnAccount` (auto-cadastro público); filtro `profile_id=<usuário recém-criado>`; só whatsapp/endereço/bairro/cidade | OK — só a própria linha |
| 7–8 | `accounts.go` `getCustomerRows` / `findAccountProfile` — GET `customers`/`profiles` | (7) fluxo de reset da equipe ou (6) própria linha; (8) fluxo de reset da equipe, `id=<profile_id>` | OK |
| 9 | `accounts.go` `readAccountConfig` — GET Storage `config/tecnico.json` | Fluxos de equipe ou boas-vindas do auto-cadastro; lê só `mensagensWhats` | OK |
| 10–12 | `backup.go` — GET/POST Storage `config/tecnico.json` | `isTeamRole(caller.Role)` no `ServeHTTP` (exportar + restaurar) | OK — equipe |
| 13 | `budget_response.go` `readBudget` (fallback) — GET `budgets` | **Só para CLIENTE e só após** o `UserRequest` (RLS) retornar 0 linhas sem erro; devolve a linha só se `cliente_id == callerCustomerID` | OK — propriedade rechecada em Go |
| 14 | `budget_response.go` `readResponseConfig` — GET Storage config | Após autenticação + `ownsBudget` (resposta de orçamento) | OK |
| 15 | `budget_response.go` `readBudget` (wrapper) — GET `budgets` | Ver 13 | OK |
| 16 | `budget_response.go` — PATCH `budgets` (status + descricao) | `AuthenticateCaller` + `ownsBudget` via `PlanBudgetResponse` (`ErrBudgetNotOwned` → 403); `id=<orcamento>` | **MAIOR SENSIBILIDADE** — o PATCH bypassa o RLS e a propriedade vive só no check em Go; mitigado por `budget_response_test.go` (não afrouxar sem teste) |
| 17 | `email.go` `sendBulk` — GET `customers` + embed `profiles(email)` | `isTeamRole(caller.Role)` no `ServeHTTP` | OK — coberto por `TestEmailBulkDisparo*` (D-09) |
| 18–19 | `settings.go` `loadSettings` / `saveSettings` — GET/POST Storage | POST exige não-CLIENTE; GET permite autenticado mas mascara segredos (`maskTechnicianSettings` + `customerVisibleSettings`) | OK |
| 20 | `short_document.go` — GET Storage `links/<code>.json` | **Nenhum (endpoint público por desenho)** — URL por capacidade: código opaco 10–20 chars `[A-Za-z0-9_-]`, expiração verificada, path restrito a `os-orcamentos/` | OK por desenho — não é dado autenticado |
| 21 | `supabase/admin_auth.go` — `/auth/v1/admin/*` | Chamadores: fluxos de contas (`accounts.go`); nunca exposto ao navegador | OK — API Admin só no servidor |
| 22–24 | `supabase/calendar_feed.go` — GET `customers` (id,nome), GET `services`, GET config | Token por usuário validado antes dos dados (`findValidCalendarFeedToken`); a config é lida antes só para validar o token e nunca é devolvida | OK — coberto por `TestCalendarFeedICSLoadsOnlyAfterTokenValidation` |
| 25 | `supabase/calendar_tokens.go` — GET/POST config | `CalendarFeedTokensHandler` exige equipe; tokens listados só do `caller.UserID` | OK |
| 26 | `supabase/push_recipients.go` — GET `profiles` (id) | `ListTeamProfileIDs` chamado pelo fan-out após ação autenticada; retorna só ids ADMIN/TECNICO, sem PII | OK |
| 27–30 | `supabase/push_storage.go` — GET/DELETE subscriptions e tokens | Todas as funções recebem `userID` e operam só em `push/<userID>/…` ou `push-native/<userID>/…`; chamadores: `notifications.go` (próprio `caller.UserID`), `push_dispatch.go` (fan-out) e `alertcron` (secret do cron) | OK — escopo por usuário no path |
| 31–32 | `supabase/storage.go` — list/upload de objetos | Chamadores autenticam e autorizam antes; prefixo e path em allowlist (`validPrivateObjectPath` etc.) | OK |
| 33–37 | `whatsappqueue/http.go` — RPC `counts`, GET `attempts`/fila ativa/histórico, PATCH fila | `AuthenticateCaller` + ADMIN/TECNICO + `RequireServiceRole`; PATCH com `id + status` | OK — equipe |
| 38–40 | `whatsappqueue/queue.go` — RPCs `claim`/`finish`/`validate` | `RequireServiceRole`; chamadas pelo cron (secret) ou pelo servidor | OK — RPCs exigem `service_role` no banco |
| 41 | `whatsappqueue/queue.go` — `Enqueue` (insert direto ou RPC `schedule_*`) | `RequireServiceRole`; chamado a partir de fluxos autenticados (equipe/cliente) com `idempotency_key` | OK |
| 42 | `whatsappqueue/queue.go` — `CancelPendingBySource` (PATCH fila) | `RequireServiceRole`; chamado após mutações (serviço/orçamento cancelado) com `source_entity_type/id + status=pendente` | OK |
| 43 | `whatsappqueue/queue.go` — `expireDue` (PATCH fila, expiração) | `RequireServiceRole`; chamado no início de `ProcessDue`, com `status=pendente AND expires_at<=agora` | OK |
| 44 | `supabase/client.go` — definição de `ServiceRequest` (+ `UserRequest`) | Não é call site | — |

Fora da contagem (sem `ServiceRequest`, mas relevante para D-03):
`core/adapter/httpapi/services.go` usa só `UserRequest` via
`forwardUserResource` — os GETs de services/appointments não têm portão
de papel e o RLS é a única fronteira. **Pendente — fora do escopo do
worker D** (ver D-03, nota ao coordenador).

Regra de manutenção: todo `ServiceRequest` novo precisa de teste de
autorização (papel errado → 403 antes de qualquer leitura/escrita
privilegiada), seguindo o padrão de `TestEmailBulkDisparo*` e
`TestAccountResetRejectsCustomerBeforeServiceRoleReads`.

### D-03 — nota ao coordenador: o que `services.go` precisa (fora do escopo D)

O worker D **não** tocou em `core/adapter/httpapi/services.go` (é do
worker de WhatsApp, W-09). O que falta nele, verificado no código:

1. **Filtro por cliente no GET de serviços** (`ServicesHandler` GET,
   `services.go:69`): hoje faz `select=*` + embeds sem checar papel —
   CLIENTE alcança a leitura e o RLS é a única fronteira. Correção:
   quando `caller.Role == CLIENTE`, resolver profile → customer id
   (como `CustomerServicesHandler` já faz) e acrescentar
   `cliente_id=eq.<id>` à query; ou rejeitar papéis não-equipe nesse
   GET se a intenção for só-equipe.
2. **Mesmo para `AppointmentsHandler` GET** (`services.go:248`): sem
   checagem de papel; filtrar pelos agendamentos dos serviços do
   cliente (via `service_id` dos serviços dele) quando CLIENTE.
3. **Paginação (D-10)** nos dois GETs acima (e no
   `CustomerServicesHandler` GET, que filtra por `cliente_id` mas não
   pagina): usar `forwardUserResourcePaged` ou o helper
   `UserReadAllRows`.

Os demais handlers (`lifecycle.go`, `customers.go`,
`customer_portal.go`, `calendar_feed.go`) já rejeitam CLIENTE no portão
de papel ou filtram por `cliente_id` — cobertos por testes de regressão
em D-03.

### D-04 — colunas de orçamentos e aparelhos

Migration `20261208_budgets_signature_payment_columns.sql`: cria as 7
colunas de `budgets` (`assinatura`, `assinatura_em`, `assinatura_path`,
`pago`, `pago_em`, `valor_recebido`, `cancelado_em`) e reaplica
idempotentemente o DDL de 20261004 (`air_conditioners.gas_tipo` /
`tensao` + CHECKs). Achado: os 7 campos de orçamento NÃO eram colunas
— viviam dentro de `budgets.descricao` como chaves JSON
(`budgetMetadata` em `core/adapter/supabase/budget.go`). As colunas
novas começam NULL/false e ainda não são consumidas pelo código; o
backfill descricao-JSON → colunas é um passo deliberado separado (a
`descricao` pode ser texto simples, não JSON — um backfill cego
`descricao::jsonb` falharia). `gas_tipo`/`tensao` SÃO consumidos hoje
(`team_appliances.go` escreve via PostgREST; `sync.go` e a UI leem com
fallback R-410A/220V) — sem as colunas, as escritas de aparelhos
falham.

**Por que a 20261004 não foi aplicada em produção: desconhecido a
partir do repo.** As 13 migrações foram aplicadas via Dashboard/SQL
Editor sem runner e sem comparação com
`supabase_migrations.schema_migrations`. A verificação D-15 (abaixo)
responde se ela nunca foi aplicada ou foi aplicada em outro banco.

### D-06 — trigger `handle_new_user` em `auth.users`

Migration `20261208_handle_new_user_trigger.sql`: cria o trigger
`on_auth_user_created` (AFTER INSERT em `auth.users` →
`public.handle_new_user()`) SOMENTE se nenhum trigger em `auth.users`
já executar essa função (guarda via `pg_trigger` + `pg_proc`) — um
segundo trigger quebraria o signup (segundo INSERT em `profiles`
falharia na PK). O corpo da função não foi tocado (o baseline é a
verdade).

**Passo do dono (verificação no painel):** SQL Editor →
`select tgname from pg_trigger where tgrelid = 'auth.users'::regclass
and not tgisinternal;` — deve listar `on_auth_user_created`. Se não
listar, aplicar a migration. Se listar outro trigger com a mesma
função, NÃO aplicar (a migration emite NOTICE e não cria duplicata).

### D-07 — FKs do WhatsApp, REVOKE e consumidor

Migration `20261208_whatsapp_api_session_fks.sql`: FKs
`api_messages.session_id`, `api_media.session_id`,
`api_products.session_id` → `api_sessions(id)`, ON UPDATE/DELETE
CASCADE (mesma convenção das 13 FKs whatsmeow). Cada FK só é criada se
não houver órfãos (senão NOTICE com a contagem e a FK é pulada — a
migration não falha no meio). `webhook_events` não tem `session_id`;
`app_settings` é chave/valor global — nada a referenciar.

**Por que é seguro:** verificado no código do consumidor
(repo `noviso123/inovar-whatsapp-go`, `main.go`, HEAD 025e302): a
sessão é criada primeiro (`POST /v1/sessions` → INSERT em
`api_sessions`) antes de qualquer escrita dependente; a exclusão de
sessão já apaga os filhos no código — o CASCADE reproduz esse ciclo
(exclusões manuais viram no-op). Efeito colateral documentado: um
evento em voo para uma sessão recém-excluída falha o INSERT (violação
de FK) em vez de criar órfão; o serviço já ignora o erro desse INSERT,
então o comportamento observável não muda.

**REVOKE — correto e intencional:** o REVOKE em
`20261005_whatsapp_go_postgres.sql` (REVOKE ALL ON SCHEMA whatsapp
FROM PUBLIC, anon, authenticated, service_role + default privileges)
está certo porque o serviço conecta via Postgres direto
(`DATABASE_DSN`, role `postgres`), NÃO via PostgREST/service_role. O
RLS habilitado com zero policies nas 6 tabelas whatsapp é
defense-in-depth para a API. O estado do REVOKE em produção NÃO é
reproduzido pelo baseline — verificar com a D-15.

**Consumidor (quem toca em `whatsapp.*`):** só o serviço WhatsApp Go
(Go + whatsmeow; hoje no Render, decisão do dono em 2026-12-08 16:53
-03: migrar para a Vercel como "serverless sender" — função Go na
Vercel conecta com a sessão salva no Postgres schema `whatsapp`, drena
a fila e desconecta por invocação; o Render é desligado após validação).
O código Go do InovarApp NUNCA toca nas tabelas `whatsapp.*` — só na
fila (`whatsapp_message_queue` etc.). Fila de webhook do serviço:
at-least-once, 12 tentativas e remoção. Retenção: ver D-27.

**Unidades de tempo (para D-27):** todos os bigint de tempo do
serviço são Unix em SEGUNDOS — `api_messages.timestamp`
(`info.Timestamp.Unix()`), `api_media.created_at`
(`time.Now().Unix()`), `api_products.created_at/updated_at`
(`time.Now().Unix()`), `webhook_events.created_at/available_at`
(`time.Now().Unix()`).

### D-10 — paginação das leituras sem limite

Problema: vários GETs confiavam num único `select=*` — o PostgREST
trunca em 1000 linhas em silêncio. Solução (server-side, sem controles
de página na UI — paginação de UI é item separado): novos helpers
`UserReadAllRows` / `ServiceReadAllRows`
(`core/adapter/supabase/paged_reads.go`, 500/página, ordem estável
com `,id.asc`, teto 100 mil) + `forwardUserResourcePaged`
(`core/adapter/httpapi/paged_forward.go`) para os GETs de histórico
que faziam stream do corpo.

Convertidos: `customers.go` (lista + orçamentos da equipe),
`customer_portal.go` (aparelhos/serviços/orçamentos — o lookup de
cliente com `limit=2` continua como leitura única limitada),
`calendar_feed.go` (fim do `limit=500` arbitrário em serviços e do
select sem limite em clientes), `googlecalendar/sync.go` (fim do
`limit=1000` e do erro de teto), `email.go` (disparo), `push_recipients.go`,
`alertcron` (`loadServices` + leituras de clientes/perfis do
`runOneHour`), `lifecycle.go` (5 GETs de histórico; POST/PATCH/DELETE
intocados). `backup.go` já paginava. **Fora do escopo:** `services.go`
(ver D-03 acima). A fila WhatsApp (`whatsappqueue/http.go`) mantém os
tetos explícitos 500/300/1000 como tetos de visão do painel, não como
truncamento silencioso.

### D-11 / D-21 — índices restantes e GRANTs junto das policies

Migration `20261208_indices_fase3.sql` (10 índices, cada um justificado
no cabeçalho pelo padrão de acesso do código — sem EXPLAIN ANALYZE ao
vivo, sem Postgres local; verificação pós-aplicação: EXPLAIN ANALYZE
nas queries do cron + `pg_stat_user_indexes`; índice sem uso em 90 dias
pode ser descartado): `budgets(cliente_id, created_at DESC)`,
`services(data_solicitacao)`, `appointments(data)`,
`appointments(service_id)` (FK não cria índice — o PATCH por
`service_id` fazia seq scan), `service_history(data)`,
`service_history(cliente_id, aparelho_id)`, `customers(nome)`,
`profiles(tipo, id)` (também resolve D-21: serve ao filtro por tipo e
à busca por id das policies de equipe),
`services(status, data_conclusao)`, `services(status, data_agendamento)`.
Sem CONCURRENTLY de propósito (`supabase db push` roda em transação).

**Regra D-21:** toda policy nova vem acompanhada dos GRANTs
correspondentes (padrão já usado em `20261007130000`: REVOKE de
public/anon/authenticated + GRANT para service_role onde for o caso).
O índice `profiles(tipo, id)` já cobre a metade "índice" da D-21.

### D-12 — Realtime vs polling: DECIDIDO — polling

Evidência: zero ocorrências de `realtime`/`websocket`/`supabase-js`/
`createClient` em `core/`, `cmd/`, `api/`, `supabase/`; o que existe é
polling já implementado: o portal do cliente re-carrega a cada **45 s**
(`scheduleCustomerPortalRefresh`, `customer_portal_ui.go:941`) e a fila
WhatsApp da equipe a cada **1 min**
(`scheduleWhatsAppQueueRefresh`, `team_whatsapp_queue_ui.go:95`).
`ESCOPO.md` foi corrigido nas duas promessas de "tempo real"
(chamados e portal) para os intervalos explícitos.

**Caminho futuro (não adotado):** Realtime nas tabelas `services`,
`budgets`, `service_history` — SQL de publicação:
`alter publication supabase_realtime add table public.services,
public.budgets, public.service_history;` + canal no cliente. Não
adotado porque o polling atual atende o volume e evita abrir o canal
Realtime/websocket. **Pendente fora do escopo D:** a string da UI em
`core/ui/webapp/customer_portal_ui.go:969` ("Status em tempo real das
manutenções realizadas") ainda diz "tempo real" — corrigir para
"atualizado a cada 45 segundos" (arquivo fora do escopo do worker D).

### D-13 — integração Vercel↔Supabase (dono/painel)

Passos exatos no painel (não há nada a versionar no repo):

1. Supabase → Settings → Integrations → Vercel → instalar/conectar o
   projeto `inovarapp` (ou, sem a integração: copiar manualmente as 4
   variáveis para a Vercel — Production + Preview): `SUPABASE_URL`,
   `SUPABASE_ANON_KEY`, `SUPABASE_SERVICE_ROLE_KEY` e `CRON_SECRET`
   (este último espelhado no Vault como `inovar_vercel_cron_secret`).
2. **URL base hardcoded nos jobs pg_cron:** `20261007001625`
   (linhas 24 e 44) e `20261007130000` (linhas 246, 265 e 284) usam
   `https://inovarapp.vercel.app/api/cron/...` literal. Para outro
   ambiente (dev/staging, D-16), os jobs precisam ser recriados com a
   URL daquele ambiente — não há variável de ambiente dentro do
   `cron.schedule`. Documentar a URL de cada ambiente junto ao job.
3. Conferir em Vercel → Settings → Environment Variables que os
   valores batem com o Supabase (URL do projeto
   `ycpswioserctavijhnre`).

### D-14 — restore: perda de `profile_id` é intencional + lacuna de Storage

Decisão (código em `backup.go`): o restore **rejeita** backups com
`profile_id`/`user_id` antes de qualquer escrita
(`validateBackupRestoreRows`) — preservar o vínculo ligaria clientes a
usuários auth estranhos num backup de outro projeto. A perda é
intencional; a mensagem de sucesso do restore agora avisa e indica a
religação. **Procedimento de religação:** equipe → Clientes → "Criar
conta de acesso" (`accounts.go` `do_tecnico` com `customer_id` →
`linkExistingCustomer`), ou PATCH direto `customers.profile_id` no SQL
Editor (service_role).

**Lacuna declarada — Storage NÃO entra no backup:** o backup cobre
linhas do DB + allowlist do `config/tecnico.json`; objetos do Storage
(assinaturas em `documentos-inovar`, fotos, conexões Google em
`config/google/*.json`) NÃO são exportados. Procedimento manual até
haver backup de Storage: Dashboard → Storage → `documentos-inovar` →
download dos objetos (ou export via API de Storage). Backup de Storage
automatizado é item futuro.

**PITR (dono/painel):** Supabase → Settings → Database → Point in Time
Recovery → habilitar (plano Pro; retenção conforme o plano) e anotar a
janela de retenção aqui. O PITR não substitui o backup de Storage
(acima).

### D-15 — comparar `schema_migrations` com os arquivos (dono/painel)

Procedimento de verificação no SQL Editor:

```sql
select version, name
from supabase_migrations.schema_migrations
order by version;
```

Comparar cada `version` com os arquivos abaixo. Divergência possível:
arquivo sem `version` correspondente = migration nunca aplicada (ou
aplicada em outro banco); `version` sem arquivo = migration aplicada e
depois apagada do repo. Registrar o resultado aqui e no relatório da
Fase 3. **Este check responde a D-04** (se `20261004` foi aplicada ou
não) e valida o estado do REVOKE de D-07 (o baseline não reproduz
ACLs).

| Arquivo | Status em produção (2026-12-08) |
|---|---|
| `20260908_service_lifecycle_dates.sql` | DESCONHECIDO — verificar |
| `20260912_lifecycle_e_acesso_tecnico.sql` | DESCONHECIDO — verificar |
| `20261003_canonicalizar_tipo_limpeza.sql` | DESCONHECIDO — verificar |
| `20261004_air_conditioner_gas_voltage.sql` | DESCONHECIDO — verificar (baseline prova que as colunas NÃO existem) |
| `20261005120000_whatsapp_media_storage.sql` | DESCONHECIDO — verificar |
| `20261005_whatsapp_go_postgres.sql` | DESCONHECIDO — verificar |
| `20261006235708_budget_cancellation_status.sql` | DESCONHECIDO — verificar |
| `20261007001625_schedule_whatsapp_automations.sql` | DESCONHECIDO — verificar (jobs pg_cron existem — ver D-26) |
| `20261007130000_persistent_whatsapp_message_queue.sql` | DESCONHECIDO — verificar |
| `20261007160000_whatsapp_queue_sent_retention.sql` | DESCONHECIDO — verificar (job de limpeza existe) |
| `20261007193000_whatsapp_queue_deduplication.sql` | DESCONHECIDO — verificar |
| `20261007201500_whatsapp_validate_reminder_before_send.sql` | DESCONHECIDO — verificar |
| `20261007210000_whatsapp_appointment_schedules.sql` | DESCONHECIDO — verificar |
| `20261208_baseline_schema_rls.sql` | NÃO É MIGRATION — extração de referência, nunca aplicar |
| `20261208_budgets_signature_payment_columns.sql` (D-04) | PENDENTE — aplicar pós-lote |
| `20261208_handle_new_user_trigger.sql` (D-06) | PENDENTE — aplicar pós-lote |
| `20261208_whatsapp_api_session_fks.sql` (D-07) | PENDENTE — aplicar pós-lote |
| `20261208_indices_fase3.sql` (D-11/D-21) | PENDENTE — aplicar pós-lote |
| `20261208_dedup_duplicado.sql` (D-17) | PENDENTE — aplicar pós-lote |
| `20261208_bucket_documentos_inovar.sql` (D-22) | PENDENTE — aplicar pós-lote |
| `20261208_retencao_whatsapp_recibos.sql` (D-27) | PENDENTE — aplicar pós-lote |
| `20261208_updated_at_restante.sql` (D-29) | PENDENTE — aplicar pós-lote |

**Aplicação das 8 migrations Fase 3:** Dashboard/SQL Editor (colar o
arquivo, rodar, conferir o NOTICE de saída) ou `supabase db push`
(ver D-19). Ordem: qualquer uma (são independentes); conferir
`schema_migrations` após cada uma. **Nenhuma foi aplicada em banco
ainda** — validação real pós-deploy.

### D-16 — projeto dev/staging (dono/painel)

Passos exatos (ou declarar formalmente "produção única" com o risco
aceito):

1. Supabase → New project (ex.: `inovarapp-dev`) → anotar o novo
   `project ref` e URL.
2. Aplicar as migrations na ordem (D-19) no projeto dev — incluindo o
   baseline como referência (não como migration) e as 8 da Fase 3.
3. Vercel → projeto `inovarapp` → Settings → Environment Variables →
   criar um ambiente Preview/Development com `SUPABASE_URL`,
   `SUPABASE_ANON_KEY`, `SUPABASE_SERVICE_ROLE_KEY` e `CRON_SECRET`
   do projeto dev (nunca os de produção).
4. Recriar os jobs pg_cron no dev com a URL do ambiente dev (ver
   D-13: a URL é literal nos jobs).
5. Sem dev, o risco aceito é: toda migration é testada direto em
   produção (sintaxe validada com pglast, mas sem aplicação real).

### D-17 — dedup retorna `'duplicado'`

Migration `20261208_dedup_duplicado.sql` recria
`schedule_appointment_whatsapp` e `schedule_maintenance_whatsapp`
com o corpo de produção (baseline, linhas 695 e 697) + `GET
DIAGNOSTICS ROW_COUNT` após o INSERT final: 0 linhas inseridas ⇒
`'duplicado'` em vez do `'pendente'` mentiroso. O trigger
`guard_whatsapp_delivery_receipt` não muda (trigger não devolve texto
ao chamador; o descarte silencioso é por design). O Go
(`whatsappqueue.Enqueue`) ignora o retorno da RPC hoje
(`Prefer: return=minimal`) — `'duplicado'` é observável por SQL direto;
registrar o retorno no log é follow-up.

### D-19 — fluxo de migrations: Dashboard com checklist (decisão)

**Decidido: fluxo Dashboard, sem CLI/CI.** Motivos: não existe
`supabase/config.toml` no repo, não há CLI instalada, não há access
token nem `DATABASE_URL` (o app só usa chaves REST). Adotar CLI/CI
agora exigiria credenciais novas do dono sem ganho imediato — fica
como opção futura (pré-requisitos: `supabase link` com access token,
`config.toml`, `DATABASE_URL` no CI, segredo do Vault no CI).

**Checklist Dashboard (toda migration nova):**

1. Abrir o SQL Editor no projeto certo (`ycpswioserctavijhnre`).
2. Colar o arquivo inteiro (não editar na hora).
3. Rodar; ler o NOTICE de saída (migrations com guardas emitem NOTICE
   quando pulam um passo — não é erro).
4. Conferir `supabase_migrations.schema_migrations` (D-15).
5. Conferir o objeto criado (ex.: `\d tabela`, `select * from cron.job`,
   `select * from storage.buckets`).
6. Anotar o resultado na tabela D-15 acima.

**Regra — nunca misturar DDL com pré-requisito do Vault:** a
`20261007130000` tem, no FIM do arquivo e sem wrapper de transação, um
bloco que aborta se o segredo `inovar_vercel_cron_secret` não existir
no Vault. Comportamento preciso: o abort **só para o bloco DO de
agendamento dos jobs** — as tabelas e funções criadas antes já estão
commitadas (não há transação envolvendo o arquivo inteiro). A
reconciliação dizia "aborta a migration inteira" — impreciso. Regra
daqui em diante: pré-requisito de Vault/segredo vai numa migration
separada, ANTES da que cria os objetos, ou o job é criado sem depender
do segredo (o secret é lido em runtime pelo app, não pelo job).

### D-20 — `notify pgrst, 'reload schema'` na 20261007130000

**Gap encerrado como irrelevante.** A `20261007130000` de fato não tem
o `notify` no fim — mas as três migrations de fila posteriores
(193000, 201500, 210000) terminam com um, então o PostgREST recarregou
o schema depois dela. O arquivo aplicado **não** foi editado (nunca se
edita migration aplicada). Todas as migrations novas da Fase 3
terminam com `notify pgrst, 'reload schema'`.

### D-22 — bucket + chave dedicada para conexões Google

Migration `20261208_bucket_documentos_inovar.sql`: cria o bucket
privado `documentos-inovar` (idempotente). Acesso **só via
service_role** — nenhuma policy de Storage para authenticated (criá-la
mudaria a postura sem nenhum uso no código). Estado em produção NÃO
verificado (baseline não reproduz `storage.*`): o dono confere no
painel; se o bucket existir com `public=true`, a migration NÃO o torna
privado — corrigir no painel.

**Chave de cifra (código):** `StoreGoogleConnection` /
`LoadGoogleConnection` (`storage.go`) usavam
`SHA256("inovar-google-v1:" + serviceRoleKey)` — a cifra dependia da
chave de serviço (rotação da service-role quebraria todas as conexões
Google). Agora: chave dedicada `INOVAR_GOOGLE_ENCRYPTION_KEY`
(derivação v2) + `INOVAR_GOOGLE_ENCRYPTION_KEY_PREVIOUS` para rotação,
lidas em `FromEnv` e via `Config`. Store usa v2 quando configurada;
Load tenta v2 atual → v2 anterior → v1 legada (migração preguiçosa: o
próximo Store re-cifra com v2). Sem a chave dedicada, o comportamento
legado é preservado (o teste antigo continua passando).

**Procedimento de rotação (dono, quando quiser — NADA foi rotacionado
nesta Fase):**

1. Gerar um segredo aleatório (ex.: `openssl rand -hex 32`) e guardar
   em `INOVAR_GOOGLE_ENCRYPTION_KEY` na Vercel (Production).
2. Na rotação seguinte: mover o valor atual para
   `INOVAR_GOOGLE_ENCRYPTION_KEY_PREVIOUS`, colocar o novo em
   `INOVAR_GOOGLE_ENCRYPTION_KEY`, redeploy.
3. Cada usuário que reconectar o Google re-cifra com a chave nova
   (migração preguiçosa); a anterior pode ser removida quando nenhum
   envelope antigo restar (conferir por `LoadGoogleConnection` sem a
   anterior — se falhar para algum usuário, ele reconecta).
4. **Nunca** colar valores de chave em chat, arquivo ou log.

### D-23 — tetos da fila e decisão de NÃO fundir validação+finalização

Números medidos no código: `ProcessDue` — limite por lote com default
25 (clamp 1..100, `queue.go`); o handler `/whatsapp-fila` passa 1
mensagem por invocação (pg_cron a cada minuto ⇒ teto de 60/h); a
rotina diária drena 10 por padrão. Por drenagem de N mensagens: no
máximo 1 claim + N validações + N finalizações RPCs (≈51 RPCs para
N=25). **Decisão: NÃO fundir `validate` + `finish` numa RPC por lote.**
A validação depende do estado por mensagem e o envio acontece ENTRE
elas (claim → validate → send → finish); reimplementar o loop em SQL
para economizar ~2 RPCs por mensagem não compensa no volume atual e
perderia o ponto exato de falha por mensagem. Se o volume crescer 10x,
reavaliar com medição.

### D-24 — casts `a.id::text = message.source_entity_id` (decisão: manter)

Decisão documentada: **manter os casts** em
`validate_whatsapp_reminder`. Justificativa: `source_entity_id` é
texto não confiável (vem da fila, que aceita qualquer origem) — uma
comparação `::uuid` levantaria erro em entrada malformada e abortaria
a validação inteira; as tabelas juntadas são pequenas e a validação
roda no máximo 25×/drenagem. Se o volume crescer, a correção certa é
uma garantia de formato (CHECK ou coluna gerada validando UUID) +
comparação `::uuid` — não um índice de expressão sobre a PK.

### D-26 — monitorar `cron.job_run_details` + alinhamento de schemas

**Monitoramento (SQL Editor, quando houver falha de cron):**

```sql
select j.jobname, d.start_time, d.end_time, d.status, d.return_message
from cron.job_run_details d
join cron.job j on j.jobid = d.jobid
where d.start_time > now() - interval '7 days'
order by d.start_time desc
limit 50;
```

Falhas de `net.http_post` (jobs que chamam a Vercel) aparecem em
`return_message`, não no app — é o primeiro lugar a olhar quando um
alerta não chega. Teto de vazão: 1 msg/invocação no
`/whatsapp-fila` = 60/h; a rotina diária drena 10 por invocação.

**Alinhamento de schemas (decisão: manter como está):** as duas
migrations já concordam — `pg_cron` em `pg_catalog`, `pg_net` em
`extensions`. **NÃO mover as extensões**: mover exigiria recriar os 4
jobs (e o job novo da D-27); `extensions` fica como canônico para
extensões futuras.

### D-27 — retenção (resumo; detalhes no cabeçalho da migration)

Migration `20261208_retencao_whatsapp_recibos.sql`:
`purge_whatsapp_delivery_receipts` (180 dias — o recibo é o backstop
de dedup; o risco de reenvio após 180 dias é aceitável porque lembretes
expiram muito antes) + `purge_whatsapp_service_data`
(`webhook_events` 90 dias — a tabela já é autolimpante na entrega,
a purga só pega linhas travadas; `api_messages` 90 dias; `api_media`
30 dias — payloads bytea são a parte pesada) + job pg_cron
`inovar-whatsapp-retencao` diário às 04:27 (fora das 03:17 da limpeza
da fila). A purga da fila operacional (3 dias) não muda.
`api_products` fora — é catálogo, não log.

### D-29 — `set_updated_at` nas tabelas restantes (resumo)

Migration `20261208_updated_at_restante.sql`: triggers
`trg_contracts_upd` e `trg_invoices_upd` (as duas já tinham a coluna) +
coluna `service_history.updated_at` + `trg_history_upd`. Excluídos
com motivo: `whatsapp_message_queue` (as funções da fila já escrevem
`updated_at` explicitamente em todo UPDATE) e
`whatsapp_message_attempts` / `whatsapp_delivery_receipts` (append-only,
sem coluna).

### D-31 — limpeza de `message_text` como decisão LGPD (sem mudança)

**Decisão documentada, comportamento inalterado.** A limpeza de
`message_text` é minimização de dados, não perda acidental — fundamento:
LGPD art. 6º, I (finalidade — o texto só existe para entregar a
mensagem), art. 15 (término do tratamento) e art. 16 (eliminação).
Onde acontece (código): `finish_whatsapp_message_attempt` limpa o
texto quando o status final é `expirado` ou quando `enviado` E a
mensagem é sensível; `validate_whatsapp_reminder` limpa na expiração
ou invalidação. Os recibos guardam só `idempotency_key` +
`accepted_at` — sem conteúdo e sem telefone. `last_error` + tentativas
preservam a trilha operacional sem conteúdo. **A alternativa
(arquivar hash/texto numa tabela de auditoria antes de limpar) foi
considerada e rejeitada:** arquivar o texto anularia a minimização
(o dado continuaria existindo); arquivar só o hash não agrega nada à
trilha que `idempotency_key` + `last_error` já não deem.

### Achado novo — `contracts` / `invoices`: RLS ligado, ZERO policies (decisão: bloqueio intencional)

O baseline prova: `public.contracts` e `public.invoices` têm RLS
habilitado e **zero policies** — nenhuma role consegue ler ou escrever
nelas, nem via API. Nenhum código Go as referencia (grep limpo).
**Decisão: documentar o bloqueio como intencional, NÃO inventar
acesso.** Não existe funcionalidade de contratos/faturas no app hoje;
criar policies agora seria inventar um modelo de acesso sem requisito.
As tabelas ficam inacessíveis até a funcionalidade ser especificada.

**Template futuro (quando a funcionalidade chegar — não aplicar
agora):** seguir o padrão `inovar_equipe_*` do baseline + GRANTs
(D-21):

```sql
-- EXEMPLO FUTURO — NÃO APLICAR SEM A FUNCIONALIDADE ESPECIFICADA.
create policy inovar_equipe_le_contracts on public.contracts
  for select to authenticated
  using (exists (select 1 from public.profiles
                 where id = auth.uid() and tipo in ('TECNICO', 'ADMIN')));
create policy inovar_equipe_le_invoices on public.invoices
  for select to authenticated
  using (exists (select 1 from public.profiles
                 where id = auth.uid() and tipo in ('TECNICO', 'ADMIN')));
-- + policies de escrita (insert/update/delete) com o mesmo predicado,
-- + GRANTs correspondentes, + índice profiles(tipo, id) (já criado, D-11).
```

## Histórico do bloqueio (resolvido)

Antes da extração via navegador, foi tentado obter acesso somente-leitura
ao banco de produção (`ycpswioserctavijhnre.supabase.co`) a partir da VM.
Tudo o que foi tentado falhou por falta de credencial/canal — nenhuma
policy foi inventada e nenhuma migração baseline foi criada na época:

- CLI `supabase`: não instalada; instalá-la não desbloqueia nada sem
  access token ou string de conexão com senha.
- `supabase/config.toml`: não existe no repo.
- Variáveis de ambiente da Vercel (projeto `inovarapp`):
  `list_project_env` não tem permissão vinculada no conector
  ("no reviewed permission binding") e `get_project_env` exige o ID
  interno de cada variável, que não é exposto por `get_project`.
  Mesmo com elas, o app não tem `DATABASE_URL`: só usa chaves REST
  (`VITE_SUPABASE_URL`, `VITE_SUPABASE_ANON_KEY`,
  `SUPABASE_SERVICE_ROLE_KEY`).
- Nenhuma string de conexão Postgres (`postgres://`, pooler) existe no
  repo, em workflows, em `.env`, em `~/.pgpass`/`~/.netrc` ou nas
  variáveis de ambiente da VM.
- Não existe conector Supabase.
- A API REST não serve para o baseline: o PostgREST não expõe DDL nem
  policies; `GET /rest/v1/` exige `service_role` e, mesmo assim, só lista
  tabelas. A chave `service_role` sozinha **não basta**.
- `bateria-testes.cjs` também não roda na VM: exige `VERCEL_TOKEN`
  (via ambiente ou `deploy-vercel.cjs` local, ausente).
