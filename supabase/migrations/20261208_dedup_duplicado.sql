-- Fase 3 D-17 — dedup deve retornar 'duplicado', não 'pendente'.
--
-- PROBLEMA: o INSERT final de schedule_appointment_whatsapp e de
-- schedule_maintenance_whatsapp terminava com
--   INSERT ... ON CONFLICT (idempotency_key) DO NOTHING; RETURN 'pendente';
-- Quando a chave já existia, o INSERT não inseria nada (0 linhas) e a
-- função mentia: devolvia 'pendente' como se tivesse agendado. O chamador
-- não distinguia "agendado agora" de "já existia".
--
-- CORREÇÃO: após o INSERT, GET DIAGNOSTICS lê ROW_COUNT; 0 linhas
-- inseridas => RETURN 'duplicado'. Nada mais muda, EXCETO UM DETALHE
-- DOCUMENTADO ABAIXO (o regexp_replace do 'already_sent').
--
-- DETALHE — regexp_replace 'already_sent' em schedule_appointment:
-- o corpo de produção (baseline linha 695 e migration original
-- 20261007210000 linha 66) usa '\\1' como replacement. Com
-- standard_conforming_strings=on (padrão do Supabase), '\\1' são 3
-- caracteres (\, \, 1) e o regexp_replace interpreta '\\' como
-- barra literal — o resultado é o texto literal "\1", NÃO o grupo 1.
-- Ou seja: a segunda alternativa do IN (chave sem os segundos) NUNCA
-- casa em produção e a comparação de 'already_sent' é, na prática,
-- só por igualdade exata. Esta migration usa '\1' (grupo 1 de verdade)
-- e restaura o comportamento pretendido — a chave com segundos
-- ('...:10:30:00') casa com o recibo sem segundos ('...:10:30').
-- É a mesma normalização que keep_appointment_delivery_receipt tenta
-- fazer ao gravar o recibo. Se o coordenador preferir preservar o
-- comportamento exato de produção, basta trocar '\1' por '\\1' aqui.
--
-- POR QUE O TRIGGER NÃO MUDA: guard_whatsapp_delivery_receipt() é um
-- trigger BEFORE INSERT que retorna NULL para descartar a duplicata.
-- Triggers não devolvem texto ao chamador — não há como um trigger
-- retornar 'duplicado'. O descarte silencioso é por design; o sinal de
-- duplicata vive nestas duas funções de agendamento.
--
-- VISIBILIDADE: o Go (whatsappqueue.Enqueue) chama as RPCs com
-- Prefer: return=minimal e IGNORA o texto de retorno hoje — 'duplicado'
-- é observável por SQL direto (select schedule_*...) e por log futuro.
-- Mudar o Go para registrar o retorno é follow-up fora desta migration.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).

create or replace function public.schedule_appointment_whatsapp(p_payload jsonb)
returns text
language plpgsql
security definer
set search_path to 'pg_catalog', 'public', 'auth'
as $function$
declare
  service public.services;
  existing public.whatsapp_message_queue;
  service_id text := p_payload ->> 'source_entity_id';
  kind text := p_payload ->> 'event_type';
  message_key text := p_payload ->> 'idempotency_key';
  scheduled timestamptz;
  expiry timestamptz;
  inserted integer; -- D-17: linhas inseridas pelo INSERT final
begin
  if coalesce(auth.role(), '') <> 'service_role' then
    raise exception 'service role required';
  end if;
  if service_id is null or message_key is null
     or kind not in ('lembrete_agendamento_vespera', 'lembrete_agendamento_uma_hora') then
    raise exception 'invalid appointment reminder';
  end if;
  perform pg_advisory_xact_lock(hashtextextended('whatsapp-appointment:' || service_id || ':' || kind, 0));
  select * into service from public.services where id::text = service_id for share;
  if not found or service.status <> 'AGENDADO'
     or service.data_agendamento::text is distinct from p_payload -> 'metadata' ->> 'data_agendamento'
     or left(coalesce(service.hora_agendamento::text, ''), 5) <> left(coalesce(p_payload -> 'metadata' ->> 'hora_agendamento', ''), 5)
     or not exists (select 1 from public.customers where id = service.cliente_id and coalesce(ativo, true)) then
    return 'obsolete';
  end if;
  if kind = 'lembrete_agendamento_vespera' then
    scheduled := ((service.data_agendamento - 1) + time '09:00') at time zone 'America/Sao_Paulo';
    expiry := ((service.data_agendamento - 1) + time '20:00') at time zone 'America/Sao_Paulo';
  else
    if service.hora_agendamento is null then
      return 'missing_time';
    end if;
    expiry := (service.data_agendamento + service.hora_agendamento::time) at time zone 'America/Sao_Paulo';
    scheduled := expiry - interval '1 hour';
  end if;
  if expiry <= now() then
    return 'expired';
  end if;
  if exists (select 1 from public.whatsapp_delivery_receipts
             where idempotency_key in (message_key, regexp_replace(message_key, '(:[0-9]{2}:[0-9]{2}):[0-9]{2}$', '\1'))) then
    return 'already_sent';
  end if;
  select * into existing from public.whatsapp_message_queue q
  where q.source_entity_id = service_id and q.event_type = kind
    and (q.idempotency_key = message_key
         or (q.metadata ->> 'data_agendamento' = service.data_agendamento::text
             and left(coalesce(q.metadata ->> 'hora_agendamento', ''), 5) = left(coalesce(service.hora_agendamento::text, ''), 5)))
  order by case q.status when 'enviado' then 0 when 'processando' then 1 when 'pendente' then 2 else 3 end, q.created_at
  limit 1 for update;
  if found then
    if existing.status = 'cancelado' and existing.attempt_count = 0
       and existing.last_error in ('Agendamento alterado; aviso anterior cancelado', 'Agendamento alterado ou serviço encerrado; aviso anterior cancelado') then
      if exists (select 1 from public.whatsapp_message_queue where source_entity_id = service_id and event_type = kind and status = 'processando') then
        return 'processing';
      end if;
      update public.whatsapp_message_queue set status = 'cancelado', updated_at = now(),
        last_error = 'Agendamento alterado; aviso anterior cancelado'
      where source_entity_id = service_id and event_type = kind and status = 'pendente';
      update public.whatsapp_message_queue set status = 'pendente', scheduled_at = scheduled, next_attempt_at = scheduled,
        expires_at = expiry, last_error = null, locked_until = null,
        recipient_phone = p_payload ->> 'recipient_phone', message_text = p_payload ->> 'message_text',
        metadata = p_payload -> 'metadata', updated_at = now()
      where id = existing.id;
      return 'pendente';
    end if;
    if existing.status = 'pendente' and existing.attempt_count = 0 then
      update public.whatsapp_message_queue set scheduled_at = scheduled, next_attempt_at = scheduled,
        expires_at = expiry, recipient_phone = p_payload ->> 'recipient_phone',
        message_text = p_payload ->> 'message_text', metadata = p_payload -> 'metadata', updated_at = now()
      where id = existing.id;
    end if;
    return existing.status;
  end if;
  if exists (select 1 from public.whatsapp_message_queue where source_entity_id = service_id and event_type = kind and status = 'processando') then
    return 'processing';
  end if;
  update public.whatsapp_message_queue set status = 'cancelado', updated_at = now(),
    last_error = 'Agendamento alterado; aviso anterior cancelado'
  where source_entity_id = service_id and event_type = kind and status = 'pendente';
  insert into public.whatsapp_message_queue
    (idempotency_key, event_type, recipient_phone, message_text, scheduled_at, next_attempt_at, expires_at, source_entity_type, source_entity_id, metadata)
  values (message_key, kind, p_payload ->> 'recipient_phone', p_payload ->> 'message_text',
          scheduled, scheduled, expiry, 'servico', service_id, p_payload -> 'metadata')
  on conflict (idempotency_key) do nothing;
  -- D-17: ON CONFLICT DO NOTHING não inseriu nada => a chave já existia.
  get diagnostics inserted = row_count;
  if inserted = 0 then
    return 'duplicado';
  end if;
  return 'pendente';
end;
$function$;

create or replace function public.schedule_maintenance_whatsapp(p_payload jsonb)
returns text
language plpgsql
security definer
set search_path to 'pg_catalog', 'public', 'auth'
as $function$
declare
  appliance text := p_payload ->> 'source_entity_id';
  message_key text := p_payload ->> 'idempotency_key';
  latest_date date;
  existing public.whatsapp_message_queue;
  inserted integer; -- D-17: linhas inseridas pelo INSERT final
begin
  if coalesce(auth.role(), '') <> 'service_role' then
    raise exception 'service role required';
  end if;
  if appliance is null or message_key is null or p_payload ->> 'event_type' <> 'lembrete_manutencao_recorrente' then
    raise exception 'invalid maintenance schedule';
  end if;
  perform pg_advisory_xact_lock(hashtextextended('whatsapp-maintenance:' || appliance, 0));
  select max(d) into latest_date from (
    select ultima_manutencao::date as d from public.air_conditioners where id::text = appliance
    union all
    select data::date from public.service_history where aparelho_id::text = appliance
    union all
    select coalesce(data_conclusao, data_agendamento)::date from public.services where aparelho_id::text = appliance and status = 'CONCLUIDO'
  ) dates;
  if latest_date is null or latest_date <> (p_payload -> 'metadata' ->> 'ultima_manutencao')::date then
    return 'obsolete';
  end if;
  if exists (select 1 from public.whatsapp_delivery_receipts where idempotency_key = message_key) then
    return 'already_sent';
  end if;
  select * into existing from public.whatsapp_message_queue where idempotency_key = message_key for update;
  if found then
    if existing.status = 'cancelado' and existing.attempt_count = 0 and existing.last_error = 'Ciclo de manutenção atualizado' then
      if exists (select 1 from public.whatsapp_message_queue where source_entity_id = appliance and event_type = 'lembrete_manutencao_recorrente' and status = 'processando') then
        return 'processing';
      end if;
      update public.whatsapp_message_queue set status = 'cancelado', updated_at = now(),
        last_error = 'Ciclo de manutenção atualizado'
      where source_entity_id = appliance and event_type = 'lembrete_manutencao_recorrente' and status = 'pendente';
      update public.whatsapp_message_queue set status = 'pendente', last_error = null,
        scheduled_at = (p_payload ->> 'scheduled_at')::timestamptz,
        next_attempt_at = (p_payload ->> 'next_attempt_at')::timestamptz,
        expires_at = (p_payload ->> 'expires_at')::timestamptz,
        recipient_phone = p_payload ->> 'recipient_phone', message_text = p_payload ->> 'message_text',
        metadata = p_payload -> 'metadata', locked_until = null, updated_at = now()
      where id = existing.id;
      return 'pendente';
    end if;
    if existing.status = 'pendente' and existing.attempt_count = 0 then
      update public.whatsapp_message_queue set recipient_phone = p_payload ->> 'recipient_phone',
        message_text = p_payload ->> 'message_text', metadata = p_payload -> 'metadata', updated_at = now()
      where id = existing.id;
    end if;
    return existing.status;
  end if;
  if exists (select 1 from public.whatsapp_message_queue where source_entity_id = appliance and event_type = 'lembrete_manutencao_recorrente' and status = 'processando') then
    return 'processing';
  end if;
  if exists (select 1 from public.whatsapp_message_queue where source_entity_id = appliance and event_type = 'lembrete_manutencao_recorrente' and status = 'pendente'
             and metadata ->> 'proxima_manutencao' = p_payload -> 'metadata' ->> 'proxima_manutencao'
             and (expires_at is null or expires_at > now())) then
    return 'pending_existing';
  end if;
  update public.whatsapp_message_queue set status = 'cancelado', updated_at = now(),
    last_error = 'Ciclo de manutenção atualizado', locked_until = null
  where source_entity_id = appliance and event_type = 'lembrete_manutencao_recorrente' and status = 'pendente';
  insert into public.whatsapp_message_queue
    (idempotency_key, event_type, recipient_phone, message_text, scheduled_at, next_attempt_at, expires_at, source_entity_type, source_entity_id, metadata)
  values (message_key, 'lembrete_manutencao_recorrente', p_payload ->> 'recipient_phone', p_payload ->> 'message_text',
          (p_payload ->> 'scheduled_at')::timestamptz, (p_payload ->> 'next_attempt_at')::timestamptz,
          (p_payload ->> 'expires_at')::timestamptz, 'aparelho', appliance, p_payload -> 'metadata')
  on conflict (idempotency_key) do nothing;
  -- D-17: ON CONFLICT DO NOTHING não inseriu nada => a chave já existia.
  get diagnostics inserted = row_count;
  if inserted = 0 then
    return 'duplicado';
  end if;
  return 'pendente';
end;
$function$;

notify pgrst, 'reload schema';
