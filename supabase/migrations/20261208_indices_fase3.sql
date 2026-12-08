-- Fase 3 D-11 — índices restantes (e D-21: profiles(tipo, id)).
--
-- SEM EXPLAIN ANALYZE: não há Postgres local nem acesso ao banco de
-- produção a partir daqui, então nenhum plano foi medido. Cada índice
-- abaixo é justificado pelo padrão de acesso do código (arquivo e
-- ordenação/filtro), não por palpite: todos servem a um ORDER BY ou a um
-- filtro que o código já executa hoje. Após aplicar, o dono confere com
-- EXPLAIN ANALYZE nas 5 queries do cron e em pg_stat_user_indexes
-- (ver README.md, D-11); índice sem uso em 90 dias pode ser descartado.
--
-- POR QUE NÃO BASTAM OS ÍNDICES EXISTENTES (baseline)
--   * idx_budgets_cliente é só (cliente_id): as leituras ordenam por
--     created_at DESC e precisariam de sort.
--   * services_lifecycle_dates_idx começa com data_agendamento (não com
--     status): consultas filtradas por status + ordenadas por
--     data_agendamento/data_conclusão não o aproveitam como índice de
--     status. services_lifecycle_status_idx é só (status), sem a data.
--   * idx_history_cliente é só (cliente_id): as validações de manutenção
--     filtram por aparelho_id junto com cliente_id.
--   * FKs NÃO criam índice: appointments.service_id tem FK mas nenhum
--     índice (o PATCH por service_id faz seq scan).
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).
-- Sem CONCURRENTLY de propósito: `supabase db push` roda cada migration
-- numa transação e CONCURRENTLY falha dentro de transação. As tabelas são
-- pequenas (centenas de linhas); se alguma crescer, o dono pode recriar
-- o índice com CONCURRENTLY fora de transação. Idempotente.

-- budgets(cliente_id, created_at DESC)
--   Portal do cliente: portalRowsPath("budgets", ..., "created_at.desc")
--   (customer_portal.go). Equipe: TeamBudgetsHandler ordena
--   created_at.desc (customers.go).
create index if not exists idx_budgets_cliente_created
  on public.budgets (cliente_id, created_at desc);

-- services(data_solicitacao)
--   ServicesHandler GET e CustomerServicesHandler ordenam
--   data_solicitacao.desc (services.go); histórico timeline-services
--   ordena data_solicitacao.desc (lifecycle.go).
create index if not exists idx_services_data_solicitacao
  on public.services (data_solicitacao);

-- appointments(data)
--   AppointmentsHandler GET ordena data.asc (services.go).
create index if not exists idx_appointments_data
  on public.appointments (data);

-- appointments(service_id)
--   AppointmentsHandler PATCH usa service_id como chave
--   (resourceByID("appointments", "service_id", ...) em services.go);
--   FK existe, índice não.
create index if not exists idx_appointments_service_id
  on public.appointments (service_id);

-- service_history(data)
--   Histórico técnico ordena data.desc (lifecycle.go, origem padrão e
--   retornos-avulsos).
create index if not exists idx_history_data
  on public.service_history (data);

-- service_history(cliente_id, aparelho_id)
--   Validação de lembretes e agendamento de manutenção filtram por
--   aparelho_id + cliente_id (validate_whatsapp_reminder,
--   schedule_maintenance_whatsapp, alertcron/loadBase).
create index if not exists idx_history_cliente_aparelho
  on public.service_history (cliente_id, aparelho_id);

-- customers(nome)
--   Lista de clientes da equipe ordena nome.asc (customers.go).
create index if not exists idx_customers_nome
  on public.customers (nome);

-- profiles(tipo, id) — também resolve D-21
--   Policies de equipe fazem EXISTS (SELECT 1 FROM profiles WHERE
--   id = auth.uid() AND tipo IN ('TECNICO','ADMIN')) por linha
--   (baseline, policies inovar_equipe_* e da fila); ListTeamProfileIDs
--   filtra tipo IN (ADMIN,TECNICO) (push_recipients.go). O composto
--   (tipo, id) serve ao filtro por tipo e à busca por id.
create index if not exists idx_profiles_tipo_id
  on public.profiles (tipo, id);

-- services(status, data_conclusao)
--   Retornos: status=CONCLUIDO ordenado por data_conclusao.desc
--   (lifecycle.go); cron: serviços concluídos ordenados por
--   data_conclusao.desc (alertcron/loadBase).
create index if not exists idx_services_status_conclusao
  on public.services (status, data_conclusao);

-- services(status, data_agendamento)
--   Serviços concluídos ordenados por data_agendamento.desc
--   (lifecycle.go, origem=services); agenda do dia: status=AGENDADO +
--   data_agendamento (alertcron/appointment_schedule.go e runOneHour).
create index if not exists idx_services_status_agendamento
  on public.services (status, data_agendamento);

notify pgrst, 'reload schema';
