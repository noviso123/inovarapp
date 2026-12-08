-- Fase 3 D-04 — colunas de assinatura/pagamento em budgets e
-- gas_tipo/tensao em air_conditioners (divergência baseline x código).
--
-- O QUE ESTE ARQUIVO FAZ
--   * budgets: cria as 7 colunas que o modelo de domínio já prevê
--     (assinatura, assinatura_em, assinatura_path, pago, pago_em,
--     valor_recebido, cancelado_em).
--   * air_conditioners: reaplica, de forma idempotente, o DDL da migration
--     20261004_air_conditioner_gas_voltage.sql (gas_tipo, tensao + checks).
--
-- POR QUE A 20261004 NÃO ESTÁ EM PRODUÇÃO
--   O baseline 20261208 (extração real da produção em 2026-12-08) prova que
--   air_conditioners NÃO tem gas_tipo/tensao, embora o arquivo 20261004
--   exista no repo. As 13 migrations foram aplicadas pelo Dashboard/SQL
--   Editor, sem runner e sem comparação com
--   supabase_migrations.schema_migrations (ver D-15): não há registro no
--   repo de qual arquivo foi aplicado, em que ordem e em que versão. Ou a
--   20261004 nunca foi aplicada, ou foi aplicada noutro banco. A
--   verificação (D-15) dirá qual dos dois — este arquivo reaplica o DDL
--   com IF NOT EXISTS, então é seguro aplicar nos dois casos.
--
-- ATENÇÃO — budgets: LEIA ANTES DE USAR AS COLUNAS
--   O aplicativo hoje NÃO lê/escreve essas 7 informações como colunas: elas
--   vivem dentro de budgets.descricao, como chaves JSON (budgetMetadata em
--   core/adapter/supabase/budget.go; team_budgets.go e budget_response.go
--   leem/escrevem assinatura, assinatura_em, assinatura_path, pago,
--   pago_em, valor_recebido e cancelado_em nesse JSON). As colunas criadas
--   aqui nascem NULL (pago = false) e NÃO são populadas nem consumidas pelo
--   código atual — criá-las alinha o schema ao modelo de domínio e
--   desbloqueia consultas indexadas futuras, mas NÃO migra os dados.
--   Um backfill descricao-JSON -> colunas é um passo separado e deliberado:
--   NÃO foi incluído aqui porque descricao nem sempre é JSON (orçamentos
--   antigos guardam texto livre), então um `descricao::jsonb` cego falharia;
--   o backfill precisa de guarda (só linhas com JSON válido) e verificação
--   no banco antes de qualquer UPDATE em produção.
--   Já gas_tipo/tensao SÃO consumidas pelo código hoje (team_appliances.go
--   as escreve via PostgREST; sync.go e a UI as leem com fallback R-410A /
--   220V): sem estas colunas, a escrita de aparelhos falha no PostgREST.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).
-- Idempotente: pode ser reaplicada sem efeito.

-- budgets: 7 colunas de assinatura/pagamento (ver cabeçalho: ainda sem
-- consumidor no código; dados atuais vivem em descricao JSON).
alter table public.budgets
  add column if not exists assinatura text,
  add column if not exists assinatura_em timestamptz,
  add column if not exists assinatura_path text,
  add column if not exists pago boolean not null default false,
  add column if not exists pago_em timestamptz,
  add column if not exists valor_recebido numeric(10,2),
  add column if not exists cancelado_em timestamptz;

-- air_conditioners: reaplicação idempotente da 20261004 (colunas consumidas
-- pelo código; sem elas a escrita de aparelhos falha no PostgREST).
alter table public.air_conditioners
  add column if not exists gas_tipo text not null default 'R-410A',
  add column if not exists tensao text not null default '220V';

alter table public.air_conditioners
  drop constraint if exists air_conditioners_gas_tipo_check,
  add constraint air_conditioners_gas_tipo_check
    check (gas_tipo in ('R-410A', 'R-32', 'R-22', 'Outro')),
  drop constraint if exists air_conditioners_tensao_check,
  add constraint air_conditioners_tensao_check
    check (tensao in ('220V', '110V', 'Bivolt'));

-- O PostgREST cacheia o schema: recarrega para expor as colunas novas sem
-- esperar o restart. (Também cobre a falta do notify na 20261007130000 —
-- ver D-20.)
notify pgrst, 'reload schema';
