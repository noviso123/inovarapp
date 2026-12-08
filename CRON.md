# Cron — agendamento dos lembretes (fonte única da verdade)

> P1-5 (2026-12-08): antes desta correção existiam três versões
> contraditórias no repositório — o ESCOPO.md dizia "cron diário 09h", o
> `api/cron/alertas.js` (morto) dizia "o cron roda de hora em hora" e o
> handler Go comentava que "o Supabase acorda o worker a cada minuto" — e
> nenhuma delas citava onde o agendador estava configurado. Este arquivo é
> a única verdade documentada; os outros lugares apenas apontam para cá.

## ALERTA_MESES — valor único (P1-6, 2026-12-08)

**Default único: 3 meses.** Havia dois defaults divergentes no repositório:
o handler JS morto (`api/cron/alertas.js`, removido no P1-6) usava 6, e o
handler Go em produção usa 3 (`core/ui/webapp/main.go:450` e
`cmd/cron/main.go:37`, ambos `ALERTA_MESES` com fallback 3). A decisão é
manter o valor do Go, que é o comportamento que já está em produção
(lembrete quando a última limpeza/manutenção concluída tem 3+ meses), e
remover o 6 junto com o arquivo JS — não houve mudança de comportamento
em produção. Para alterar, defina a variável `ALERTA_MESES` no ambiente
(Vercel/Supabase Vault); o default 3 só vale quando a variável não existe.

## Endpoints (handler Go: `core/adapter/alertcron/handler.go`)

Todos exigem `Authorization: Bearer <CRON_SECRET>`. Sem `CRON_SECRET`
configurado o handler responde 500 (falha fechada); sem o token ou com
token errado, 401. Aceitam GET e POST. Registrados em
`core/ui/webapp/main.go` e alcançados na Vercel pelo rewrite
`/api/:path*` → `api/go.go`.

| Endpoint | O que faz | Frequência que PRECISA |
|---|---|---|
| `GET/POST /api/cron/alertas` | Lembretes do ciclo de manutenção preventiva (e-mail direto; WhatsApp via fila) + lembretes de véspera dos atendimentos de amanhã. Idempotente: logs de entrega evitam reenvio no intervalo configurado (padrão 7 dias). Só envia entre 09h e 20h (horário de Brasília). | 1× por dia, de manhã (09h BRT). Rodar mais vezes é inofensivo por causa da idempotência. |
| `GET/POST /api/cron/agenda-uma-hora` | Aviso de ~1h antes do atendimento (janela de 45–75 min antes da hora agendada): WhatsApp via fila + push. Idempotente por chave de serviço/data/hora. | A cada 15 min, durante o dia. Com 1× por dia o aviso chegaria atrasado ou nem chegaria. |
| `GET/POST /api/cron/whatsapp-fila` | Drena a fila `whatsapp_message_queue`: **1 mensagem por invocação** (limite proposital, para caber no prazo de 60 s da função serverless mesmo com provedor ou PDF lentos). | A cada minuto. A 1/min a vazão é de 60/h, suficiente para o volume de lembretes do app. |

## Agendadores

### 1. pg_cron no Supabase (agendador principal — cobre tudo)

Definido nas migrations do repositório (ou seja, versionado, não é
configuração solta no painel):

- `supabase/migrations/20261007130000_persistent_whatsapp_message_queue.sql`
  (substitui a `20261007001625_schedule_whatsapp_automations.sql`):

  | Job pg_cron | Agenda | Alvo |
  |---|---|---|
  | `inovar-whatsapp-alertas` | `*/15 * * * *` (a cada 15 min) | `POST https://inovarapp.vercel.app/api/cron/alertas` |
  | `inovar-whatsapp-agenda-1h` | `7,22,37,52 * * * *` (a cada 15 min, deslocado) | `POST https://inovarapp.vercel.app/api/cron/agenda-uma-hora` |
  | `inovar-whatsapp-fila` | `* * * * *` (a cada minuto) | `POST https://inovarapp.vercel.app/api/cron/whatsapp-fila` |

  Os jobs usam `net.http_post` com o segredo lido do Vault do Supabase
  (`inovar_vercel_cron_secret`, que precisa ter o **mesmo valor** do
  `CRON_SECRET` do Vercel). A migration aborta se o segredo do Vault não
  existir.

- `supabase/migrations/20261007160000_whatsapp_queue_sent_retention.sql`:
  job `inovar-whatsapp-fila-limpeza`, diário às `03:17` (UTC do banco),
  apaga mensagens com status `enviado` há mais de 3 dias.

### 2. Cron diário da Vercel (fallback — só o essencial cabe no Hobby)

`vercel.json` (campo `crons`):

```json
{ "path": "/api/cron/alertas", "schedule": "0 12 * * *" }
```

- `0 12 * * *` é **12:00 UTC = 09:00 em Brasília (UTC−3, sem horário de
  verão)**. O horário importa: o handler só envia entre 09h e 20h BRT,
  então um agendamento em 09:00 UTC (06:00 BRT) faria a execução pular
  todos os lembretes como "fora do horário de envio".
- A Vercel envia `Authorization: Bearer <CRON_SECRET>` automaticamente
  em cada invocação de cron (o `CRON_SECRET` precisa existir como
  variável de ambiente do projeto — já existe em produção).
- O plano Hobby da Vercel só permite **1 cron por dia** (ver
  `VALIDACAO-2026-09-13.md`); por isso só o `/api/cron/alertas` está
  aqui. Os outros dois jobs **não cabem** no cron da Vercel no Hobby.

### Fuso horário — fonte única (P2-10)

Todo cálculo de horário de Brasília passa por `domain.SaoPauloLocation()`
(`core/domain/brasilia.go`): janela de envio 09h–20h, "1 hora antes"
(45–75 min), "hoje" do dashboard/calendário, conversão BRT→UTC do ICS e
expirações. O fallback é UTC−3 fixo (sem DST no Brasil desde 2019), o
que mantém cliente WASM e servidor na mesma data civil mesmo sem
tzdata no navegador. A suspeita de divergência entre o cron JS
(`api/cron/alertas.js`, removido no P1-6) e o handler Go foi descartada:
não existe mais nenhum cron JS no repositório — o Go é o único vivo e
usa BRT nos dois lados da comparação.

### 3. Worker persistente `cmd/cron` (não hospedado)

`cmd/cron/main.go` + `alertcron.RunScheduled` rodam o job diário às
09:00 e o job horário em processo próprio (sem depender de agendador
externo). **Não há evidência de que este worker esteja hospedado em
lugar nenhum** — é uma alternativa de implantação, não o agendador
atual. Se um dia for hospedado, ele cobre diário + 1h, mas continua sem
cobrir a fila por minuto (o worker não drena a fila).

## O que acontece sem agendador

- Sem ninguém chamar `/api/cron/alertas`: nenhum lembrete de manutenção
  nem de véspera é gerado — e nada no repo alertaria.
- Sem ninguém chamar `/api/cron/agenda-uma-hora`: nenhum aviso de 1h.
- Sem ninguém chamar `/api/cron/whatsapp-fila`: as mensagens enfileiradas
  (inclusive as que o próprio `/api/cron/alertas` enfileira) **nunca são
  enviadas** — ficam `pendente` até expirar.

## Fallback implementado no código (P1-5)

Como o cron diário da Vercel é o único agendador garantido pelo
repositório, a execução diária (`runDaily`) drena um lote limitado da
fila no fim da própria execução (`Handler.drainWhatsAppQueue`, padrão
10 mensagens, teto 100, configurável por `Handler.QueueDrainBatch`).
Com isso, os lembretes que a execução das 09h enfileira saem no mesmo
dia mesmo que o pg_cron por minuto não exista. A falha da drenagem
**nunca reprova a execução diária**: os lembretes já estão enfileirados
com durabilidade e outra invocação pode drená-los; o erro aparece no
campo `filaWhatsApp` da resposta, em vez de virar um 500.

Limite do fallback: ele só roda 1× por dia. Mensagens enfileiradas
durante o dia (ex.: confirmações, avisos de 1h) continuam dependendo do
pg_cron por minuto para sair no horário. Sem pg_cron, o aviso de 1h
antes **não funciona** (não cabe no cron diário do Hobby) e a fila só é
drenada 1× por dia.

## pg_cron — CONFIRMADO em produção (2026-12-08)

Verificado na extração do Supabase de 2026-12-08 (sessão 12:09–13:01 -03,
somente SELECTs no SQL Editor; registro em
`~/workspace/inovarapp/EXTRACAO-SUPABASE-2026-12-08.md`):

| Job pg_cron | Agenda | Ativo |
|---|---|---|
| `inovar-whatsapp-alertas` | `*/15 * * * *` | sim |
| `inovar-whatsapp-agenda-1h` | `7,22,37,52 * * * *` | sim |
| `inovar-whatsapp-fila` | `* * * * *` | sim |
| `inovar-whatsapp-fila-limpeza` | `17 3 * * *` | sim |

Segredo do Vault `inovar_vercel_cron_secret`: **existe** (só o nome foi consultado;
o valor nunca foi recuperado nem registrado — ele precisa ser igual ao
`CRON_SECRET` da Vercel, senão os crons do pg_cron retornam 401; ver
`INTEGRACOES.md` §4).

Com os 4 jobs ativos, o agendamento principal está ativo; o cron diário da
Vercel fica só como rede de segurança (a execução é idempotente, não há
duplicação de lembretes).

Consulta de re-verificação (SQL Editor do projeto, a qualquer momento):

```sql
select jobname, schedule, active from cron.job
where jobname like 'inovar-%' order by jobname;
select name from vault.decrypted_secrets
where name = 'inovar_vercel_cron_secret';
```

- Se os jobs **não** aparecerem numa re-verificação futura: aplicar as migrations
  `20261007130000_persistent_whatsapp_message_queue.sql` (que recria os
  3 jobs) e `20261007160000_whatsapp_queue_sent_retention.sql` no projeto
  de produção — antes, criar o segredo `inovar_vercel_cron_secret` no
  Vault com o mesmo valor do `CRON_SECRET` do Vercel, senão a migration
  aborta com erro. Depois, rodar a consulta acima de novo para confirmar.
- Alternativas se o pg_cron não puder ser usado: upgrade do plano
  Vercel (Pro permite crons por minuto/hora), serviço externo de
  agendamento chamando os 3 endpoints com o `Bearer CRON_SECRET`, ou
  hospedar o worker `cmd/cron` (cobre diário + 1h; a fila continuaria
  precisando de um chamador por minuto).

## Verificação pós-deploy (coordenador)

1. Após o deploy, no painel da Vercel (projeto `inovarapp` → Cron Jobs /
   Schedules): confirmar que o job `/api/cron/alertas` — `0 12 * * *`
   aparece listado. Se não aparecer, o `vercel.json` não foi aplicado.
2. Nos logs de runtime da Vercel, após as 09h BRT, confirmar uma
   invocação `GET /api/cron/alertas` com 200 e o campo `filaWhatsApp`
   na resposta.
3. pg_cron: já confirmado em produção em 2026-12-08 (4 jobs ativos — ver
   seção acima). Re-verificar com a consulta acima só se houver suspeita
   de mudança no Supabase.
