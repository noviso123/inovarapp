-- Fase 3 W-17 — duração do agendamento em minutos.
--
-- CONSUMIDOR: core/domain/calendar.go define
-- DefaultAppointmentDuration = 2h e o conflito/ICS/convite usam essa
-- duração padrão até a coluna existir; com a coluna, cada agendamento
-- pode ter a própria duração. O DEFAULT 120 preserva o comportamento
-- atual para todas as linhas existentes e para inserts sem a coluna.
--
-- APLICAÇÃO: Dashboard/SQL Editor ou `supabase db push` (ver README.md).
-- Idempotente: reaplicar não recria a coluna.

alter table public.appointments
  add column if not exists duracao_minutos integer not null default 120;

do $$
begin
  if not exists (
    select 1 from pg_constraint
    where conname = 'appointments_duracao_minutos_positive'
  ) then
    alter table public.appointments
      add constraint appointments_duracao_minutos_positive
      check (duracao_minutos > 0);
  end if;
end
$$;
