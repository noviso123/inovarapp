// Política das filas offline (P2-6).
//
// As filas offline guardam trabalho feito sem conexão e o repetem quando a
// conexão volta. Antes desta política elas tinham três lacunas:
//
//  1. Sem resolução de conflito: um PATCH/DELETE enfileirado era repetido
//     cegamente. O servidor aplica PATCH incondicional (PostgREST, sem
//     verificação de updated_at/If-Match), então uma edição offline
//     sobrescrevia silenciosamente uma edição mais recente feita por
//     outra pessoa ou outro dispositivo.
//  2. Sem limite: nenhuma fila tinha tamanho máximo nem idade máxima; o
//     snapshot em IndexedDB podia crescer sem bound.
//  3. Sem saída para falha repetida: o replay abortava no primeiro erro e
//     o item ficava para sempre na cabeça da fila, bloqueando todos os
//     itens atrás dele, com apenas uma mensagem genérica ao usuário.
//
// Política adotada (sem mudança de contrato com o servidor; tudo é decidido
// no cliente a partir dos dados que ele já busca):
//
//   - Conflito (fila genérica de mutações PATCH/DELETE): no enqueue é
//     registrada a Base — os valores dos campos alterados como o usuário os
//     viu (linha do snapshot local antes de aplicar a mutação; para DELETE,
//     a linha inteira, só campos escalares). No replay, antes de enviar, o
//     cliente busca a linha atual no servidor e compara: se algum campo da
//     Base divergir, o servidor mudou depois que o usuário viu o registro —
//     a mutação NÃO é enviada e vai para ConflictingMutations, preservada
//     para revisão, e a fila continua com o próximo item. Se o registro não
//     existe mais no servidor, um PATCH é conflito (registro excluído) e um
//     DELETE é dado como já aplicado. Quando não há Base (registro
//     desconhecido no enqueue, p.ex. mutação enfileirada antes desta
//     política), a checagem é ignorada e vale o comportamento antigo.
//   - Creates (clientes, serviços, orçamentos) já eram idempotentes: o
//     replay confere o servidor antes do POST e reusa o UUID estável, então
//     uma resposta perdida não duplica nada. Não há conflito de edição neles
//     (o registro ainda não existia no servidor quando foi criado).
//   - Configurações é merge last-write-wins por chave, por desenho (só o
//     técnico edita o próprio perfil); o limite de idade abaixo limita a
//     janela em que um valor velho pode sobrescrever o servidor.
//   - Limite: no máximo offlineQueueMaxItems itens por fila e idade máxima
//     offlineQueueMaxAge. No enqueue e no início do replay, os itens mais
//     antigos além do limite e os vencidos são descartados; a quantidade
//     descartada fica em DroppedOfflineItems no snapshot e é avisada ao
//     usuário. Itens sem data de enfileiramento (gravados antes desta
//     política) nunca são descartados por idade — não se apaga dado que não
//     se consegue datar.
//   - Falha repetida: erro de rede é transitório — aborta a passada sem
//     contar tentativa. Erro do servidor (recusa, validação, 4xx/5xx) conta
//     uma tentativa; com offlineMutationMaxAttempts recusas, o item vai para
//     a lista de falhados (dead-letter) e a fila continua com o próximo
//     item, em vez de bloqueá-la para sempre. Nada é apagado sem registro:
//     conflitos e falhados ficam persistidos no snapshot até uma revisão
//     futura (UI de revisão fora do escopo deste item).
package webapp

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"

	"inovarapp/core/domain"
)

// offlineQueueMaxItems é o número máximo de itens guardados em cada fila
// offline (mutações, clientes, serviços, orçamentos). Acima disso, os mais
// antigos são descartados no enqueue e no início do replay.
const offlineQueueMaxItems = 100

// offlineQueueMaxAge é a idade máxima de um item enfileirado. Um item mais
// velho que isso não é mais repetido: a edição provavelmente já não reflete
// a realidade do servidor.
const offlineQueueMaxAge = 7 * 24 * time.Hour

// offlineMutationMaxAttempts é o número de recusas do servidor (erros
// não-transitórios) após o qual um item vai para dead-letter em vez de
// bloquear a fila para sempre.
const offlineMutationMaxAttempts = 5

// offlineQueuedTime interpreta a data de enfileiramento gravada nas filas.
// Devolve false quando a data está ausente ou inválida.
func offlineQueuedTime(value string) (time.Time, bool) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, false
	}
	queued, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, false
	}
	return queued, true
}

// offlineQueueExpired diz se um item enfileirado em queued já passou da
// idade máxima em now. Itens sem data válida nunca expiram.
func offlineQueueExpired(queued string, now time.Time) bool {
	at, ok := offlineQueuedTime(queued)
	return ok && now.Sub(at) > offlineQueueMaxAge
}

// offlineJSONEqual compara dois valores vindos de JSON (linhas do servidor e
// valores de base) pela sua forma serializada. Assim 250 e 250.0 são iguais,
// "250" é diferente, e ausente equivale a nulo.
func offlineJSONEqual(a, b any) bool {
	encodedA, errA := json.Marshal(a)
	encodedB, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	return bytes.Equal(encodedA, encodedB)
}

// pruneOfflineQueueItems remove os itens vencidos e, se ainda houver mais
// que keep, os mais antigos (a fila é FIFO: os mais antigos estão no
// início). Devolve a fila podada e quantos itens foram descartados. A
// função de idade recebe a data de enfileiramento de cada item; itens sem
// data nunca são descartados por idade.
func pruneOfflineQueueItems[T any](items []T, queuedAt func(T) string, now time.Time, keep int) ([]T, int) {
	dropped := 0
	kept := items[:0]
	for _, item := range items {
		if offlineQueueExpired(queuedAt(item), now) {
			dropped++
			continue
		}
		kept = append(kept, item)
	}
	for len(kept) > keep {
		kept = kept[1:]
		dropped++
	}
	return kept, dropped
}

// pruneOfflineMutations poda a fila genérica de mutações.
func pruneOfflineMutations(items []offlineTeamMutation, now time.Time, keep int) ([]offlineTeamMutation, int) {
	return pruneOfflineQueueItems(items, func(item offlineTeamMutation) string { return item.Queued }, now, keep)
}

// pruneOfflineCustomers poda a fila de clientes pendentes.
func pruneOfflineCustomers(items []offlineTeamCustomer, now time.Time, keep int) ([]offlineTeamCustomer, int) {
	return pruneOfflineQueueItems(items, func(item offlineTeamCustomer) string { return item.QueuedAt }, now, keep)
}

// pruneOfflineServices poda a fila de serviços pendentes.
func pruneOfflineServices(items []offlineTeamService, now time.Time, keep int) ([]offlineTeamService, int) {
	return pruneOfflineQueueItems(items, func(item offlineTeamService) string { return item.QueuedAt }, now, keep)
}

// pruneOfflineBudgets poda a fila de orçamentos pendentes e limpa os
// registros auxiliares (data de enfileiramento e tentativas) dos itens
// descartados.
func pruneOfflineBudgets(items []domain.BudgetEstimate, queuedAt map[string]string, attempts map[string]int, now time.Time, keep int) ([]domain.BudgetEstimate, map[string]string, map[string]int, int) {
	pruned, dropped := pruneOfflineQueueItems(items, func(item domain.BudgetEstimate) string { return queuedAt[item.ID] }, now, keep)
	if dropped > 0 {
		alive := make(map[string]bool, len(pruned))
		for _, item := range pruned {
			alive[item.ID] = true
		}
		for id := range queuedAt {
			if !alive[id] {
				delete(queuedAt, id)
			}
		}
		for id := range attempts {
			if !alive[id] {
				delete(attempts, id)
			}
		}
	}
	return pruned, queuedAt, attempts, dropped
}

// pruneOfflineSettings descarta as configurações pendentes quando a idade
// máxima passou. Devolve as configurações restantes, a data restante e
// quantas chaves foram descartadas.
func pruneOfflineSettings(settings map[string]json.RawMessage, queuedAt string, now time.Time) (map[string]json.RawMessage, string, int) {
	if len(settings) == 0 || !offlineQueueExpired(queuedAt, now) {
		return settings, queuedAt, 0
	}
	return nil, "", len(settings)
}

// applyOfflineReplayFailure registra uma falha de envio no replay de um
// item e diz o que o chamador deve fazer: (deadLetter=true) mover o item
// para dead-letter e continuar com o próximo; (abortErr != nil) salvar o
// estado e abortar a passada com abortErr. Erro de rede é transitório:
// nunca conta tentativa e nunca vai para dead-letter.
func applyOfflineReplayFailure(err error, attempts *int, lastError *string) (deadLetter bool, abortErr error) {
	if isOfflineNetworkError(err) {
		return false, err
	}
	deadLetter, abortPass := offlineReplayFailure(err, *attempts)
	*attempts++
	*lastError = err.Error()
	if deadLetter {
		return true, nil
	}
	if abortPass {
		return false, err
	}
	return false, nil
}

// offlineReplayFailure decide o que fazer quando o replay de um item falha.
// Devolve (deadLetter, abortPass): deadLetter move o item para a lista de
// falhados e a fila continua; abortPass interrompe a passada e o item fica
// na fila para a próxima tentativa. Erro de rede é transitório e nunca conta
// tentativa; erro do servidor conta uma e, ao atingir o limite, o item é
// descartado da fila ativa (mas preservado na lista de falhados).
func offlineReplayFailure(err error, attempts int) (deadLetter, abortPass bool) {
	if err == nil {
		return false, false
	}
	if isOfflineNetworkError(err) {
		return false, true
	}
	if attempts+1 >= offlineMutationMaxAttempts {
		return true, false
	}
	return false, true
}

// offlineQueueAttention conta os itens que exigem atenção do usuário:
// conflitos com o servidor, itens recusados repetidas vezes e itens
// descartados por limite/idade.
func offlineQueueAttention(snapshot offlineAccountSnapshot) (conflicts, failed, dropped int) {
	conflicts = len(snapshot.ConflictingMutations)
	failed = len(snapshot.FailedMutations) + len(snapshot.FailedCustomers) + len(snapshot.FailedServices) + len(snapshot.FailedBudgets)
	if len(snapshot.FailedSettings) > 0 {
		failed++
	}
	return conflicts, failed, snapshot.DroppedOfflineItems
}

// offlineQueueAttentionFor carrega o snapshot e conta os itens que exigem
// atenção do usuário. Sem snapshot, não há nada a avisar.
func offlineQueueAttentionFor(userID string) (conflicts, failed, dropped int) {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil {
		return 0, 0, 0
	}
	return offlineQueueAttention(snapshot)
}

// offlineQueueAttentionMessage monta o aviso exibido ao usuário quando há
// conflitos, falhas ou descartes nas filas offline. Os itens em conflito e
// os falhados continuam guardados no dispositivo para revisão; os
// descartados por limite/idade não podem ser recuperados.
func offlineQueueAttentionMessage(conflicts, failed, dropped int) string {
	parts := make([]string, 0, 3)
	if conflicts > 0 {
		parts = append(parts, pluralOfflineItems(conflicts, "alteração offline entrou em conflito com dados mais recentes do servidor e não foi aplicada", "alterações offline entraram em conflito com dados mais recentes do servidor e não foram aplicadas")+". Revise os registros antes de refazê-las.")
	}
	if failed > 0 {
		parts = append(parts, pluralOfflineItems(failed, "alteração offline foi recusada pelo servidor repetidas vezes e não será mais tentada", "alterações offline foram recusadas pelo servidor repetidas vezes e não serão mais tentadas")+".")
	}
	if dropped > 0 {
		parts = append(parts, pluralOfflineItems(dropped, "item offline antigo foi descartado pelo limite da fila", "itens offline antigos foram descartados pelo limite da fila")+".")
	}
	return strings.Join(parts, " ")
}

func pluralOfflineItems(count int, singular, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(count) + " " + plural
}
