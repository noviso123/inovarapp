-- Fase 3 D-29 — ligar o trigger set_updated_at às tabelas restantes.
--
-- A função public.set_updated_at() já existe no baseline
-- (BEFORE UPDATE: new.updated_at = now()). Faltava o trigger em:
--
--   * public.contracts — TEM a coluna updated_at, sem trigger.
--   * public.invoices — TEM a coluna updated_at, sem trigger.
--   * public.service_history — NÃO TEM a coluna. Decisão: CRIAR a
--     coluna (updated_at timestamptz DEFAULT now()) + trigger. A tabela
--     é append-only na prática, mas sem a coluna um UPDATE futuro (ex.:
--     correção de descrição) deixaria updated_at nulo para sempre e
--     quebraria qualquer ordenação/filtro por ela; a consistência com
--     as demais tabelas operacionais vence. O DEFAULT now() preenche as
--     linhas existentes com o instante da migration.
--
-- EXCLUÍDAS COM MOTIVO (não recebem trigger nem coluna):
--   * public.whatsapp_message_queue — as funções da fila
--     (claim/finish/schedule) já escrevem updated_at = now()
--     explicitamente em todo UPDATE; um trigger seria redundante e
--     mudaria o valor em updates que hoje o preservam de propósito.
--   * public.whatsapp_message_attempts e whatsapp_delivery_receipts —
--     append-only, SEM coluna updated_at; não há UPDATE nelas.
--
-- Nomes seguem o padrão existente (trg_<tabela>_upd). DROP TRIGGER IF
-- EXISTS antes do CREATE torna a migration re-aplicável.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).

drop trigger if exists trg_contracts_upd on public.contracts;
create trigger trg_contracts_upd
  before update on public.contracts
  for each row execute function public.set_updated_at();

drop trigger if exists trg_invoices_upd on public.invoices;
create trigger trg_invoices_upd
  before update on public.invoices
  for each row execute function public.set_updated_at();

alter table public.service_history
  add column if not exists updated_at timestamp with time zone default now();

drop trigger if exists trg_history_upd on public.service_history;
create trigger trg_history_upd
  before update on public.service_history
  for each row execute function public.set_updated_at();

notify pgrst, 'reload schema';
