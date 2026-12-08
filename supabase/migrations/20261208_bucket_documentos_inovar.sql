-- Fase 3 D-22 (a) — versionar a criação do bucket documentos-inovar.
--
-- O bucket é usado pelo código desde o início (Storage: assinaturas,
-- fotos, config/tecnico.json, conexões Google em config/google/*.json),
-- mas nunca foi versionado: nenhuma migration o cria. Se o projeto for
-- recriado, o bucket não existe e os uploads falham. Esta migration o
-- cria de forma idempotente.
--
-- ACESSO: SOMENTE service_role. Nenhuma policy de Storage para
-- authenticated/anon é criada aqui, de propósito: o código Go acessa o
-- bucket exclusivamente com a service-role key (storage.go,
-- calendar_feed.go, calendar_tokens.go, push_storage.go) e o service
-- role ignora RLS/policies de Storage. Criar policies para authenticated
-- MUDARIA a postura de segurança (qualquer usuário logado passaria a ler
-- objetos do bucket) sem nenhum uso no código — por isso a decisão é
-- "só via service_role", documentada no README.md (D-22).
--
-- ESTADO EM PRODUÇÃO: NÃO VERIFICADO — o baseline não reproduz objetos
-- storage.*. O dono confere no painel (Storage > documentos-inovar)
-- após aplicar; se o bucket já existir com public=true, esta migration
-- NÃO o torna privado (ON CONFLICT DO NOTHING) — o dono corrige no
-- painel e anota.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).

insert into storage.buckets (id, name, public)
values ('documentos-inovar', 'documentos-inovar', false)
on conflict (id) do nothing;

notify pgrst, 'reload schema';
