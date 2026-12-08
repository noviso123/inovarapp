-- ============================================================================
-- Baseline de schema e RLS — InovarApp (P1-3)
-- Arquivo: supabase/migrations/20261208_baseline_schema_rls.sql
-- Data da extração: 2026-12-08 (sessão 12:09–13:01 -03, re-verificação
--   15:44–16:00 UTC), projeto Supabase InovarApp, ref ycpswioserctavijhnre.
-- Fonte: ~/workspace/inovarapp/EXTRACAO-SUPABASE-2026-12-08.md
--   (somente SELECTs no SQL Editor do Supabase; nada foi alterado no banco)
--
-- O QUE ESTE BASELINE COBRE (reproduz o estado real do banco em 08/12/2026;
-- NÃO corrige nenhum achado — as correções vão para a Fase 3):
--   * 37 tabelas, 297 colunas — public: 14 tabelas / 176 colunas;
--     whatsapp: 23 tabelas / 121 colunas. Todas BASE TABLE.
--   * 36 primary keys (whatsapp.whatsmeow_version NÃO tem PK — reproduzido
--     como está; ver "Achados reproduzidos" abaixo).
--   * 34 foreign keys (public 21, whatsapp 13) com as regras ON DELETE /
--     ON UPDATE extraídas.
--   * 36 constraints CHECK/UNIQUE (public 17, whatsapp 19).
--   * 63 índices enumerados na §6 da extração + 1 índice de constraint
--     UNIQUE documentado só na §9 (whatsmeow_lid_map_pn_key), totalizando
--     64 objetos de índice criados por este arquivo (36 PKs + 9 UNIQUEs
--     criados automaticamente pelas constraints + 19 CREATE INDEX
--     explícitos). Ver "Lacuna de contagem" abaixo.
--   * RLS habilitado em 20 tabelas (as 14 de public + whatsapp.api_media,
--     api_messages, api_products, api_sessions, app_settings,
--     webhook_events). relforcerowsecurity=false em todas (padrão).
--   * 44 policies RLS, todas em public, todas PERMISSIVE, roles =
--     {authenticated}, com a definição exata extraída (qual / with_check).
--   * 10 triggers (todos em public; nenhum em whatsapp), 8 deles
--     BEFORE UPDATE ... set_updated_at().
--   * 17 funções com corpos extraídos da produção via pg_get_functiondef()
--     em 2026-12-08 (seção 5; registro em FUNCOES-SUPABASE-2026-12-08.md).
--
-- ACHADOS REPRODUZIDOS COMO ESTÃO (NÃO corrigidos aqui; vão para a Fase 3):
--   * public.contracts e public.invoices têm RLS habilitado mas ZERO
--     policies — ou seja, com RLS ativo e sem policy, o role authenticated
--     não tem acesso a essas tabelas. Reproduzido fielmente.
--   * whatsapp.whatsmeow_version não tem primary key nem índices.
--   * Não existe trigger set_updated_at em contracts, invoices,
--     service_history, whatsapp_message_attempts nem
--     whatsapp_delivery_receipts (contracts e invoices TÊM coluna
--     updated_at, mas sem trigger).
--   * handle_new_user() existe como função, mas sem trigger em
--     public/whatsapp (provavelmente ligada a auth.users, fora do escopo
--     da extração).
--   * Não existe a tabela whatsapp.whatsmeow_app_state_keys (só
--     whatsmeow_app_state_mutation_macs, whatsmeow_app_state_sync_keys e
--     whatsmeow_app_state_version).
--
-- CORPOS DAS FUNÇÕES — COMPLETADO em 2026-12-08:
--   Os corpos das 17 funções foram extraídos da produção via
--   pg_get_functiondef() (14:04–14:05 -03) e incorporados à seção 5
--   deste arquivo, antes de RLS/policies/triggers. Este arquivo AGORA
--   É diretamente aplicável num banco limpo (ordem de criação respeitada:
--   tabelas → funções → RLS → policies → triggers).
--   A aplicação do baseline num banco limpo ainda NÃO foi testada
--   (verificação pós-lote). A sintaxe SQL foi validada com pglast
--   (parse do arquivo inteiro) — ver README.md.
--
-- LACUNA DE CONTAGEM (índices):
--   O resumo da extração afirma "65 índices (public 35, whatsapp 30)",
--   mas a listagem detalhada da §6 soma 63 (public 36, whatsapp 27) e o
--   grep das definições CREATE INDEX confirma 63. Além disso, a §9
--   documenta a constraint UNIQUE whatsmeow_lid_map_pn_key, cujo índice
--   NÃO aparece na listagem da §6 — este arquivo a cria como constraint
--   (o índice é gerado automaticamente), chegando a 64 objetos de índice.
--   Falta 1 índice para os "65" do resumo, sem definição conhecida:
--   NENHUM índice foi inventado para fechar a conta. Re-verificar com
--   pg_indexes na próxima extração.
--
-- OUTROS ITENS DOCUMENTADOS, NÃO APLICADOS POR ESTA MIGRATION:
--   * Jobs pg_cron (cron.job, jobname like 'inovar-%'): 4 jobs ativos —
--     inovar-whatsapp-alertas (*/15 * * * *), inovar-whatsapp-agenda-1h
--     (7,22,37,52 * * * *), inovar-whatsapp-fila (* * * * *) e
--     inovar-whatsapp-fila-limpeza (17 3 * * *). Listados aqui apenas como
--     registro; a criação de jobs depende da extensão pg_cron e das
--     funções (corpos agora incluídos na seção 5) — fora do escopo deste baseline.
--   * Segredo no Vault: confirmado que EXISTE um segredo de nome
--     'inovar_vercel_cron_secret' (só o nome foi consultado; o valor NÃO
--     foi recuperado nem é reproduzido aqui).
--   * A FK public.profiles(id) referencia auth.users(id) — schema auth é
--     gerenciado pelo Supabase Auth e existe em qualquer projeto Supabase.
--
-- USO: executar UMA ÚNICA VEZ num banco limpo. NÃO aplicar no banco de
--   produção. Não altera nenhuma policy/tabela existente — é um baseline,
--   não uma correção.
-- ============================================================================

BEGIN;

CREATE SCHEMA IF NOT EXISTS whatsapp;

-- ============================================================================
-- 1. TABELAS — public (14)
-- ============================================================================

CREATE TABLE IF NOT EXISTS public.air_conditioners (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    cliente_id uuid NOT NULL,
    tipo text,
    marca text NOT NULL,
    modelo text,
    btus integer,
    numero_serie text,
    ambiente text,
    local_instalacao text,
    data_instalacao date,
    ultima_manutencao date,
    observacoes text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS public.appointments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    service_id uuid NOT NULL,
    cliente_id uuid NOT NULL,
    tecnico_id uuid,
    data date NOT NULL,
    hora text,
    status text DEFAULT 'AGENDADO'::text NOT NULL,
    observacoes text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS public.budgets (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    numero text NOT NULL,
    cliente_id uuid NOT NULL,
    service_id uuid,
    data date DEFAULT CURRENT_DATE NOT NULL,
    validade date,
    descricao text,
    tipo_servico text,
    btus integer,
    valor_mao_obra numeric(10,2) DEFAULT 0 NOT NULL,
    valor_material numeric(10,2) DEFAULT 0 NOT NULL,
    valor_total numeric(10,2) DEFAULT 0 NOT NULL,
    condicoes text,
    responsavel_tecnico text,
    status text DEFAULT 'RASCUNHO'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT budgets_numero_key UNIQUE (numero),
    CONSTRAINT budgets_status_check CHECK ((status = ANY (ARRAY['RASCUNHO'::text, 'ENVIADO'::text, 'APROVADO'::text, 'RECUSADO'::text, 'EXPIRADO'::text, 'CANCELADO'::text])))
);

CREATE TABLE IF NOT EXISTS public.contracts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    numero text NOT NULL,
    cliente_id uuid NOT NULL,
    descricao text,
    tipo text,
    data_inicio date DEFAULT CURRENT_DATE NOT NULL,
    data_fim date,
    valor_mensal numeric(10,2) DEFAULT 0 NOT NULL,
    dia_vencimento integer,
    status text DEFAULT 'ATIVO'::text NOT NULL,
    observacoes text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT contracts_numero_key UNIQUE (numero),
    CONSTRAINT contracts_dia_vencimento_check CHECK ((dia_vencimento >= 1) AND (dia_vencimento <= 31)),
    CONSTRAINT contracts_status_check CHECK ((status = ANY (ARRAY['ATIVO'::text, 'PAUSADO'::text, 'ENCERRADO'::text])))
);

CREATE TABLE IF NOT EXISTS public.customers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    profile_id uuid,
    nome text NOT NULL,
    cpf_cnpj text,
    whatsapp text,
    cep text,
    endereco text,
    numero text,
    complemento text,
    bairro text,
    cidade text,
    estado text DEFAULT 'ES'::text,
    observacoes text,
    ativo boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT customers_profile_id_key UNIQUE (profile_id)
);

CREATE TABLE IF NOT EXISTS public.invoices (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    numero text NOT NULL,
    cliente_id uuid NOT NULL,
    contract_id uuid,
    budget_id uuid,
    descricao text NOT NULL,
    competencia text,
    data_vencimento date NOT NULL,
    valor numeric(10,2) DEFAULT 0 NOT NULL,
    desconto numeric(10,2) DEFAULT 0 NOT NULL,
    acrescimo numeric(10,2) DEFAULT 0 NOT NULL,
    valor_pago numeric(10,2),
    forma_pagamento text,
    data_pagamento date,
    status text DEFAULT 'PENDENTE'::text NOT NULL,
    observacoes text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT invoices_numero_key UNIQUE (numero),
    CONSTRAINT invoices_status_check CHECK ((status = ANY (ARRAY['PENDENTE'::text, 'PAGO'::text, 'CANCELADO'::text])))
);

CREATE TABLE IF NOT EXISTS public.pix_keys (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tipo text NOT NULL,
    chave text NOT NULL,
    favorecido text NOT NULL,
    banco text,
    cidade text,
    ativa boolean DEFAULT true NOT NULL,
    padrao boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT pix_keys_tipo_check CHECK ((tipo = ANY (ARRAY['CPF'::text, 'CNPJ'::text, 'TELEFONE'::text, 'EMAIL'::text, 'ALEATORIA'::text])))
);

CREATE TABLE IF NOT EXISTS public.profiles (
    id uuid NOT NULL,
    nome text DEFAULT ''::text NOT NULL,
    email text DEFAULT ''::text NOT NULL,
    telefone text,
    tipo text DEFAULT 'CLIENTE'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT profiles_tipo_check CHECK ((tipo = ANY (ARRAY['CLIENTE'::text, 'TECNICO'::text, 'ADMIN'::text])))
);

CREATE TABLE IF NOT EXISTS public.service_history (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    service_id uuid,
    cliente_id uuid NOT NULL,
    aparelho_id uuid,
    tecnico_id uuid,
    data date DEFAULT CURRENT_DATE NOT NULL,
    descricao text,
    problema text,
    diagnostico text,
    solucao text,
    pecas_utilizadas text,
    observacoes text,
    valor numeric(10,2),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS public.services (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    cliente_id uuid NOT NULL,
    aparelho_id uuid,
    tecnico_id uuid,
    tipo text NOT NULL,
    descricao text,
    problema text,
    data_solicitacao timestamp with time zone DEFAULT now() NOT NULL,
    data_agendamento date,
    hora_agendamento text,
    status text DEFAULT 'PENDENTE'::text NOT NULL,
    valor numeric(10,2),
    observacoes text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    data_inicio date,
    data_conclusao date,
    data_cancelamento date,
    motivo_cancelamento text,
    PRIMARY KEY (id),
    CONSTRAINT services_status_check CHECK ((status = ANY (ARRAY['PENDENTE'::text, 'AGENDADO'::text, 'EM_ANDAMENTO'::text, 'CONCLUIDO'::text, 'CANCELADO'::text]))),
    CONSTRAINT services_tipo_check CHECK ((tipo = ANY (ARRAY['INSTALACAO'::text, 'MANUTENCAO_PREVENTIVA'::text, 'MANUTENCAO_CORRETIVA'::text, 'HIGIENIZACAO'::text, 'LIMPEZA'::text, 'RECARGA_GAS'::text, 'AVALIACAO'::text, 'OUTRO'::text])))
);

CREATE TABLE IF NOT EXISTS public.technicians (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    profile_id uuid,
    especialidade text,
    ativo boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT technicians_profile_id_key UNIQUE (profile_id)
);

CREATE TABLE IF NOT EXISTS public.whatsapp_delivery_receipts (
    idempotency_key text NOT NULL,
    accepted_at timestamp with time zone NOT NULL,
    PRIMARY KEY (idempotency_key)
);

CREATE TABLE IF NOT EXISTS public.whatsapp_message_attempts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    message_id uuid NOT NULL,
    attempt_number integer NOT NULL,
    status text NOT NULL,
    error_message text,
    started_at timestamp with time zone NOT NULL,
    finished_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT whatsapp_message_attempts_status_check CHECK ((status = ANY (ARRAY['enviado'::text, 'falha'::text])))
);

CREATE TABLE IF NOT EXISTS public.whatsapp_message_queue (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    idempotency_key text NOT NULL,
    event_type text NOT NULL,
    recipient_phone text NOT NULL,
    message_text text DEFAULT ''::text NOT NULL,
    document_url text,
    document_storage_path text,
    document_name text,
    scheduled_at timestamp with time zone DEFAULT now() NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone,
    status text DEFAULT 'pendente'::text NOT NULL,
    attempt_count integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    last_error text,
    sensitive boolean DEFAULT false NOT NULL,
    source_entity_type text,
    source_entity_id text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    sent_at timestamp with time zone,
    PRIMARY KEY (id),
    CONSTRAINT whatsapp_message_queue_idempotency_key_key UNIQUE (idempotency_key),
    CONSTRAINT whatsapp_message_queue_attempt_count_check CHECK ((attempt_count >= 0)),
    CONSTRAINT whatsapp_message_queue_status_check CHECK ((status = ANY (ARRAY['pendente'::text, 'processando'::text, 'enviado'::text, 'falha'::text, 'cancelado'::text, 'expirado'::text])))
);

-- ============================================================================
-- 2. TABELAS — whatsapp (23)
-- ============================================================================

CREATE TABLE IF NOT EXISTS whatsapp.api_media (
    id text NOT NULL,
    session_id text NOT NULL,
    payload bytea NOT NULL,
    content_type text DEFAULT 'application/octet-stream'::text NOT NULL,
    filename text DEFAULT ''::text NOT NULL,
    created_at bigint NOT NULL,
    PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS whatsapp.api_messages (
    id bigint NOT NULL,
    session_id text NOT NULL,
    chat_jid text NOT NULL,
    message_id text NOT NULL,
    sender text DEFAULT ''::text NOT NULL,
    from_me boolean DEFAULT false NOT NULL,
    text text DEFAULT ''::text NOT NULL,
    media_type text DEFAULT ''::text NOT NULL,
    timestamp bigint NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT api_messages_session_id_chat_jid_message_id_key UNIQUE (session_id, chat_jid, message_id)
);

CREATE TABLE IF NOT EXISTS whatsapp.api_products (
    id text NOT NULL,
    session_id text NOT NULL,
    sku text DEFAULT ''::text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    price text DEFAULT ''::text NOT NULL,
    currency text DEFAULT 'BRL'::text NOT NULL,
    image_url text DEFAULT ''::text NOT NULL,
    created_at bigint NOT NULL,
    updated_at bigint NOT NULL,
    PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS whatsapp.api_sessions (
    id text NOT NULL,
    device_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT api_sessions_device_id_key UNIQUE (device_id)
);

CREATE TABLE IF NOT EXISTS whatsapp.app_settings (
    key text NOT NULL,
    value text NOT NULL,
    PRIMARY KEY (key)
);

CREATE TABLE IF NOT EXISTS whatsapp.webhook_events (
    id text NOT NULL,
    payload bytea NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    available_at bigint DEFAULT 0 NOT NULL,
    created_at bigint DEFAULT 0 NOT NULL,
    PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_app_state_mutation_macs (
    jid text NOT NULL,
    name text NOT NULL,
    version bigint NOT NULL,
    index_mac bytea NOT NULL,
    value_mac bytea NOT NULL,
    PRIMARY KEY (jid, name, version, index_mac),
    CONSTRAINT whatsmeow_app_state_mutation_macs_index_mac_check CHECK ((length(index_mac) = 32)),
    CONSTRAINT whatsmeow_app_state_mutation_macs_value_mac_check CHECK ((length(value_mac) = 32))
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_app_state_sync_keys (
    jid text NOT NULL,
    key_id bytea NOT NULL,
    key_data bytea NOT NULL,
    timestamp bigint NOT NULL,
    fingerprint bytea NOT NULL,
    PRIMARY KEY (jid, key_id)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_app_state_version (
    jid text NOT NULL,
    name text NOT NULL,
    version bigint NOT NULL,
    hash bytea NOT NULL,
    PRIMARY KEY (jid, name),
    CONSTRAINT whatsmeow_app_state_version_hash_check CHECK ((length(hash) = 128))
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_chat_settings (
    our_jid text NOT NULL,
    chat_jid text NOT NULL,
    muted_until bigint DEFAULT 0 NOT NULL,
    pinned boolean DEFAULT false NOT NULL,
    archived boolean DEFAULT false NOT NULL,
    PRIMARY KEY (our_jid, chat_jid)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_contacts (
    our_jid text NOT NULL,
    their_jid text NOT NULL,
    first_name text,
    full_name text,
    push_name text,
    business_name text,
    redacted_phone text,
    PRIMARY KEY (our_jid, their_jid)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_device (
    jid text NOT NULL,
    lid text,
    facebook_uuid uuid,
    registration_id bigint NOT NULL,
    noise_key bytea NOT NULL,
    identity_key bytea NOT NULL,
    signed_pre_key bytea NOT NULL,
    signed_pre_key_id integer NOT NULL,
    signed_pre_key_sig bytea NOT NULL,
    adv_key bytea NOT NULL,
    adv_details bytea NOT NULL,
    adv_account_sig bytea NOT NULL,
    adv_account_sig_key bytea NOT NULL,
    adv_device_sig bytea NOT NULL,
    platform text DEFAULT ''::text NOT NULL,
    business_name text DEFAULT ''::text NOT NULL,
    push_name text DEFAULT ''::text NOT NULL,
    lid_migration_ts bigint DEFAULT 0 NOT NULL,
    companion_meta_nonce text DEFAULT ''::text NOT NULL,
    PRIMARY KEY (jid),
    CONSTRAINT whatsmeow_device_adv_account_sig_check CHECK ((length(adv_account_sig) = 64)),
    CONSTRAINT whatsmeow_device_adv_account_sig_key_check CHECK ((length(adv_account_sig_key) = 32)),
    CONSTRAINT whatsmeow_device_adv_device_sig_check CHECK ((length(adv_device_sig) = 64)),
    CONSTRAINT whatsmeow_device_identity_key_check CHECK ((length(identity_key) = 32)),
    CONSTRAINT whatsmeow_device_noise_key_check CHECK ((length(noise_key) = 32)),
    CONSTRAINT whatsmeow_device_registration_id_check CHECK (((registration_id >= 0) AND (registration_id < 4294967296))),
    CONSTRAINT whatsmeow_device_signed_pre_key_check CHECK ((length(signed_pre_key) = 32)),
    CONSTRAINT whatsmeow_device_signed_pre_key_id_check CHECK (((signed_pre_key_id >= 0) AND (signed_pre_key_id < 16777216))),
    CONSTRAINT whatsmeow_device_signed_pre_key_sig_check CHECK ((length(signed_pre_key_sig) = 64))
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_event_buffer (
    our_jid text NOT NULL,
    ciphertext_hash bytea NOT NULL,
    plaintext bytea,
    server_timestamp bigint NOT NULL,
    insert_timestamp bigint NOT NULL,
    PRIMARY KEY (our_jid, ciphertext_hash),
    CONSTRAINT whatsmeow_event_buffer_ciphertext_hash_check CHECK ((length(ciphertext_hash) = 32))
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_identity_keys (
    our_jid text NOT NULL,
    their_id text NOT NULL,
    identity bytea NOT NULL,
    PRIMARY KEY (our_jid, their_id),
    CONSTRAINT whatsmeow_identity_keys_identity_check CHECK ((length(identity) = 32))
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_lid_map (
    lid text NOT NULL,
    pn text NOT NULL,
    PRIMARY KEY (lid),
    CONSTRAINT whatsmeow_lid_map_pn_key UNIQUE (pn)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_message_secrets (
    our_jid text NOT NULL,
    chat_jid text NOT NULL,
    sender_jid text NOT NULL,
    message_id text NOT NULL,
    key bytea NOT NULL,
    PRIMARY KEY (our_jid, chat_jid, sender_jid, message_id)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_nct_salt (
    our_jid text NOT NULL,
    salt bytea NOT NULL,
    PRIMARY KEY (our_jid)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_pre_keys (
    jid text NOT NULL,
    key_id integer NOT NULL,
    key bytea NOT NULL,
    uploaded boolean NOT NULL,
    PRIMARY KEY (jid, key_id),
    CONSTRAINT whatsmeow_pre_keys_key_check CHECK ((length(key) = 32)),
    CONSTRAINT whatsmeow_pre_keys_key_id_check CHECK (((key_id >= 0) AND (key_id < 16777216)))
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_privacy_tokens (
    our_jid text NOT NULL,
    their_jid text NOT NULL,
    token bytea NOT NULL,
    timestamp bigint NOT NULL,
    sender_timestamp bigint,
    PRIMARY KEY (our_jid, their_jid)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_retry_buffer (
    our_jid text NOT NULL,
    chat_jid text NOT NULL,
    message_id text NOT NULL,
    format text NOT NULL,
    plaintext bytea NOT NULL,
    timestamp bigint NOT NULL,
    PRIMARY KEY (our_jid, chat_jid, message_id)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_sender_keys (
    our_jid text NOT NULL,
    chat_id text NOT NULL,
    sender_id text NOT NULL,
    sender_key bytea NOT NULL,
    PRIMARY KEY (our_jid, chat_id, sender_id)
);

CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_sessions (
    our_jid text NOT NULL,
    their_id text NOT NULL,
    session bytea,
    PRIMARY KEY (our_jid, their_id)
);

-- ACHADO REPRODUZIDO (Fase 3): whatsapp.whatsmeow_version NÃO tem primary
-- key nem índices no banco real. Reproduzido fielmente, sem PK inventada.
CREATE TABLE IF NOT EXISTS whatsapp.whatsmeow_version (
    version integer,
    compat integer
);

-- ============================================================================
-- 3. FOREIGN KEYS (34: public 21, whatsapp 13)
--    Public: todas ON UPDATE NO ACTION (padrão, omitido). Whatsapp: todas
--    ON UPDATE CASCADE ON DELETE CASCADE.
--    Nota: a extração registra que uma consulta por information_schema
--    retornou 36 linhas por causa do cross-join da FK composta em
--    whatsmeow_app_state_mutation_macs; a contagem autoritativa de
--    pg_constraint é 34 — reproduzida aqui.
-- ============================================================================

-- public (21)
ALTER TABLE public.air_conditioners ADD CONSTRAINT air_conditioners_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.appointments ADD CONSTRAINT appointments_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.appointments ADD CONSTRAINT appointments_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.services (id) ON DELETE CASCADE;
ALTER TABLE public.appointments ADD CONSTRAINT appointments_tecnico_id_fkey FOREIGN KEY (tecnico_id) REFERENCES public.technicians (id) ON DELETE SET NULL;
ALTER TABLE public.budgets ADD CONSTRAINT budgets_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.budgets ADD CONSTRAINT budgets_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.services (id) ON DELETE SET NULL;
ALTER TABLE public.contracts ADD CONSTRAINT contracts_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.customers ADD CONSTRAINT customers_profile_id_fkey FOREIGN KEY (profile_id) REFERENCES public.profiles (id) ON DELETE CASCADE;
ALTER TABLE public.invoices ADD CONSTRAINT invoices_budget_id_fkey FOREIGN KEY (budget_id) REFERENCES public.budgets (id) ON DELETE SET NULL;
ALTER TABLE public.invoices ADD CONSTRAINT invoices_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.invoices ADD CONSTRAINT invoices_contract_id_fkey FOREIGN KEY (contract_id) REFERENCES public.contracts (id) ON DELETE SET NULL;
-- auth.users é gerenciado pelo Supabase Auth; existe em todo projeto Supabase.
ALTER TABLE public.profiles ADD CONSTRAINT profiles_id_fkey FOREIGN KEY (id) REFERENCES auth.users (id) ON DELETE CASCADE;
ALTER TABLE public.service_history ADD CONSTRAINT service_history_aparelho_id_fkey FOREIGN KEY (aparelho_id) REFERENCES public.air_conditioners (id) ON DELETE SET NULL;
ALTER TABLE public.service_history ADD CONSTRAINT service_history_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.service_history ADD CONSTRAINT service_history_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.services (id) ON DELETE SET NULL;
ALTER TABLE public.service_history ADD CONSTRAINT service_history_tecnico_id_fkey FOREIGN KEY (tecnico_id) REFERENCES public.technicians (id) ON DELETE SET NULL;
ALTER TABLE public.services ADD CONSTRAINT services_aparelho_id_fkey FOREIGN KEY (aparelho_id) REFERENCES public.air_conditioners (id) ON DELETE SET NULL;
ALTER TABLE public.services ADD CONSTRAINT services_cliente_id_fkey FOREIGN KEY (cliente_id) REFERENCES public.customers (id) ON DELETE CASCADE;
ALTER TABLE public.services ADD CONSTRAINT services_tecnico_id_fkey FOREIGN KEY (tecnico_id) REFERENCES public.technicians (id) ON DELETE SET NULL;
ALTER TABLE public.technicians ADD CONSTRAINT technicians_profile_id_fkey FOREIGN KEY (profile_id) REFERENCES public.profiles (id) ON DELETE CASCADE;
ALTER TABLE public.whatsapp_message_attempts ADD CONSTRAINT whatsapp_message_attempts_message_id_fkey FOREIGN KEY (message_id) REFERENCES public.whatsapp_message_queue (id) ON DELETE CASCADE;

-- whatsapp (13)
ALTER TABLE whatsapp.whatsmeow_app_state_mutation_macs ADD CONSTRAINT whatsmeow_app_state_mutation_macs_jid_name_fkey FOREIGN KEY (jid, name) REFERENCES whatsapp.whatsmeow_app_state_version (jid, name) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_app_state_sync_keys ADD CONSTRAINT whatsmeow_app_state_sync_keys_jid_fkey FOREIGN KEY (jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_app_state_version ADD CONSTRAINT whatsmeow_app_state_version_jid_fkey FOREIGN KEY (jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_chat_settings ADD CONSTRAINT whatsmeow_chat_settings_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_contacts ADD CONSTRAINT whatsmeow_contacts_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_event_buffer ADD CONSTRAINT whatsmeow_event_buffer_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_identity_keys ADD CONSTRAINT whatsmeow_identity_keys_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_message_secrets ADD CONSTRAINT whatsmeow_message_secrets_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_nct_salt ADD CONSTRAINT whatsmeow_nct_salt_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_pre_keys ADD CONSTRAINT whatsmeow_pre_keys_jid_fkey FOREIGN KEY (jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_retry_buffer ADD CONSTRAINT whatsmeow_retry_buffer_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_sender_keys ADD CONSTRAINT whatsmeow_sender_keys_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE whatsapp.whatsmeow_sessions ADD CONSTRAINT whatsmeow_sessions_our_jid_fkey FOREIGN KEY (our_jid) REFERENCES whatsapp.whatsmeow_device (jid) ON UPDATE CASCADE ON DELETE CASCADE;

-- ============================================================================
-- 4. ÍNDICES EXPLÍCITOS (19)
--    Os demais índices do banco (36 PKs + 9 UNIQUEs de constraint) são
--    criados automaticamente pelas constraints acima, com os mesmos nomes.
--    whatsapp.whatsmeow_version não tem nenhum índice (reproduzido).
-- ============================================================================

CREATE INDEX IF NOT EXISTS idx_aparelhos_cliente ON public.air_conditioners USING btree (cliente_id);
CREATE INDEX IF NOT EXISTS idx_appt_tecnico ON public.appointments USING btree (tecnico_id);
CREATE INDEX IF NOT EXISTS idx_budgets_cliente ON public.budgets USING btree (cliente_id);
CREATE INDEX IF NOT EXISTS idx_history_cliente ON public.service_history USING btree (cliente_id);
CREATE INDEX IF NOT EXISTS idx_services_cliente ON public.services USING btree (cliente_id);
CREATE INDEX IF NOT EXISTS idx_services_tecnico ON public.services USING btree (tecnico_id);
CREATE INDEX IF NOT EXISTS services_lifecycle_dates_idx ON public.services USING btree (data_agendamento, data_inicio, data_conclusao, data_cancelamento);
CREATE INDEX IF NOT EXISTS services_lifecycle_status_idx ON public.services USING btree (status);
CREATE UNIQUE INDEX IF NOT EXISTS whatsapp_attempts_message_attempt_unique ON public.whatsapp_message_attempts USING btree (message_id, attempt_number);
CREATE INDEX IF NOT EXISTS whatsapp_attempts_message_idx ON public.whatsapp_message_attempts USING btree (message_id, attempt_number DESC);
CREATE UNIQUE INDEX IF NOT EXISTS whatsapp_one_active_appointment_reminder ON public.whatsapp_message_queue USING btree (source_entity_id, event_type) WHERE (status IN ('pendente'::text, 'processando'::text) AND source_entity_id IS NOT NULL AND event_type IN ('lembrete_agendamento_vespera'::text, 'lembrete_agendamento_uma_hora'::text));
CREATE UNIQUE INDEX IF NOT EXISTS whatsapp_one_active_maintenance_per_appliance ON public.whatsapp_message_queue USING btree (source_entity_type, source_entity_id) WHERE (event_type = 'lembrete_manutencao_recorrente'::text AND status IN ('pendente'::text, 'processando'::text) AND source_entity_id IS NOT NULL);
CREATE INDEX IF NOT EXISTS whatsapp_queue_due_idx ON public.whatsapp_message_queue USING btree (next_attempt_at, scheduled_at) WHERE status = 'pendente'::text;
CREATE INDEX IF NOT EXISTS whatsapp_queue_sent_cleanup_idx ON public.whatsapp_message_queue USING btree (sent_at) WHERE (status = 'enviado'::text AND sent_at IS NOT NULL);
CREATE INDEX IF NOT EXISTS whatsapp_queue_source_idx ON public.whatsapp_message_queue USING btree (source_entity_type, source_entity_id);
CREATE INDEX IF NOT EXISTS whatsapp_queue_status_created_idx ON public.whatsapp_message_queue USING btree (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_api_media_session ON whatsapp.api_media USING btree (session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_api_messages_chat ON whatsapp.api_messages USING btree (session_id, chat_jid, "timestamp");
CREATE INDEX IF NOT EXISTS idx_whatsmeow_privacy_tokens_our_jid_timestamp ON whatsapp.whatsmeow_privacy_tokens USING btree (our_jid, timestamp);

-- ============================================================================
-- ============================================================================
-- 5. FUNÇÕES (17) — CORPOS EXTRAÍDOS DA PRODUÇÃO (pg_get_functiondef)
--    Extração: 2026-12-08, 14:04–14:05 -03, SQL Editor do Supabase, projeto
--    InovarApp (ycpswioserctavijhnre); consulta somente leitura, nada
--    alterado no banco. Registro integral em
--    ~/workspace/inovarapp/FUNCOES-SUPABASE-2026-12-08.md.
--    16 das 17 são SECURITY DEFINER; a única exceção é set_updated_at().
--    Nenhuma função no schema whatsapp. As definições abaixo são a
--    reprodução exata do retorno de pg_get_functiondef() — nenhum corpo
--    foi inventado. As funções são criadas ANTES de RLS/policies/triggers
--    (seções 6–8), que as referenciam.
-- ============================================================================
CREATE OR REPLACE FUNCTION public.claim_whatsapp_message_queue(batch_size integer DEFAULT 25, lease_seconds integer DEFAULT 300) RETURNS SETOF whatsapp_message_queue LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public', 'auth' AS $function$ begin if coalesce(auth.role(), '') <> 'service_role' then raise exception 'service role required'; end if; update public.whatsapp_message_queue set status = 'expirado', message_text = '', last_error = 'mensagem expirada antes do envio', updated_at = now(), locked_until = null where status = 'pendente' and expires_at is not null and expires_at <= now(); update public.whatsapp_message_queue set status = 'pendente', locked_until = null, next_attempt_at = least(next_attempt_at, now()), last_error = coalesce(last_error, 'tentativa anterior interrompida; será retomada'), updated_at = now() where status = 'processando' and locked_until is not null and locked_until <= now(); return query with candidates as ( select q.id from public.whatsapp_message_queue q where q.status = 'pendente' and q.next_attempt_at <= now() and q.scheduled_at <= now() and (q.locked_until is null or q.locked_until <= now()) and (q.expires_at is null or q.expires_at > now()) order by q.next_attempt_at, q.scheduled_at, q.created_at for update skip locked limit greatest(1, least(batch_size, 100)) ) update public.whatsapp_message_queue q set status = 'processando', locked_until = now() + make_interval(secs => greatest(30, least(lease_seconds, 600))), attempt_count = q.attempt_count + 1, updated_at = now() from candidates c where q.id = c.id returning q.*; end; $function$;

CREATE OR REPLACE FUNCTION public.eh_admin() RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path TO 'public' AS $function$ select exists (select 1 from public.profiles where id = auth.uid() and tipo = 'ADMIN'); $function$;

CREATE OR REPLACE FUNCTION public.eh_tecnico() RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path TO 'public' AS $function$ select exists (select 1 from public.profiles where id = auth.uid() and tipo = 'TECNICO'); $function$;

CREATE OR REPLACE FUNCTION public.finish_whatsapp_message_attempt(p_message_id uuid, p_attempt_number integer, p_attempt_status text, p_error_message text, p_started_at timestamp with time zone, p_finished_at timestamp with time zone, p_retry_at timestamp with time zone DEFAULT NULL::timestamp with time zone) RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public', 'auth' AS $function$ declare message_row public.whatsapp_message_queue%rowtype; final_status text; begin if coalesce(auth.role(), '') <> 'service_role' then raise exception 'service role required'; end if; if p_attempt_status not in ('enviado', 'falha') then raise exception 'invalid attempt status'; end if; select * into message_row from public.whatsapp_message_queue where id = p_message_id for update; if not found or message_row.status <> 'processando' then return 'stale'; end if; if p_attempt_status = 'enviado' then final_status := 'enviado'; elsif message_row.expires_at is not null and (message_row.expires_at <= p_finished_at or p_retry_at is null or p_retry_at >= message_row.expires_at) then final_status := 'expirado'; else final_status := 'pendente'; end if; insert into public.whatsapp_message_attempts ( message_id, attempt_number, status, error_message, started_at, finished_at ) values ( p_message_id, p_attempt_number, p_attempt_status, nullif(p_error_message, ''), p_started_at, p_finished_at ) on conflict (message_id, attempt_number) do nothing; update public.whatsapp_message_queue set status = final_status, sent_at = case when final_status = 'enviado' then p_finished_at else sent_at end, next_attempt_at = case when final_status = 'pendente' then p_retry_at else next_attempt_at end, locked_until = null, last_error = case when final_status = 'enviado' then null when final_status = 'expirado' then coalesce(nullif(p_error_message, ''), 'mensagem expirada antes do envio') else nullif(p_error_message, '') end, message_text = case when final_status = 'enviado' and message_row.sensitive or final_status = 'expirado' then '' else message_text end, updated_at = p_finished_at where id = p_message_id; return final_status; end; $function$;

CREATE OR REPLACE FUNCTION public.guard_whatsapp_delivery_receipt() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public' AS $function$ begin if tg_op='INSERT' and exists(select 1 from public.whatsapp_delivery_receipts where idempotency_key=new.idempotency_key) then return null; end if; if new.status='enviado' then insert into public.whatsapp_delivery_receipts(idempotency_key,accepted_at) values(new.idempotency_key,coalesce(new.sent_at,now())) on conflict(idempotency_key) do nothing; end if; return new; end; $function$;

CREATE OR REPLACE FUNCTION public.handle_new_user() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'public' AS $function$ declare v_nome text; v_telefone text; begin v_nome := coalesce(nullif(trim(new.raw_user_meta_data->>'nome'), ''), split_part(new.email, '@', 1)); v_telefone := nullif(trim(new.raw_user_meta_data->>'telefone'), ''); insert into public.profiles (id, nome, email, telefone) values (new.id, v_nome, new.email, v_telefone); insert into public.customers (profile_id, nome, whatsapp) values (new.id, v_nome, v_telefone); return new; end $function$;

CREATE OR REPLACE FUNCTION public.keep_appointment_delivery_receipt() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public' AS $function$ begin if new.status='enviado' and new.event_type in('lembrete_agendamento_vespera','lembrete_agendamento_uma_hora') then insert into public.whatsapp_delivery_receipts(idempotency_key,accepted_at) values(regexp_replace(new.idempotency_key,'(:[0-9]{2}:[0-9]{2}):[0-9]{2}$','\1'),coalesce(new.sent_at,now())) on conflict(idempotency_key) do nothing; end if; return new; end; $function$;

CREATE OR REPLACE FUNCTION public.meu_customer_id() RETURNS uuid LANGUAGE sql STABLE SECURITY DEFINER SET search_path TO 'public' AS $function$ select id from public.customers where profile_id = auth.uid(); $function$;

CREATE OR REPLACE FUNCTION public.meu_technician_id() RETURNS uuid LANGUAGE sql STABLE SECURITY DEFINER SET search_path TO 'public' AS $function$ select id from public.technicians where profile_id = auth.uid(); $function$;

CREATE OR REPLACE FUNCTION public.proximo_numero_orcamento() RETURNS text LANGUAGE sql SECURITY DEFINER SET search_path TO 'public' AS $function$ select to_char(now(), 'YYYY') || '-' || lpad((coalesce(max(substring(b.numero from 6)::int), 0) + 1)::text, 4, '0') from public.budgets b where substring(b.numero from 1 for 4) = to_char(now(), 'YYYY'); $function$;

CREATE OR REPLACE FUNCTION public.purge_sent_whatsapp_message_queue() RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public' AS $function$ declare deleted_count integer; begin delete from public.whatsapp_message_queue where status = 'enviado' and sent_at is not null and sent_at < statement_timestamp() - interval '3 days'; get diagnostics deleted_count = row_count; return deleted_count; end; $function$;

CREATE OR REPLACE FUNCTION public.responder_orcamento(p_orcamento uuid, p_status text) RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'public' AS $function$ begin if p_status not in ('APROVADO','RECUSADO') then raise exception 'Status inválido.'; end if; update public.budgets set status = p_status, updated_at = now() where id = p_orcamento and cliente_id in (select id from public.customers where profile_id = auth.uid()); if not found then raise exception 'Orçamento não encontrado.'; end if; end $function$;

CREATE OR REPLACE FUNCTION public.schedule_appointment_whatsapp(p_payload jsonb) RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public', 'auth' AS $function$ declare service public.services; existing public.whatsapp_message_queue; service_id text:=p_payload->>'source_entity_id'; kind text:=p_payload->>'event_type'; message_key text:=p_payload->>'idempotency_key'; scheduled timestamptz; expiry timestamptz; begin if coalesce(auth.role(),'')<>'service_role' then raise exception 'service role required'; end if; if service_id is null or message_key is null or kind not in('lembrete_agendamento_vespera','lembrete_agendamento_uma_hora') then raise exception 'invalid appointment reminder'; end if; perform pg_advisory_xact_lock(hashtextextended('whatsapp-appointment:'||service_id||':'||kind,0)); select * into service from public.services where id::text=service_id for share; if not found or service.status<>'AGENDADO' or service.data_agendamento::text is distinct from p_payload->'metadata'->>'data_agendamento' or left(coalesce(service.hora_agendamento::text,''),5)<>left(coalesce(p_payload->'metadata'->>'hora_agendamento',''),5) or not exists(select 1 from public.customers where id=service.cliente_id and coalesce(ativo,true)) then return 'obsolete'; end if; if kind='lembrete_agendamento_vespera' then scheduled:=((service.data_agendamento-1)+time '09:00') at time zone 'America/Sao_Paulo'; expiry:=((service.data_agendamento-1)+time '20:00') at time zone 'America/Sao_Paulo'; else if service.hora_agendamento is null then return 'missing_time'; end if; expiry:=(service.data_agendamento+service.hora_agendamento::time) at time zone 'America/Sao_Paulo'; scheduled:=expiry-interval '1 hour'; end if; if expiry<=now() then return 'expired'; end if; if exists(select 1 from public.whatsapp_delivery_receipts where idempotency_key in(message_key,regexp_replace(message_key,'(:[0-9]{2}:[0-9]{2}):[0-9]{2}$','\1'))) then return 'already_sent'; end if; select * into existing from public.whatsapp_message_queue q where q.source_entity_id=service_id and q.event_type=kind and(q.idempotency_key=message_key or(q.metadata->>'data_agendamento'=service.data_agendamento::text and left(coalesce(q.metadata->>'hora_agendamento',''),5)=left(coalesce(service.hora_agendamento::text,''),5))) order by case q.status when 'enviado' then 0 when 'processando' then 1 when 'pendente' then 2 else 3 end,q.created_at limit 1 for update; if found then if existing.status='cancelado' and existing.attempt_count=0 and existing.last_error in('Agendamento alterado; aviso anterior cancelado','Agendamento alterado ou serviço encerrado; aviso anterior cancelado') then if exists(select 1 from public.whatsapp_message_queue where source_entity_id=service_id and event_type=kind and status='processando') then return 'processing'; end if; update public.whatsapp_message_queue set status='cancelado',updated_at=now(),last_error='Agendamento alterado; aviso anterior cancelado' where source_entity_id=service_id and event_type=kind and status='pendente'; update public.whatsapp_message_queue set status='pendente',scheduled_at=scheduled,next_attempt_at=scheduled,expires_at=expiry,last_error=null,locked_until=null,recipient_phone=p_payload->>'recipient_phone',message_text=p_payload->>'message_text',metadata=p_payload->'metadata',updated_at=now() where id=existing.id; return 'pendente'; end if; if existing.status='pendente' and existing.attempt_count=0 then update public.whatsapp_message_queue set scheduled_at=scheduled,next_attempt_at=scheduled,expires_at=expiry,recipient_phone=p_payload->>'recipient_phone',message_text=p_payload->>'message_text',metadata=p_payload->'metadata',updated_at=now() where id=existing.id; end if; return existing.status; end if; if exists(select 1 from public.whatsapp_message_queue where source_entity_id=service_id and event_type=kind and status='processando') then return 'processing'; end if; update public.whatsapp_message_queue set status='cancelado',updated_at=now(),last_error='Agendamento alterado; aviso anterior cancelado' where source_entity_id=service_id and event_type=kind and status='pendente'; insert into public.whatsapp_message_queue(idempotency_key,event_type,recipient_phone,message_text,scheduled_at,next_attempt_at,expires_at,source_entity_type,source_entity_id,metadata) values(message_key,kind,p_payload->>'recipient_phone',p_payload->>'message_text',scheduled,scheduled,expiry,'servico',service_id,p_payload->'metadata') on conflict(idempotency_key) do nothing; return 'pendente'; end; $function$;

CREATE OR REPLACE FUNCTION public.schedule_maintenance_whatsapp(p_payload jsonb) RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public', 'auth' AS $function$ declare appliance text := p_payload->>'source_entity_id'; message_key text := p_payload->>'idempotency_key'; latest_date date; existing public.whatsapp_message_queue; begin if coalesce(auth.role(),'')<>'service_role' then raise exception 'service role required'; end if; if appliance is null or message_key is null or p_payload->>'event_type'<>'lembrete_manutencao_recorrente' then raise exception 'invalid maintenance schedule'; end if; perform pg_advisory_xact_lock(hashtextextended('whatsapp-maintenance:'||appliance,0)); select max(d) into latest_date from(select ultima_manutencao::date as d from public.air_conditioners where id::text=appliance union all select data::date from public.service_history where aparelho_id::text=appliance union all select coalesce(data_conclusao,data_agendamento)::date from public.services where aparelho_id::text=appliance and status='CONCLUIDO') dates; if latest_date is null or latest_date<>(p_payload->'metadata'->>'ultima_manutencao')::date then return 'obsolete'; end if; if exists(select 1 from public.whatsapp_delivery_receipts where idempotency_key=message_key) then return 'already_sent'; end if; select * into existing from public.whatsapp_message_queue where idempotency_key=message_key for update; if found then if existing.status='cancelado' and existing.attempt_count=0 and existing.last_error='Ciclo de manutenção atualizado' then if exists(select 1 from public.whatsapp_message_queue where source_entity_id=appliance and event_type='lembrete_manutencao_recorrente' and status='processando') then return 'processing'; end if; update public.whatsapp_message_queue set status='cancelado',updated_at=now(),last_error='Ciclo de manutenção atualizado' where source_entity_id=appliance and event_type='lembrete_manutencao_recorrente' and status='pendente'; update public.whatsapp_message_queue set status='pendente',last_error=null,scheduled_at=(p_payload->>'scheduled_at')::timestamptz,next_attempt_at=(p_payload->>'next_attempt_at')::timestamptz,expires_at=(p_payload->>'expires_at')::timestamptz,recipient_phone=p_payload->>'recipient_phone',message_text=p_payload->>'message_text',metadata=p_payload->'metadata',locked_until=null,updated_at=now() where id=existing.id; return 'pendente'; end if; if existing.status='pendente' and existing.attempt_count=0 then update public.whatsapp_message_queue set recipient_phone=p_payload->>'recipient_phone',message_text=p_payload->>'message_text',metadata=p_payload->'metadata',updated_at=now() where id=existing.id; end if; return existing.status; end if; if exists(select 1 from public.whatsapp_message_queue where source_entity_id=appliance and event_type='lembrete_manutencao_recorrente' and status='processando') then return 'processing'; end if; if exists(select 1 from public.whatsapp_message_queue where source_entity_id=appliance and event_type='lembrete_manutencao_recorrente' and status='pendente' and metadata->>'proxima_manutencao'=p_payload->'metadata'->>'proxima_manutencao' and(expires_at is null or expires_at>now())) then return 'pending_existing'; end if; update public.whatsapp_message_queue set status='cancelado',updated_at=now(),last_error='Ciclo de manutenção atualizado',locked_until=null where source_entity_id=appliance and event_type='lembrete_manutencao_recorrente' and status='pendente'; insert into public.whatsapp_message_queue(idempotency_key,event_type,recipient_phone,message_text,scheduled_at,next_attempt_at,expires_at,source_entity_type,source_entity_id,metadata) values(message_key,'lembrete_manutencao_recorrente',p_payload->>'recipient_phone',p_payload->>'message_text',(p_payload->>'scheduled_at')::timestamptz,(p_payload->>'next_attempt_at')::timestamptz,(p_payload->>'expires_at')::timestamptz,'aparelho',appliance,p_payload->'metadata') on conflict(idempotency_key) do nothing; return 'pendente'; end; $function$;

CREATE OR REPLACE FUNCTION public.set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $function$ begin new.updated_at = now(); return new; end $function$;

CREATE OR REPLACE FUNCTION public.validate_whatsapp_reminder(p_message_id uuid, p_attempt_number integer) RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public', 'auth' AS $function$ declare message public.whatsapp_message_queue; latest_date date; valid boolean := true; begin if coalesce(auth.role(),'')<>'service_role' then raise exception 'service role required'; end if; select * into message from public.whatsapp_message_queue where id=p_message_id for update; if not found or message.status<>'processando' or message.attempt_count<>p_attempt_number or message.locked_until is null or message.locked_until<=now() then return false; end if; if message.expires_at is not null and message.expires_at<=now() then update public.whatsapp_message_queue set status='expirado',locked_until=null,message_text='',last_error='Prazo do lembrete encerrado',updated_at=now() where id=message.id; return false; end if; if message.event_type='lembrete_manutencao_recorrente' then valid := exists(select 1 from public.air_conditioners a join public.customers c on c.id=a.cliente_id where a.id::text=message.source_entity_id and coalesce(c.ativo,true)); select max(d) into latest_date from(select ultima_manutencao as d from public.air_conditioners where id::text=message.source_entity_id union all select data from public.service_history where aparelho_id::text=message.source_entity_id union all select coalesce(data_conclusao,data_agendamento) from public.services where aparelho_id::text=message.source_entity_id and status='CONCLUIDO') dates; valid := valid and latest_date is not null and coalesce(message.metadata->>'ultima_manutencao','')=latest_date::text; if valid then with return_dates as(select data as d,substring(observacoes from '\[PROXIMO_RETORNO:([0-9]{4}-[0-9]{2}-[0-9]{2})\]') as due from public.service_history where aparelho_id::text=message.source_entity_id union all select coalesce(data_conclusao,data_agendamento),substring(observacoes from '\[PROXIMO_RETORNO:([0-9]{4}-[0-9]{2}-[0-9]{2})\]') from public.services where aparelho_id::text=message.source_entity_id and status='CONCLUIDO') select not exists(select 1 from return_dates where d=latest_date and due is not null) or exists(select 1 from return_dates where d=latest_date and due=message.metadata->>'proxima_manutencao') into valid; end if; elsif message.event_type in('lembrete_agendamento_vespera','lembrete_agendamento_uma_hora') then valid := exists(select 1 from public.services s join public.customers c on c.id=s.cliente_id where s.id::text=message.source_entity_id and s.status='AGENDADO' and coalesce(c.ativo,true) and s.data_agendamento::text=message.metadata->>'data_agendamento' and left(coalesce(s.hora_agendamento::text,''),5)=left(coalesce(message.metadata->>'hora_agendamento',''),5)); end if; if not coalesce(valid,false) then update public.whatsapp_message_queue set status='cancelado',locked_until=null,message_text='',last_error='Lembrete desatualizado: manutenção, cadastro ou agendamento alterado',updated_at=now() where id=message.id; return false; end if; return true; end; $function$;

CREATE OR REPLACE FUNCTION public.whatsapp_message_queue_counts() RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path TO 'pg_catalog', 'public', 'auth' AS $function$ declare result jsonb; begin if coalesce(auth.role(), '') <> 'service_role' then raise exception 'service role required'; end if; select coalesce(jsonb_object_agg(status, total), '{}'::jsonb) into result from ( select status, count(*)::integer as total from public.whatsapp_message_queue group by status ) counts; return result; end; $function$;


-- ============================================================================
-- 6. ROW LEVEL SECURITY — ENABLE (20 tabelas)
--    relforcerowsecurity=false em todas (padrão do Postgres).
--    RLS DESABILITADO nas 17 tabelas whatsapp.whatsmeow_* (não há ALTER
--    aqui para elas — o padrão é desabilitado).
-- ============================================================================

ALTER TABLE public.air_conditioners ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.appointments ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.budgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.contracts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.pix_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.service_history ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.services ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.technicians ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.whatsapp_delivery_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.whatsapp_message_attempts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.whatsapp_message_queue ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp.api_media ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp.api_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp.api_products ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp.api_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp.app_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp.webhook_events ENABLE ROW LEVEL SECURITY;

-- ============================================================================
-- 7. POLICIES RLS (44, todas em public; todas PERMISSIVE — padrão;
--    todas roles = {authenticated}; "-" na extração = qual/with_check nulo,
--    ou seja, cláusula omitida abaixo)
--
-- Expressão EXISTS-team (extração §4), usada nas policies inovar_equipe_*:
--   (EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND
--     (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text])))))
-- ============================================================================

-- public.air_conditioners (4)
CREATE POLICY ac_delete ON public.air_conditioners FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY ac_insert ON public.air_conditioners FOR INSERT TO authenticated WITH CHECK ((eh_admin() OR (cliente_id = meu_customer_id())));
CREATE POLICY ac_select ON public.air_conditioners FOR SELECT TO authenticated USING ((eh_admin() OR eh_tecnico() OR (cliente_id = meu_customer_id())));
CREATE POLICY ac_update ON public.air_conditioners FOR UPDATE TO authenticated USING ((eh_admin() OR (cliente_id = meu_customer_id())));

-- public.appointments (6)
CREATE POLICY appt_delete ON public.appointments FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY appt_insert ON public.appointments FOR INSERT TO authenticated WITH CHECK (eh_admin());
CREATE POLICY appt_select ON public.appointments FOR SELECT TO authenticated USING ((eh_admin() OR (cliente_id = meu_customer_id()) OR (tecnico_id = meu_technician_id())));
CREATE POLICY appt_update ON public.appointments FOR UPDATE TO authenticated USING (eh_admin());
CREATE POLICY inovar_equipe_le_appointments ON public.appointments FOR SELECT TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));
CREATE POLICY inovar_equipe_operar_appointments ON public.appointments FOR ALL TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text])))))) WITH CHECK ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));

-- public.budgets (6)
CREATE POLICY budgets_delete ON public.budgets FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY budgets_insert ON public.budgets FOR INSERT TO authenticated WITH CHECK (eh_admin());
CREATE POLICY budgets_select ON public.budgets FOR SELECT TO authenticated USING ((eh_admin() OR (cliente_id = meu_customer_id())));
CREATE POLICY budgets_update ON public.budgets FOR UPDATE TO authenticated USING (eh_admin());
CREATE POLICY inovar_equipe_le_budgets ON public.budgets FOR SELECT TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));
CREATE POLICY inovar_equipe_operar_budgets ON public.budgets FOR ALL TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text])))))) WITH CHECK ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));

-- public.contracts: RLS habilitado, ZERO policies (achado reproduzido — Fase 3).
-- public.invoices:  RLS habilitado, ZERO policies (achado reproduzido — Fase 3).

-- public.customers (4)
CREATE POLICY customers_delete ON public.customers FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY customers_insert ON public.customers FOR INSERT TO authenticated WITH CHECK (eh_admin());
CREATE POLICY customers_select ON public.customers FOR SELECT TO authenticated USING (((profile_id = auth.uid()) OR eh_admin() OR eh_tecnico()));
CREATE POLICY customers_update ON public.customers FOR UPDATE TO authenticated USING ((eh_admin() OR (profile_id = auth.uid())));

-- public.pix_keys (4)
CREATE POLICY pix_delete ON public.pix_keys FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY pix_insert ON public.pix_keys FOR INSERT TO authenticated WITH CHECK (eh_admin());
CREATE POLICY pix_select ON public.pix_keys FOR SELECT TO authenticated USING (true);
CREATE POLICY pix_update ON public.pix_keys FOR UPDATE TO authenticated USING (eh_admin());

-- public.profiles (2)
CREATE POLICY profiles_select ON public.profiles FOR SELECT TO authenticated USING (((id = auth.uid()) OR eh_admin() OR eh_tecnico() OR (EXISTS ( SELECT 1 FROM technicians t WHERE (t.profile_id = profiles.id)))));
CREATE POLICY profiles_update ON public.profiles FOR UPDATE TO authenticated USING (((id = auth.uid()) OR eh_admin()));

-- public.service_history (6)
CREATE POLICY hist_delete ON public.service_history FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY hist_insert ON public.service_history FOR INSERT TO authenticated WITH CHECK ((eh_admin() OR (tecnico_id = meu_technician_id())));
CREATE POLICY hist_select ON public.service_history FOR SELECT TO authenticated USING ((eh_admin() OR (cliente_id = meu_customer_id()) OR (tecnico_id = meu_technician_id())));
CREATE POLICY hist_update ON public.service_history FOR UPDATE TO authenticated USING ((eh_admin() OR (tecnico_id = meu_technician_id())));
CREATE POLICY inovar_equipe_le_service_history ON public.service_history FOR SELECT TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));
CREATE POLICY inovar_equipe_operar_service_history ON public.service_history FOR ALL TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text])))))) WITH CHECK ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));

-- public.services (6)
CREATE POLICY inovar_equipe_le_services ON public.services FOR SELECT TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));
CREATE POLICY inovar_equipe_operar_services ON public.services FOR ALL TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text])))))) WITH CHECK ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));
CREATE POLICY services_delete ON public.services FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY services_insert ON public.services FOR INSERT TO authenticated WITH CHECK ((eh_admin() OR (cliente_id = meu_customer_id())));
CREATE POLICY services_select ON public.services FOR SELECT TO authenticated USING ((eh_admin() OR (cliente_id = meu_customer_id()) OR (tecnico_id = meu_technician_id())));
CREATE POLICY services_update ON public.services FOR UPDATE TO authenticated USING ((eh_admin() OR (tecnico_id = meu_technician_id())));

-- public.technicians (4)
CREATE POLICY technicians_delete ON public.technicians FOR DELETE TO authenticated USING (eh_admin());
CREATE POLICY technicians_insert ON public.technicians FOR INSERT TO authenticated WITH CHECK (eh_admin());
CREATE POLICY technicians_select ON public.technicians FOR SELECT TO authenticated USING (true);
CREATE POLICY technicians_update ON public.technicians FOR UPDATE TO authenticated USING (eh_admin());

-- public.whatsapp_message_attempts (1)
CREATE POLICY "team can read WhatsApp attempts" ON public.whatsapp_message_attempts FOR SELECT TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));

-- public.whatsapp_message_queue (1)
CREATE POLICY "team can read WhatsApp queue" ON public.whatsapp_message_queue FOR SELECT TO authenticated USING ((EXISTS ( SELECT 1 FROM profiles p WHERE ((p.id = auth.uid()) AND (p.tipo = ANY (ARRAY['TECNICO'::text, 'ADMIN'::text]))))));

-- Nenhuma policy em nenhuma tabela do schema whatsapp (extração §4).

-- ============================================================================
-- 8. TRIGGERS (10 distintos; 12 linhas em information_schema.triggers —
--    os 2 triggers de whatsapp_message_queue disparam em INSERT e UPDATE)
--    Todos em public; nenhum em whatsapp. As funções referenciadas
--    (set_updated_at, guard_whatsapp_delivery_receipt,
--    keep_appointment_delivery_receipt) têm os corpos incluídos na seção 5
--    (extraídos da produção em 2026-12-08).
-- ============================================================================

CREATE TRIGGER trg_ac_upd BEFORE UPDATE ON public.air_conditioners FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_appt_upd BEFORE UPDATE ON public.appointments FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_budgets_upd BEFORE UPDATE ON public.budgets FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_customers_upd BEFORE UPDATE ON public.customers FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_pix_upd BEFORE UPDATE ON public.pix_keys FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_profiles_upd BEFORE UPDATE ON public.profiles FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_services_upd BEFORE UPDATE ON public.services FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_techs_upd BEFORE UPDATE ON public.technicians FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER whatsapp_appointment_delivery_receipt AFTER INSERT OR UPDATE ON public.whatsapp_message_queue FOR EACH ROW EXECUTE FUNCTION keep_appointment_delivery_receipt();
CREATE TRIGGER whatsapp_delivery_receipt_guard BEFORE INSERT OR UPDATE ON public.whatsapp_message_queue FOR EACH ROW EXECUTE FUNCTION guard_whatsapp_delivery_receipt();

-- Não existe trigger set_updated_at em contracts, invoices,
-- service_history, whatsapp_message_attempts ou whatsapp_delivery_receipts
-- (reproduzido). handle_new_user() não tem trigger em public/whatsapp
-- (provavelmente ligada a auth.users, fora do escopo da extração).

COMMIT;

-- ============================================================================
-- Fim do baseline 20261208_baseline_schema_rls.sql
-- Contagens versionadas: 37 tabelas / 297 colunas / 36 PKs / 34 FKs /
-- 36 constraints CHECK+UNIQUE / 19 CREATE INDEX explícitos (+ 45 índices
-- de constraint automáticos) / RLS em 20 tabelas / 44 policies /
-- 10 triggers / 17 funções (corpos extraídos via pg_get_functiondef 2026-12-08).
-- ============================================================================
