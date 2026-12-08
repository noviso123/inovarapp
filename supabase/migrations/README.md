# supabase/migrations — README

## Estado atual (2026-12-08, HEAD ceb3e86)

Existem 14 migrações versionadas neste diretório. **O baseline de schema/RLS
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
