package webapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"inovarapp/core/domain"
)

func enqueueOfflineTeamService(userID string, role domain.Role, serviceID string, service, appointment map[string]any) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil {
		return err
	}
	if snapshot.Role != role || uuid.Validate(serviceID) != nil || portalText(service["id"]) != serviceID {
		return errors.New("offline service identifiers are invalid")
	}
	if appointment != nil && portalText(appointment["service_id"]) != serviceID {
		return errors.New("offline appointment does not match service")
	}
	for _, pending := range snapshot.PendingServices {
		if pending.ServiceID == serviceID {
			return nil
		}
	}
	now := time.Now().UTC()
	pruned, dropped := pruneOfflineServices(snapshot.PendingServices, now, offlineQueueMaxItems-1)
	snapshot.PendingServices = pruned
	snapshot.DroppedOfflineItems += dropped
	snapshot.PendingServices = append(snapshot.PendingServices, offlineTeamService{ServiceID: serviceID, Service: service, Appointment: appointment, QueuedAt: now.Format(time.RFC3339Nano)})
	snapshot.TeamServices, snapshot.TeamAppointments = mergePendingOfflineServices(snapshot.TeamServices, snapshot.TeamAppointments, snapshot.PendingServices)
	snapshot.SavedAt = now.Format(time.RFC3339Nano)
	return saveOfflineSnapshot(snapshot)
}

// Replay checks the server before each POST. A response lost after a successful
// insert is therefore recovered on the next attempt using the same UUID.
func syncOfflineTeamServices(ctx context.Context, baseURL, token, userID string, role domain.Role) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil || snapshot.Role != role || len(snapshot.PendingServices) == 0 {
		return nil
	}
	return replayOfflineTeamServices(ctx, baseURL, token, &snapshot, getTeamRows, sendTeamJSONResult, saveOfflineSnapshot)
}

// replayOfflineTeamServices repete os serviços pendentes em ordem (FIFO).
// Cada POST é precedido da checagem no servidor (idempotência por UUID
// estável). Erro de rede aborta a passada sem contar tentativa; recusa do
// servidor conta tentativa e, no limite, vai para dead-letter e a fila
// continua com o próximo item. Itens vencidos ou além do limite são
// descartados no início (ver offline_queue_policy.go).
func replayOfflineTeamServices(ctx context.Context, baseURL, token string, snapshot *offlineAccountSnapshot, fetchRows offlineRowFetcher, send offlineMutationSender, save func(offlineAccountSnapshot) error) error {
	now := time.Now().UTC()
	pruned, dropped := pruneOfflineServices(snapshot.PendingServices, now, offlineQueueMaxItems)
	snapshot.PendingServices = pruned
	if dropped > 0 {
		snapshot.DroppedOfflineItems += dropped
		snapshot.SavedAt = now.Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	for len(snapshot.PendingServices) > 0 {
		pending := snapshot.PendingServices[0]
		services, err := fetchRows(ctx, baseURL+"/api/servicos", token)
		if err != nil {
			return err
		}
		if findOfflineService(services, pending.ServiceID) == nil {
			payload := cloneAnyMap(pending.Service)
			delete(payload, "created_at")
			if _, err = send(ctx, baseURL+"/api/servicos", token, http.MethodPost, payload); err != nil {
				deadLetter, saveErr := failOfflineServiceReplay(snapshot, &pending, err, save)
				if saveErr != nil {
					return saveErr
				}
				if deadLetter {
					continue
				}
				return err
			}
		}
		if pending.Appointment != nil {
			appointments, loadErr := fetchRows(ctx, baseURL+"/api/agendamentos", token)
			if loadErr != nil {
				return loadErr
			}
			if !teamDirectAppointmentExists(appointments, pending.ServiceID) {
				if _, err = send(ctx, baseURL+"/api/agendamentos", token, http.MethodPost, pending.Appointment); err != nil {
					deadLetter, saveErr := failOfflineServiceReplay(snapshot, &pending, err, save)
					if saveErr != nil {
						return saveErr
					}
					if deadLetter {
						continue
					}
					return err
				}
			}
		}
		snapshot.PendingServices = snapshot.PendingServices[1:]
		snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err = save(*snapshot); err != nil {
			return err
		}
	}
	return nil
}

// failOfflineServiceReplay aplica a política de falha repetida a um serviço
// pendente: conta a tentativa (exceto erro de rede) e, no limite, move o
// item para dead-letter e o tira da fila ativa. Devolve (deadLetter,
// erro de gravação).
func failOfflineServiceReplay(snapshot *offlineAccountSnapshot, pending *offlineTeamService, err error, save func(offlineAccountSnapshot) error) (bool, error) {
	deadLetter, _ := applyOfflineReplayFailure(err, &pending.Attempts, &pending.LastError)
	snapshot.PendingServices[0] = *pending
	if deadLetter {
		snapshot.FailedServices = append(snapshot.FailedServices, *pending)
		snapshot.PendingServices = snapshot.PendingServices[1:]
	}
	snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return deadLetter, save(*snapshot)
}

func findOfflineService(services []map[string]any, id string) map[string]any {
	for _, service := range services {
		if portalText(service["id"]) == id {
			return service
		}
	}
	return nil
}

func mergePendingOfflineServices(services, appointments []map[string]any, pending []offlineTeamService) ([]map[string]any, []map[string]any) {
	mergedServices := append([]map[string]any(nil), services...)
	mergedAppointments := append([]map[string]any(nil), appointments...)
	for _, item := range pending {
		if findOfflineService(mergedServices, item.ServiceID) == nil {
			mergedServices = append(mergedServices, cloneAnyMap(item.Service))
		}
		if item.Appointment != nil && !teamDirectAppointmentExists(mergedAppointments, item.ServiceID) {
			mergedAppointments = append(mergedAppointments, cloneAnyMap(item.Appointment))
		}
	}
	return mergedServices, mergedAppointments
}
