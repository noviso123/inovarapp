package webapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"inovarapp/core/domain"
)

func enqueueOfflineTeamCustomer(userID string, role domain.Role, customer, appliance map[string]any) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil {
		return err
	}
	if snapshot.Role != role {
		return errors.New("offline snapshot role does not match")
	}
	customerID, _ := customer["id"].(string)
	applianceID, _ := appliance["id"].(string)
	if uuid.Validate(customerID) != nil || (applianceID != "" && (uuid.Validate(applianceID) != nil || portalText(appliance["cliente_id"]) != customerID)) {
		return errors.New("offline customer identifiers are missing")
	}
	for _, pending := range snapshot.PendingCustomers {
		if pending.CustomerID == customerID {
			return nil
		}
	}
	now := time.Now().UTC()
	pruned, dropped := pruneOfflineCustomers(snapshot.PendingCustomers, now, offlineQueueMaxItems-1)
	snapshot.PendingCustomers = pruned
	snapshot.DroppedOfflineItems += dropped
	snapshot.PendingCustomers = append(snapshot.PendingCustomers, offlineTeamCustomer{CustomerID: customerID, ApplianceID: applianceID, Customer: customer, Appliance: appliance, QueuedAt: now.Format(time.RFC3339Nano)})
	snapshot.TeamCustomers = append(snapshot.TeamCustomers, stripOfflineIdentityFields([]map[string]any{customer})[0])
	snapshot.SavedAt = now.Format(time.RFC3339Nano)
	return saveOfflineSnapshot(snapshot)
}

// syncOfflineTeamCustomers replays creates with stable UUIDs. Before retrying a
// POST it checks the account-scoped list, so a lost response cannot duplicate a
// customer or appliance that Supabase already committed.
func syncOfflineTeamCustomers(ctx context.Context, baseURL, token, userID string, role domain.Role) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil || snapshot.Role != role || len(snapshot.PendingCustomers) == 0 {
		return nil
	}
	return replayOfflineTeamCustomers(ctx, baseURL, token, &snapshot, getTeamRows, sendTeamJSONResult, saveOfflineSnapshot)
}

// replayOfflineTeamCustomers repete os clientes pendentes em ordem (FIFO).
// Cada POST é precedido da checagem no servidor (idempotência por UUID
// estável). Erro de rede aborta a passada sem contar tentativa; recusa do
// servidor conta tentativa e, no limite, vai para dead-letter e a fila
// continua com o próximo item. Itens vencidos ou além do limite são
// descartados no início (ver offline_queue_policy.go).
func replayOfflineTeamCustomers(ctx context.Context, baseURL, token string, snapshot *offlineAccountSnapshot, fetchRows offlineRowFetcher, send offlineMutationSender, save func(offlineAccountSnapshot) error) error {
	now := time.Now().UTC()
	pruned, dropped := pruneOfflineCustomers(snapshot.PendingCustomers, now, offlineQueueMaxItems)
	snapshot.PendingCustomers = pruned
	if dropped > 0 {
		snapshot.DroppedOfflineItems += dropped
		snapshot.SavedAt = now.Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	for len(snapshot.PendingCustomers) > 0 {
		pending := snapshot.PendingCustomers[0]
		customers, err := fetchRows(ctx, baseURL+"/api/clientes", token)
		if err != nil {
			return err
		}
		customer := findOfflineCustomer(customers, pending.CustomerID)
		if customer == nil {
			customerPayload := cloneAnyMap(pending.Customer)
			delete(customerPayload, "appliances")
			delete(customerPayload, "created_at")
			if _, err = send(ctx, baseURL+"/api/clientes", token, http.MethodPost, customerPayload); err != nil {
				deadLetter, saveErr := failOfflineCustomerReplay(snapshot, &pending, err, save)
				if saveErr != nil {
					return saveErr
				}
				if deadLetter {
					continue
				}
				return err
			}
			customer = map[string]any{"id": pending.CustomerID}
		}
		if pending.ApplianceID != "" && pending.Appliance != nil && !offlineCustomerHasAppliance(customer, pending.ApplianceID) {
			appliance := cloneAnyMap(pending.Appliance)
			appliance["cliente_id"] = pending.CustomerID
			if _, err = send(ctx, baseURL+"/api/aparelhos", token, http.MethodPost, appliance); err != nil {
				deadLetter, saveErr := failOfflineCustomerReplay(snapshot, &pending, err, save)
				if saveErr != nil {
					return saveErr
				}
				if deadLetter {
					continue
				}
				return err
			}
		}
		snapshot.PendingCustomers = snapshot.PendingCustomers[1:]
		snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	return nil
}

// failOfflineCustomerReplay aplica a política de falha repetida a um cliente
// pendente: conta a tentativa (exceto erro de rede) e, no limite, move o
// item para dead-letter e o tira da fila ativa. Devolve (deadLetter,
// erro de gravação).
func failOfflineCustomerReplay(snapshot *offlineAccountSnapshot, pending *offlineTeamCustomer, err error, save func(offlineAccountSnapshot) error) (bool, error) {
	deadLetter, _ := applyOfflineReplayFailure(err, &pending.Attempts, &pending.LastError)
	snapshot.PendingCustomers[0] = *pending
	if deadLetter {
		snapshot.FailedCustomers = append(snapshot.FailedCustomers, *pending)
		snapshot.PendingCustomers = snapshot.PendingCustomers[1:]
	}
	snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return deadLetter, save(*snapshot)
}

func findOfflineCustomer(customers []map[string]any, id string) map[string]any {
	for _, customer := range customers {
		if portalText(customer["id"]) == id {
			return customer
		}
	}
	return nil
}

func offlineCustomerHasAppliance(customer map[string]any, applianceID string) bool {
	rows, _ := customer["appliances"].([]any)
	for _, raw := range rows {
		if appliance, ok := raw.(map[string]any); ok && portalText(appliance["id"]) == applianceID {
			return true
		}
	}
	return false
}

func cloneAnyMap(source map[string]any) map[string]any {
	copy := make(map[string]any, len(source)+1)
	for key, value := range source {
		copy[key] = value
	}
	return copy
}

func newOfflineTeamCustomerIDs() (string, string) {
	return uuid.NewString(), uuid.NewString()
}
