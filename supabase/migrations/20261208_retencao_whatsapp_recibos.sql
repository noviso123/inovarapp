-- Fase 3 D-27 — retenção para recibos e para as tabelas do serviço WhatsApp.
--
-- POR QUE: sem retenção, whatsapp_delivery_receipts, webhook_events,
-- api_messages e api_media crescem sem limite. A fila operacional já
-- tem purga (purge_sent_whatsapp_message_queue, 3 dias, job
-- inovar-whatsapp-fila-limpeza às 03:17); estas tabelas não tinham nada.
--
-- PRAZOS (decisão, ver README.md D-27)
--   * whatsapp_delivery_receipts: 180 dias. O recibo é o backstop de
--     dedup: apagar um recibo com mais de 180 dias permite, em teoria,
--     reenviar uma duplicata mais velha que isso. Aceitável: lembretes
--     expiram muito antes (agendamento: no dia; manutenção: o ciclo
--     seguinte invalida o anterior por 'obsolete'/'pending_existing'
--     antes de 180 dias), então um re-agendamento do mesmo evento após
--     180 dias não passa nas checagens de validade.
--   * whatsapp.webhook_events: 90 dias. A tabela já é autolimpante na
--     entrega (o serviço remove após entregar ou após 12 tentativas);
--     a purga só pega linhas travadas.
--   * whatsapp.api_messages: 90 dias (histórico de mensagens recebidas/
--     enviadas; o conteúdo vive no WhatsApp, não aqui).
--   * whatsapp.api_media: 30 dias — os payloads (bytea) são a parte
--     pesada; 30 dias bastam para suporte.
--   * whatsapp.api_products NÃO entra: é catálogo, não log.
--
-- UNIDADES DE TEMPO: todos os bigint de tempo do serviço são Unix em
-- SEGUNDOS (verificado no código-fonte do serviço WhatsApp Go,
-- noviso123/inovar-whatsapp-go, main.go: api_messages.timestamp =
-- info.Timestamp.Unix(); api_media.created_at = time.Now().Unix();
-- webhook_events.created_at/available_at = time.Now().Unix()). Por
-- isso a comparação usa to_timestamp(coluna), não a coluna direta.
--
-- JOB: inovar-whatsapp-retencao, diário às 04:27 — fora do horário do
-- job de limpeza da fila (03:17) para não concorrerem.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).

-- Índices para a purga diária não fazer seq scan em tabelas que crescem
-- sem limite (as tabelas whatsapp.* não tinham índice nas colunas de tempo).
create index if not exists idx_webhook_events_created_at
  on whatsapp.webhook_events (created_at);
create index if not exists idx_api_messages_timestamp
  on whatsapp.api_messages (timestamp);
create index if not exists idx_api_media_created_at
  on whatsapp.api_media (created_at);

create or replace function public.purge_whatsapp_delivery_receipts()
returns integer
language plpgsql
security definer
set search_path = pg_catalog, public
as $$
declare
  deleted_count integer;
begin
  delete from public.whatsapp_delivery_receipts
   where accepted_at < statement_timestamp() - interval '180 days';
  get diagnostics deleted_count = row_count;
  return deleted_count;
end;
$$;

revoke all on function public.purge_whatsapp_delivery_receipts() from public, anon, authenticated;
grant execute on function public.purge_whatsapp_delivery_receipts() to service_role;

create or replace function public.purge_whatsapp_service_data()
returns integer
language plpgsql
security definer
set search_path = pg_catalog, public, whatsapp
as $$
declare
  deleted_count integer := 0;
  batch integer;
begin
  -- webhook_events: linhas travadas com mais de 90 dias (a tabela já é
  -- autolimpante na entrega; created_at é Unix em segundos).
  delete from whatsapp.webhook_events
   where to_timestamp(created_at) < statement_timestamp() - interval '90 days';
  get diagnostics batch = row_count;
  deleted_count := deleted_count + batch;

  -- api_messages: histórico com mais de 90 dias (timestamp é Unix em segundos).
  delete from whatsapp.api_messages
   where to_timestamp("timestamp") < statement_timestamp() - interval '90 days';
  get diagnostics batch = row_count;
  deleted_count := deleted_count + batch;

  -- api_media: payloads (bytea) com mais de 30 dias.
  delete from whatsapp.api_media
   where to_timestamp(created_at) < statement_timestamp() - interval '30 days';
  get diagnostics batch = row_count;
  deleted_count := deleted_count + batch;

  return deleted_count;
end;
$$;

revoke all on function public.purge_whatsapp_service_data() from public, anon, authenticated;
grant execute on function public.purge_whatsapp_service_data() to service_role;

-- Invólucro único para o job: o pg_cron executa UM comando por job
-- (SPI não aceita dois SELECTs separados por ';' na mesma string).
create or replace function public.purge_whatsapp_retention()
returns integer
language plpgsql
security definer
set search_path = pg_catalog, public
as $$
declare
  deleted_count integer := 0;
begin
  deleted_count := deleted_count + public.purge_whatsapp_delivery_receipts();
  deleted_count := deleted_count + public.purge_whatsapp_service_data();
  return deleted_count;
end;
$$;

revoke all on function public.purge_whatsapp_retention() from public, anon, authenticated;
grant execute on function public.purge_whatsapp_retention() to service_role;

-- Job diário (04:27 — fora das 03:17 da limpeza da fila).
do $$
declare
  existing_job record;
begin
  for existing_job in
    select jobid from cron.job where jobname = 'inovar-whatsapp-retencao'
  loop
    perform cron.unschedule(existing_job.jobid);
  end loop;

  perform cron.schedule(
    'inovar-whatsapp-retencao',
    '27 4 * * *',
    'select public.purge_whatsapp_retention();'
  );
end;
$$;

notify pgrst, 'reload schema';
