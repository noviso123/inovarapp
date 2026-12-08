-- Fase 3 D-07 — FKs de whatsapp.api_* para api_sessions.
--
-- DECISÃO (com prova, não por convenção)
--   As FKs SÃO criadas. Verificado no código do consumidor
--   (noviso123/inovar-whatsapp-go, main.go, HEAD 025e302):
--   * A sessão é criada ANTES de qualquer escrita dependente: POST
--     /v1/sessions insere em api_sessions (main.go:597) e só depois a
--     sessão conecta/pareia; todas as escritas em api_messages, api_media
--     e api_products usam um session_id já existente (main.go:797, 1099,
--     1190, 1242, 1511). Ordem de escrita sessão-primeiro, por desenho
--     da API (rotas /v1/sessions/{id}/...).
--   * A exclusão de sessão JÁ apaga os filhos no código do serviço
--     (main.go:1814-1825: DELETE api_sessions, depois DELETE api_media,
--     api_messages, api_products por session_id). ON DELETE CASCADE
--     reproduz esse ciclo de vida no banco; os DELETEs manuais viram
--     no-ops inofensivos.
--   * webhook_events NÃO tem session_id (só id/payload/attempts/
--     available_at/created_at): nada a referenciar.
--   * app_settings é chave/valor global, sem session_id.
--   Convenção seguida: ON UPDATE CASCADE ON DELETE CASCADE, igual às 13
--   FKs whatsmeow_* do baseline.
--
-- GUARDA DE ÓRFÃOS
--   Cada FK só é criada se não existir nenhuma linha órfã (session_id
--   sem api_sessions correspondente). Se houver órfãos, a FK NÃO é criada
--   e o NOTICE diz quantos são — limpar os órfãos (DELETE) e reaplicar.
--   Sem a guarda, a migration falharia no meio e deixaria o restante
--   sem aplicar.
--
-- EFEITO COLATERAL CONHECIDO
--   Um evento de mensagem em voo para uma sessão recém-excluída passa a
--   falhar no INSERT (violação de FK) em vez de criar um órfão. O serviço
--   já ignora o erro desse INSERT (main.go:797 usa `_, _ =`), então o
--   comportamento observável não muda — só não acumula lixo.
--
-- FORA DESTE ARQUIVO (ver README.md, D-07/D-27)
--   * Retenção de webhook_events/api_messages/api_media: migration
--     20261208_retencao_whatsapp_recibos.sql (D-27).
--   * Revisão do REVOKE do schema whatsapp e quem consome o schema com
--     qual role: documentado no README.md (o REVOKE está correto — o
--     serviço conecta via Postgres direto, não via PostgREST).
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).
-- Idempotente: reaplicar não recria FKs existentes nem falha com órfãos.

do $$
declare
  orphan_count integer;
begin
  select count(*) into orphan_count
    from whatsapp.api_messages m
   where not exists (select 1 from whatsapp.api_sessions s where s.id = m.session_id);
  if orphan_count > 0 then
    raise notice 'D-07: api_messages tem % session_id órfão(s); FK api_messages_session_id_fkey NÃO criada', orphan_count;
  elsif not exists (
    select 1 from pg_constraint
     where conname = 'api_messages_session_id_fkey'
       and conrelid = 'whatsapp.api_messages'::regclass
  ) then
    alter table whatsapp.api_messages
      add constraint api_messages_session_id_fkey
      foreign key (session_id) references whatsapp.api_sessions (id)
      on update cascade on delete cascade;
    raise notice 'D-07: FK api_messages.session_id -> api_sessions criada';
  end if;
end $$;

do $$
declare
  orphan_count integer;
begin
  select count(*) into orphan_count
    from whatsapp.api_media m
   where not exists (select 1 from whatsapp.api_sessions s where s.id = m.session_id);
  if orphan_count > 0 then
    raise notice 'D-07: api_media tem % session_id órfão(s); FK api_media_session_id_fkey NÃO criada', orphan_count;
  elsif not exists (
    select 1 from pg_constraint
     where conname = 'api_media_session_id_fkey'
       and conrelid = 'whatsapp.api_media'::regclass
  ) then
    alter table whatsapp.api_media
      add constraint api_media_session_id_fkey
      foreign key (session_id) references whatsapp.api_sessions (id)
      on update cascade on delete cascade;
    raise notice 'D-07: FK api_media.session_id -> api_sessions criada';
  end if;
end $$;

do $$
declare
  orphan_count integer;
begin
  select count(*) into orphan_count
    from whatsapp.api_products p
   where not exists (select 1 from whatsapp.api_sessions s where s.id = p.session_id);
  if orphan_count > 0 then
    raise notice 'D-07: api_products tem % session_id órfão(s); FK api_products_session_id_fkey NÃO criada', orphan_count;
  elsif not exists (
    select 1 from pg_constraint
     where conname = 'api_products_session_id_fkey'
       and conrelid = 'whatsapp.api_products'::regclass
  ) then
    alter table whatsapp.api_products
      add constraint api_products_session_id_fkey
      foreign key (session_id) references whatsapp.api_sessions (id)
      on update cascade on delete cascade;
    raise notice 'D-07: FK api_products.session_id -> api_sessions criada';
  end if;
end $$;

notify pgrst, 'reload schema';
