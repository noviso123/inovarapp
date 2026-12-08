-- Fase 3 W-08 — tabela do inbox de WhatsApp (mensagens recebidas).
--
-- CONSUMIDOR (código já mergeado, sem a tabela o endpoint responde 503):
--   * POST /api/whatsapp/webhook (core/adapter/httpapi/whatsapp.go,
--     WhatsAppWebhookHandler): insere via service_role (bypassa o RLS)
--     session_id, chat_jid, message_id, sender_phone, push_name, text,
--     media_type, received_at. Reentrega da mesma mensagem → 409 pela
--     UNIQUE(session_id, message_id) e o webhook responde "duplicada".
--   * GET /api/whatsapp/recebidas (WhatsAppInboxHandler, só equipe):
--     select id,session_id,chat_jid,message_id,sender_phone,push_name,
--     text,media_type,received_at,read_at order received_at.desc limit 50.
--   * read_at existe para marcar leitura no futuro (nenhum PATCH hoje);
--     created_at existe para a retenção (D-27).
--
-- RLS: habilitado. SELECT/ALL só para a equipe (ADMIN/TECNICO via
-- profiles.tipo, mesmo padrão das demais tabelas). O INSERT do webhook
-- usa service_role e bypassa o RLS — nenhuma policy de INSERT para
-- authenticated, para o cliente nunca escrever no inbox.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).
-- Idempotente: reaplicar não recria a tabela, o índice nem as policies.

create table if not exists public.whatsapp_received_messages (
  id uuid primary key default gen_random_uuid(),
  session_id text not null,
  chat_jid text not null,
  message_id text not null,
  sender_phone text not null,
  push_name text not null default '',
  text text not null default '',
  media_type text not null default '',
  received_at timestamptz not null,
  read_at timestamptz,
  created_at timestamptz not null default now(),
  unique (session_id, message_id)
);

create index if not exists whatsapp_received_messages_received_at_idx
  on public.whatsapp_received_messages (received_at desc);

alter table public.whatsapp_received_messages enable row level security;

do $$
begin
  if not exists (
    select 1 from pg_policies
    where schemaname = 'public'
      and tablename = 'whatsapp_received_messages'
      and policyname = 'inovar_equipe_le_whatsapp_received_messages'
  ) then
    create policy inovar_equipe_le_whatsapp_received_messages
      on public.whatsapp_received_messages
      for select to authenticated
      using ((exists (select 1 from profiles p
        where ((p.id = auth.uid())
          and (p.tipo = any (array['TECNICO'::text, 'ADMIN'::text]))))));
  end if;

  if not exists (
    select 1 from pg_policies
    where schemaname = 'public'
      and tablename = 'whatsapp_received_messages'
      and policyname = 'inovar_equipe_operar_whatsapp_received_messages'
  ) then
    create policy inovar_equipe_operar_whatsapp_received_messages
      on public.whatsapp_received_messages
      for all to authenticated
      using ((exists (select 1 from profiles p
        where ((p.id = auth.uid())
          and (p.tipo = any (array['TECNICO'::text, 'ADMIN'::text]))))))
      with check ((exists (select 1 from profiles p
        where ((p.id = auth.uid())
          and (p.tipo = any (array['TECNICO'::text, 'ADMIN'::text]))))));
  end if;
end
$$;
