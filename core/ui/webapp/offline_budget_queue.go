package webapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"inovarapp/core/domain"
)

func enqueueOfflineTeamBudget(userID string, role domain.Role, budget domain.BudgetEstimate) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil {
		return err
	}
	if snapshot.Role != role || uuid.Validate(budget.ID) != nil || uuid.Validate(budget.ClientID) != nil || len(budget.Items) == 0 {
		return errors.New("offline budget identifiers or contents are invalid")
	}
	for _, pending := range snapshot.PendingBudgets {
		if pending.ID == budget.ID {
			return nil
		}
	}
	now := time.Now().UTC()
	pruned, queuedAt, attempts, dropped := pruneOfflineBudgets(snapshot.PendingBudgets, snapshot.PendingBudgetQueuedAt, snapshot.PendingBudgetAttempts, now, offlineQueueMaxItems-1)
	snapshot.PendingBudgets, snapshot.PendingBudgetQueuedAt, snapshot.PendingBudgetAttempts = pruned, queuedAt, attempts
	snapshot.DroppedOfflineItems += dropped
	if snapshot.PendingBudgetQueuedAt == nil {
		snapshot.PendingBudgetQueuedAt = map[string]string{}
	}
	snapshot.PendingBudgetQueuedAt[budget.ID] = now.Format(time.RFC3339Nano)
	snapshot.PendingBudgets = append(snapshot.PendingBudgets, budget)
	snapshot.TeamBudgets = mergePendingOfflineBudgets(snapshot.TeamBudgets, snapshot.PendingBudgets)
	snapshot.SavedAt = now.Format(time.RFC3339Nano)
	return saveOfflineSnapshot(snapshot)
}

func enqueueTeamBudgetOffline(userID string, role domain.Role, budget domain.BudgetEstimate, customer map[string]any) error {
	if customer != nil {
		if err := enqueueOfflineTeamCustomer(userID, role, customer, nil); err != nil {
			return err
		}
	}
	return enqueueOfflineTeamBudget(userID, role, budget)
}

func syncOfflineTeamBudgets(ctx context.Context, baseURL, token, userID string, role domain.Role) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil || snapshot.Role != role || len(snapshot.PendingBudgets) == 0 {
		return nil
	}
	return replayOfflineTeamBudgets(ctx, baseURL, token, &snapshot, getTeamBudgets, sendTeamJSONResult, saveOfflineSnapshot)
}

// replayOfflineTeamBudgets repete os orçamentos pendentes em ordem (FIFO).
// Cada POST é precedido da checagem no servidor (idempotência por UUID
// estável). Erro de rede aborta a passada sem contar tentativa; recusa do
// servidor conta tentativa e, no limite, vai para dead-letter e a fila
// continua com o próximo item. Itens vencidos ou além do limite são
// descartados no início (ver offline_queue_policy.go).
func replayOfflineTeamBudgets(ctx context.Context, baseURL, token string, snapshot *offlineAccountSnapshot, fetchBudgets offlineBudgetFetcher, send offlineMutationSender, save func(offlineAccountSnapshot) error) error {
	now := time.Now().UTC()
	pruned, queuedAt, attempts, dropped := pruneOfflineBudgets(snapshot.PendingBudgets, snapshot.PendingBudgetQueuedAt, snapshot.PendingBudgetAttempts, now, offlineQueueMaxItems)
	snapshot.PendingBudgets, snapshot.PendingBudgetQueuedAt, snapshot.PendingBudgetAttempts = pruned, queuedAt, attempts
	if dropped > 0 {
		snapshot.DroppedOfflineItems += dropped
		snapshot.SavedAt = now.Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	for len(snapshot.PendingBudgets) > 0 {
		pending := snapshot.PendingBudgets[0]
		remote, err := fetchBudgets(ctx, baseURL+"/api/orcamentos", token)
		if err != nil {
			return err
		}
		if !hasTeamBudgetID(remote, pending.ID) {
			if _, err = send(ctx, baseURL+"/api/orcamentos", token, http.MethodPost, pending); err != nil {
				deadLetter, saveErr := failOfflineBudgetReplay(snapshot, pending, err, save)
				if saveErr != nil {
					return saveErr
				}
				if deadLetter {
					continue
				}
				return err
			}
		}
		snapshot.PendingBudgets = snapshot.PendingBudgets[1:]
		delete(snapshot.PendingBudgetQueuedAt, pending.ID)
		delete(snapshot.PendingBudgetAttempts, pending.ID)
		snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err = save(*snapshot); err != nil {
			return err
		}
	}
	return nil
}

// failOfflineBudgetReplay aplica a política de falha repetida a um orçamento
// pendente: conta a tentativa (exceto erro de rede) e, no limite, move o
// item para dead-letter e o tira da fila ativa. Devolve (deadLetter,
// erro de gravação).
func failOfflineBudgetReplay(snapshot *offlineAccountSnapshot, pending domain.BudgetEstimate, err error, save func(offlineAccountSnapshot) error) (bool, error) {
	attempts := snapshot.PendingBudgetAttempts[pending.ID]
	var lastError string
	deadLetter, _ := applyOfflineReplayFailure(err, &attempts, &lastError)
	if !isOfflineNetworkError(err) {
		if snapshot.PendingBudgetAttempts == nil {
			snapshot.PendingBudgetAttempts = map[string]int{}
		}
		snapshot.PendingBudgetAttempts[pending.ID] = attempts
	}
	if deadLetter {
		snapshot.FailedBudgets = append(snapshot.FailedBudgets, pending)
		if snapshot.FailedBudgetErrors == nil {
			snapshot.FailedBudgetErrors = map[string]string{}
		}
		snapshot.FailedBudgetErrors[pending.ID] = lastError
		snapshot.PendingBudgets = snapshot.PendingBudgets[1:]
		delete(snapshot.PendingBudgetQueuedAt, pending.ID)
		delete(snapshot.PendingBudgetAttempts, pending.ID)
	}
	snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return deadLetter, save(*snapshot)
}

func hasTeamBudgetID(budgets []domain.BudgetEstimate, id string) bool {
	for _, budget := range budgets {
		if budget.ID == id {
			return true
		}
	}
	return false
}

func mergePendingOfflineBudgets(remote, pending []domain.BudgetEstimate) []domain.BudgetEstimate {
	merged := append([]domain.BudgetEstimate(nil), remote...)
	for _, budget := range pending {
		if !hasTeamBudgetID(merged, budget.ID) {
			merged = append(merged, budget)
		}
	}
	return merged
}
