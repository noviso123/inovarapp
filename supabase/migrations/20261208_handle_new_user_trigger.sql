-- Fase 3 D-06 — trigger de handle_new_user() em auth.users.
--
-- CONTEXTO
--   A função public.handle_new_user() EXISTE em produção (baseline
--   20261208, seção 5: insere em profiles + customers a partir de
--   new.raw_user_meta_data), mas o baseline NÃO cobre o schema auth, então
--   o vínculo com auth.users nunca foi verificado por aqui: não se sabe se
--   existe um trigger AFTER INSERT em auth.users chamando a função, nem
--   com que nome. O ESCOPO.md afirmava "triggers (novo usuário ->
--   perfil+cadastro)" sem essa prova.
--
-- O QUE ESTE ARQUIVO FAZ
--   Cria o trigger on_auth_user_created (AFTER INSERT em auth.users ->
--   public.handle_new_user()), MAS SÓ SE ainda não existir nenhum trigger
--   em auth.users que execute public.handle_new_user(). A guarda evita o
--   pior cenário de aplicar às cegas: dois triggers chamando a função
--   fariam o segundo INSERT em profiles falhar por PK duplicada e
--   quebrariam o signup. Se já existir um trigger com esse papel (qualquer
--   nome), nada é criado — o NOTICE registra o fato.
--
--   A função em si NÃO é alterada: o corpo do baseline é a fonte da
--   verdade. Se o trigger já existia com outro nome, ele continua valendo.
--
-- VERIFICAÇÃO (passo do dono, no Dashboard/SQL Editor — ver README.md):
--   select tgname, tgfoid::regproc from pg_trigger t
--     join pg_class c on c.oid = t.tgrelid
--     join pg_namespace n on n.oid = c.relnamespace
--    where n.nspname = 'auth' and c.relname = 'users' and not t.tgisinternal;
--   Esperado: uma linha com tgfoid = public.handle_new_user() (nome
--   on_auth_user_created, se criado por esta migration, ou o nome
--   pré-existente). Se não houver nenhuma linha, o signup não cria
--   profiles/customers — aplicar esta migration resolve.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).
-- Idempotente: reaplicar não cria trigger duplicado.

do $$
begin
  if exists (
    select 1
      from pg_trigger t
      join pg_class c on c.oid = t.tgrelid
      join pg_namespace n on n.oid = c.relnamespace
      join pg_proc p on p.oid = t.tgfoid
      join pg_namespace pn on pn.oid = p.pronamespace
     where n.nspname = 'auth'
       and c.relname = 'users'
       and pn.nspname = 'public'
       and p.proname = 'handle_new_user'
       and not t.tgisinternal
  ) then
    raise notice 'D-06: auth.users já tem trigger para public.handle_new_user(); nada criado';
  elsif exists (
    select 1
      from pg_trigger t
      join pg_class c on c.oid = t.tgrelid
      join pg_namespace n on n.oid = c.relnamespace
     where n.nspname = 'auth'
       and c.relname = 'users'
       and t.tgname = 'on_auth_user_created'
       and not t.tgisinternal
  ) then
    raise notice 'D-06: já existe um trigger on_auth_user_created em auth.users com outra função; inspecionar antes de criar';
  else
    create trigger on_auth_user_created
      after insert on auth.users
      for each row execute function public.handle_new_user();
    raise notice 'D-06: trigger on_auth_user_created criado em auth.users';
  end if;
end $$;

notify pgrst, 'reload schema';
