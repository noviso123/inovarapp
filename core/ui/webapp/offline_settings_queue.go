package webapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"inovarapp/core/domain"
)

func syncOfflineTeamSettings(ctx context.Context, baseURL, token, userID string, role domain.Role) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil || snapshot.Role != role || len(snapshot.PendingSettings) == 0 {
		return nil
	}
	return replayOfflineTeamSettings(ctx, baseURL, token, &snapshot, sendTeamJSONResult, saveOfflineSnapshot)
}

// replayOfflineTeamSettings envia as configurações pendentes em um único
// POST (merge last-write-wins por chave, por desenho — ver
// offline_queue_policy.go). Erro de rede aborta sem contar tentativa;
// recusa do servidor conta tentativa e, no limite, o lote vai para
// dead-letter (FailedSettings) e a fila é liberada. Um lote mais velho que
// o limite de idade é descartado no início, sem tentar enviar.
func replayOfflineTeamSettings(ctx context.Context, baseURL, token string, snapshot *offlineAccountSnapshot, send offlineMutationSender, save func(offlineAccountSnapshot) error) error {
	now := time.Now().UTC()
	pruned, queuedAt, dropped := pruneOfflineSettings(snapshot.PendingSettings, snapshot.PendingSettingsAt, now)
	if dropped > 0 {
		snapshot.PendingSettings, snapshot.PendingSettingsAt = pruned, queuedAt
		snapshot.DroppedOfflineItems += dropped
		snapshot.SavedAt = now.Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	if len(snapshot.PendingSettings) == 0 {
		return nil
	}
	payload := make(map[string]any, len(snapshot.PendingSettings))
	for key, raw := range snapshot.PendingSettings {
		if !offlineSettingsFields()[key] {
			return errors.New("offline settings contain a forbidden field")
		}
		var value any
		if json.Unmarshal(raw, &value) != nil {
			return errors.New("offline settings payload is invalid")
		}
		payload[key] = value
	}
	result, err := send(ctx, baseURL+"/api/configuracoes", token, http.MethodPost, payload)
	if err == nil && result["ok"] != true {
		err = errors.New("server rejected offline settings")
	}
	if err != nil {
		deadLetter, _ := applyOfflineReplayFailure(err, &snapshot.PendingSettingsAttempts, &snapshot.FailedSettingsError)
		if deadLetter {
			snapshot.FailedSettings = snapshot.PendingSettings
			snapshot.PendingSettings = nil
			snapshot.PendingSettingsAt = ""
			snapshot.PendingSettingsAttempts = 0
		}
		snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if saveErr := save(*snapshot); saveErr != nil {
			return saveErr
		}
		if deadLetter {
			return nil
		}
		return err
	}
	snapshot.PendingSettings = nil
	snapshot.PendingSettingsAt = ""
	snapshot.PendingSettingsAttempts = 0
	snapshot.FailedSettingsError = ""
	snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return save(*snapshot)
}
