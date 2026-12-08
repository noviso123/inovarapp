package webapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"inovarapp/core/domain"
)

type offlineTeamMutation struct {
	ID      string          `json:"id"`
	Method  string          `json:"method"`
	Path    string          `json:"path"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Queued  string          `json:"queuedAt"`
	// Base guarda os valores dos campos alterados como o usuário os viu
	// quando a mutação foi enfileirada (para DELETE, a linha inteira, só
	// campos escalares). É a referência da checagem de conflito no replay;
	// sem Base não há como saber se o servidor mudou depois (ver
	// offline_queue_policy.go).
	Base map[string]any `json:"base,omitempty"`
	// Attempts/LastError contam as recusas do servidor no replay.
	Attempts  int    `json:"attempts,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

var offlineMutableResources = map[string]bool{
	"/api/clientes": true, "/api/aparelhos": true, "/api/servicos": true,
	"/api/agendamentos": true, "/api/orcamento-equipe": true,
	"/api/aparelho-manutencao": true, "/api/historico": true,
}

func enqueueOfflineTeamMutation(userID string, role domain.Role, endpoint, method string, payload any) error {
	parsed, err := url.Parse(endpoint)
	if err != nil || !offlineTeamMutationSupported(parsed.Path, method) {
		return errors.New("offline mutation is not supported")
	}
	var encoded json.RawMessage
	if payload != nil {
		body, marshalErr := json.Marshal(payload)
		if marshalErr != nil || containsOfflineSecretField(body) {
			return errors.New("offline mutation payload contains unsupported data")
		}
		encoded = body
	}
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil || snapshot.Role != role {
		return errors.New("offline snapshot is unavailable for this account")
	}
	now := time.Now().UTC()
	pruned, dropped := pruneOfflineMutations(snapshot.PendingMutations, now, offlineQueueMaxItems-1)
	snapshot.PendingMutations = pruned
	snapshot.DroppedOfflineItems += dropped
	path := parsed.RequestURI()
	for _, pending := range snapshot.PendingMutations {
		if pending.Method == method && pending.Path == path && string(pending.Payload) == string(encoded) {
			return nil
		}
	}
	snapshot.PendingMutations = append(snapshot.PendingMutations, offlineTeamMutation{ID: uuid.NewString(), Method: method, Path: path, Payload: encoded, Queued: now.Format(time.RFC3339Nano), Base: captureOfflineMutationBase(&snapshot, path, method, payload)})
	applyPendingOfflineTeamMutations(&snapshot)
	snapshot.SavedAt = now.Format(time.RFC3339Nano)
	return saveOfflineSnapshot(snapshot)
}

func offlineTeamMutationSupported(path, method string) bool {
	return offlineMutableResources[path] && (method == http.MethodPatch || method == http.MethodDelete)
}

func (p *serviceCatalogPage) deferOfflineTeamMutation(endpoint, method string, payload any, cause error) bool {
	if !isOfflineNetworkError(cause) || p.caller == nil {
		return false
	}
	if err := enqueueOfflineTeamMutation(p.caller.UserID, p.caller.Role, endpoint, method, payload); err != nil {
		return false
	}
	p.offlineMode = true
	return true
}

func containsOfflineSecretField(body []byte) bool {
	var value any
	if json.Unmarshal(body, &value) != nil {
		return true
	}
	return offlineValueContainsSecret(value)
}

func offlineValueContainsSecret(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			name := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
			if strings.Contains(name, "password") || strings.Contains(name, "token") || strings.Contains(name, "apikey") || strings.Contains(name, "secret") || name == "authorization" {
				return true
			}
			if offlineValueContainsSecret(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if offlineValueContainsSecret(child) {
				return true
			}
		}
	}
	return false
}

func syncOfflineTeamMutations(ctx context.Context, baseURL, token, userID string, role domain.Role) error {
	offlineSnapshotMu.Lock()
	defer offlineSnapshotMu.Unlock()
	snapshot, err := loadOfflineSnapshot(userID)
	if err != nil || snapshot.Role != role {
		return nil
	}
	return replayOfflineTeamMutations(ctx, baseURL, token, &snapshot, getTeamRows, getTeamBudgets, sendTeamJSONResult, saveOfflineSnapshot)
}

// offlineRowFetcher busca uma lista de linhas do servidor; offlineBudgetFetcher
// busca os orçamentos; offlineMutationSender envia uma mutação. São
// parâmetros de replayOfflineTeamMutations para que o replay seja testável
// sem IndexedDB nem rede (o bridge nativo não persiste snapshot).
type offlineRowFetcher func(ctx context.Context, endpoint, token string) ([]map[string]any, error)
type offlineBudgetFetcher func(ctx context.Context, endpoint, token string) ([]domain.BudgetEstimate, error)
type offlineMutationSender func(ctx context.Context, endpoint, token, method string, payload any) (map[string]any, error)

// replayOfflineTeamMutations repete as mutações pendentes em ordem (FIFO).
// Antes de enviar cada uma, confere a linha atual no servidor contra a Base
// capturada no enqueue: divergência é conflito e a mutação vai para
// ConflictingMutations sem ser enviada; DELETE de registro que já sumiu é
// dado como aplicado. Erro de rede aborta a passada sem contar tentativa;
// recusa do servidor conta tentativa e, no limite, vai para dead-letter e a
// fila continua com o próximo item. O snapshot é salvo após cada item, como
// antes, para que um replay interrompido não repita o que já foi aplicado.
func replayOfflineTeamMutations(ctx context.Context, baseURL, token string, snapshot *offlineAccountSnapshot, fetchRows offlineRowFetcher, fetchBudgets offlineBudgetFetcher, send offlineMutationSender, save func(offlineAccountSnapshot) error) error {
	now := time.Now().UTC()
	pruned, dropped := pruneOfflineMutations(snapshot.PendingMutations, now, offlineQueueMaxItems)
	snapshot.PendingMutations = pruned
	if dropped > 0 {
		snapshot.DroppedOfflineItems += dropped
		snapshot.SavedAt = now.Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	state := &offlineServerState{ctx: ctx, baseURL: baseURL, token: token, fetchRows: fetchRows, fetchBudgets: fetchBudgets, lists: map[string][]map[string]any{}}
	for len(snapshot.PendingMutations) > 0 {
		pending := snapshot.PendingMutations[0]
		if !offlineTeamMutationSupported(pathOnly(pending.Path), pending.Method) {
			return errors.New("offline queue contains an invalid mutation")
		}
		var payload any
		if len(pending.Payload) > 0 {
			if err := json.Unmarshal(pending.Payload, &payload); err != nil || containsOfflineSecretField(pending.Payload) {
				return errors.New("offline queue contains an invalid payload")
			}
		}
		resource := pathOnly(pending.Path)
		id := offlineMutationPayloadID(pending.Path, resource, payloadMapOf(payload))
		serverRow, serverFound, fetchErr := state.mutationRow(resource, id)
		if fetchErr != nil {
			return fetchErr
		}
		disposition, reason := offlineMutationDispositionFor(serverRow, serverFound, pending)
		switch disposition {
		case offlineMutationSkipApplied:
			// DELETE de registro que já não existe no servidor.
		case offlineMutationConflict:
			pending.LastError = reason
			snapshot.ConflictingMutations = append(snapshot.ConflictingMutations, pending)
		default:
			if _, err := send(ctx, strings.TrimRight(baseURL, "/")+pending.Path, token, pending.Method, payload); err != nil {
				deadLetter, abortErr := applyOfflineReplayFailure(err, &pending.Attempts, &pending.LastError)
				if deadLetter {
					snapshot.FailedMutations = append(snapshot.FailedMutations, pending)
					snapshot.PendingMutations = snapshot.PendingMutations[1:]
					snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
					if saveErr := save(*snapshot); saveErr != nil {
						return saveErr
					}
					continue
				}
				snapshot.PendingMutations[0] = pending
				snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
				if saveErr := save(*snapshot); saveErr != nil {
					return saveErr
				}
				return abortErr
			}
		}
		snapshot.PendingMutations = snapshot.PendingMutations[1:]
		snapshot.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err := save(*snapshot); err != nil {
			return err
		}
	}
	return nil
}

func payloadMapOf(payload any) map[string]any {
	fields, _ := payload.(map[string]any)
	return fields
}

// offlineMutationDisposition diz o que fazer com uma mutação antes de
// enviá-la, comparando a linha atual do servidor com a Base capturada no
// enqueue. Sem Base não há como checar e a mutação é enviada como antes.
type offlineMutationDisposition int

const (
	offlineMutationSend offlineMutationDisposition = iota
	offlineMutationSkipApplied
	offlineMutationConflict
)

func offlineMutationDispositionFor(serverRow map[string]any, serverFound bool, mutation offlineTeamMutation) (offlineMutationDisposition, string) {
	if len(mutation.Base) == 0 {
		return offlineMutationSend, ""
	}
	if !serverFound {
		if mutation.Method == http.MethodDelete {
			return offlineMutationSkipApplied, ""
		}
		return offlineMutationConflict, "o registro não existe mais no servidor"
	}
	for key, baseValue := range mutation.Base {
		serverValue, ok := serverRow[key]
		if !ok {
			serverValue = nil
		}
		if !offlineJSONEqual(baseValue, serverValue) {
			return offlineMutationConflict, "o campo " + key + " mudou no servidor depois desta alteração offline"
		}
	}
	return offlineMutationSend, ""
}

// offlineServerState busca as listas do servidor sob demanda e as guarda em
// cache por uma passada de replay, para que cada recurso seja listado no
// máximo uma vez.
type offlineServerState struct {
	ctx          context.Context
	baseURL      string
	token        string
	fetchRows    offlineRowFetcher
	fetchBudgets offlineBudgetFetcher
	lists        map[string][]map[string]any
	budgets      []domain.BudgetEstimate
	budgetsSet   bool
}

func (s *offlineServerState) rows(endpoint string) ([]map[string]any, error) {
	if rows, ok := s.lists[endpoint]; ok {
		return rows, nil
	}
	rows, err := s.fetchRows(s.ctx, s.baseURL+endpoint, s.token)
	if err != nil {
		return nil, err
	}
	s.lists[endpoint] = rows
	return rows, nil
}

func (s *offlineServerState) allBudgets() ([]domain.BudgetEstimate, error) {
	if s.budgetsSet {
		return s.budgets, nil
	}
	budgets, err := s.fetchBudgets(s.ctx, s.baseURL+"/api/orcamentos", s.token)
	if err != nil {
		return nil, err
	}
	s.budgets, s.budgetsSet = budgets, true
	return budgets, nil
}

// mutationRow devolve a linha atual do servidor para uma mutação: (linha,
// encontrada, erro). Aparelhos vivem aninhados na lista de clientes;
// orçamentos vêm de /api/orcamentos e são convertidos para mapa com as
// mesmas chaves JSON da Base.
func (s *offlineServerState) mutationRow(resource, id string) (map[string]any, bool, error) {
	switch resource {
	case "/api/clientes":
		rows, err := s.rows("/api/clientes")
		if err != nil {
			return nil, false, err
		}
		row, found := findOfflineRow(rows, "id", id)
		return row, found, nil
	case "/api/aparelhos", "/api/aparelho-manutencao":
		rows, err := s.rows("/api/clientes")
		if err != nil {
			return nil, false, err
		}
		for _, customer := range rows {
			for _, appliance := range applianceMaps(customer) {
				if portalText(appliance["id"]) == id {
					return appliance, true, nil
				}
			}
		}
		return nil, false, nil
	case "/api/servicos":
		rows, err := s.rows("/api/servicos")
		if err != nil {
			return nil, false, err
		}
		row, found := findOfflineRow(rows, "id", id)
		return row, found, nil
	case "/api/agendamentos":
		rows, err := s.rows("/api/agendamentos")
		if err != nil {
			return nil, false, err
		}
		row, found := findOfflineRow(rows, "service_id", id)
		return row, found, nil
	case "/api/historico":
		rows, err := s.rows("/api/historico")
		if err != nil {
			return nil, false, err
		}
		row, found := findOfflineRow(rows, "id", id)
		return row, found, nil
	case "/api/orcamento-equipe":
		budgets, err := s.allBudgets()
		if err != nil {
			return nil, false, err
		}
		for _, budget := range budgets {
			if budget.ID == id {
				return offlineBudgetRowMap(budget), true, nil
			}
		}
		return nil, false, nil
	}
	return nil, false, nil
}

// offlineBudgetRowMap converte um orçamento para o mapa comparado com a Base
// (chaves JSON de BudgetEstimate).
func offlineBudgetRowMap(budget domain.BudgetEstimate) map[string]any {
	encoded, err := json.Marshal(budget)
	if err != nil {
		return map[string]any{"status": string(budget.Status)}
	}
	row := map[string]any{}
	if json.Unmarshal(encoded, &row) != nil {
		return map[string]any{"status": string(budget.Status)}
	}
	return row
}

// captureOfflineMutationBase registra os valores dos campos alterados como o
// usuário os viu (linha do snapshot local, antes de aplicar a mutação).
// Para DELETE, registra a linha inteira, só campos escalares — estruturas
// aninhadas são ignoradas para não gerar falsos conflitos por ordenação.
// Para orçamentos, registra status/pago/canceladoEm, que são o que as
// transições de status leem. Sem linha no snapshot, devolve nil e a
// checagem de conflito é ignorada no replay.
func captureOfflineMutationBase(snapshot *offlineAccountSnapshot, path, method string, payload any) map[string]any {
	if snapshot == nil {
		return nil
	}
	resource := pathOnly(path)
	payloadMap := payloadMapOf(payload)
	id := offlineMutationPayloadID(path, resource, payloadMap)
	if resource == "/api/orcamento-equipe" {
		for _, budget := range snapshot.TeamBudgets {
			if budget.ID != id {
				continue
			}
			base := map[string]any{"status": string(budget.Status)}
			if budget.Paid != nil {
				base["pago"] = *budget.Paid
			}
			if budget.CancelledAt != nil {
				base["canceladoEm"] = *budget.CancelledAt
			}
			return base
		}
		return nil
	}
	row := offlineMutationSnapshotRow(snapshot, resource, id)
	if row == nil {
		return nil
	}
	if method == http.MethodDelete {
		return offlineScalarRowCopy(row)
	}
	fields, _ := payloadMap["fields"].(map[string]any)
	if len(fields) == 0 {
		return nil
	}
	base := make(map[string]any, len(fields))
	for key := range fields {
		base[key] = row[key]
	}
	return base
}

// offlineMutationSnapshotRow encontra no snapshot local a linha que uma
// mutação se refere.
func offlineMutationSnapshotRow(snapshot *offlineAccountSnapshot, resource, id string) map[string]any {
	switch resource {
	case "/api/clientes":
		return findOfflineCustomer(snapshot.TeamCustomers, id)
	case "/api/aparelhos", "/api/aparelho-manutencao":
		for _, customer := range snapshot.TeamCustomers {
			for _, appliance := range applianceMaps(customer) {
				if portalText(appliance["id"]) == id {
					return appliance
				}
			}
		}
	case "/api/servicos":
		return findOfflineService(snapshot.TeamServices, id)
	case "/api/agendamentos":
		for _, row := range snapshot.TeamAppointments {
			if portalText(row["service_id"]) == id {
				return row
			}
		}
	case "/api/historico":
		row, _ := findOfflineRow(snapshot.TeamHistory, "id", id)
		return row
	}
	return nil
}

// offlineMutationPayloadID extrai o identificador do registro de uma mutação
// (payload, ou ?id= da URL; agendamentos usam service_id). Espelha a
// extração de applyPendingOfflineTeamMutations.
func offlineMutationPayloadID(path, resource string, payload map[string]any) string {
	id := portalText(payload["id"])
	if id == "" {
		query, _ := url.ParseQuery(strings.TrimPrefix(strings.TrimPrefix(path, resource), "?"))
		id = query.Get("id")
		id = strings.TrimPrefix(id, "eq.")
	}
	if resource == "/api/agendamentos" {
		if serviceID := portalText(payload["service_id"]); serviceID != "" {
			id = serviceID
		}
	}
	return id
}

// offlineScalarRowCopy copia só os campos escalares de uma linha. Campos
// aninhados (mapas e listas) ficam de fora da Base de DELETE.
func offlineScalarRowCopy(row map[string]any) map[string]any {
	copy := make(map[string]any, len(row))
	for key, value := range row {
		if value == nil {
			copy[key] = nil
			continue
		}
		kind := reflect.ValueOf(value).Kind()
		if kind == reflect.Map || kind == reflect.Slice || kind == reflect.Array {
			continue
		}
		copy[key] = value
	}
	return copy
}

func findOfflineRow(rows []map[string]any, key, id string) (map[string]any, bool) {
	for _, row := range rows {
		if portalText(row[key]) == id {
			return row, true
		}
	}
	return nil, false
}

func pathOnly(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return parsed.Path
}

func applyPendingOfflineTeamMutations(snapshot *offlineAccountSnapshot) {
	if snapshot == nil {
		return
	}
	for _, mutation := range snapshot.PendingMutations {
		var payload map[string]any
		if json.Unmarshal(mutation.Payload, &payload) != nil || payload == nil {
			continue
		}
		resource := pathOnly(mutation.Path)
		id := portalText(payload["id"])
		if id == "" {
			query, _ := url.ParseQuery(strings.TrimPrefix(strings.TrimPrefix(mutation.Path, resource), "?"))
			id = query.Get("id")
			if strings.HasPrefix(id, "eq.") {
				id = strings.TrimPrefix(id, "eq.")
			}
		}
		fields, _ := payload["fields"].(map[string]any)
		switch resource {
		case "/api/clientes":
			if mutation.Method == http.MethodDelete {
				snapshot.TeamCustomers = filterOfflineRows(snapshot.TeamCustomers, "id", id)
			} else if row := findOfflineCustomer(snapshot.TeamCustomers, id); row != nil {
				mergeOfflineFields(row, fields)
			}
		case "/api/aparelhos", "/api/aparelho-manutencao":
			if mutation.Method == http.MethodDelete {
				for _, customer := range snapshot.TeamCustomers {
					customer["appliances"] = filterOfflineAnyRows(customer["appliances"], "id", id)
				}
			} else {
				for _, customer := range snapshot.TeamCustomers {
					for _, appliance := range applianceMaps(customer) {
						if portalText(appliance["id"]) == id {
							mergeOfflineFields(appliance, fields)
						}
					}
				}
			}
		case "/api/servicos":
			if mutation.Method == http.MethodDelete {
				snapshot.TeamServices = filterOfflineRows(snapshot.TeamServices, "id", id)
			} else if row := findOfflineService(snapshot.TeamServices, id); row != nil {
				mergeOfflineFields(row, fields)
			}
		case "/api/agendamentos":
			serviceID := portalText(payload["service_id"])
			if serviceID == "" {
				serviceID = id
			}
			if mutation.Method == http.MethodDelete {
				snapshot.TeamAppointments = filterOfflineRows(snapshot.TeamAppointments, "service_id", serviceID)
			} else {
				for _, row := range snapshot.TeamAppointments {
					if portalText(row["service_id"]) == serviceID {
						mergeOfflineFields(row, fields)
					}
				}
			}
		case "/api/orcamento-equipe":
			if mutation.Method == http.MethodDelete {
				snapshot.TeamBudgets = filterOfflineBudgets(snapshot.TeamBudgets, id)
				continue
			}
			for index := range snapshot.TeamBudgets {
				if snapshot.TeamBudgets[index].ID != id {
					continue
				}
				switch portalText(payload["acao"]) {
				case "STATUS":
					switch portalText(payload["status"]) {
					case "APROVAR":
						snapshot.TeamBudgets[index].Status = domain.BudgetApproved
					case "RECUSAR":
						snapshot.TeamBudgets[index].Status = domain.BudgetDeclined
					}
				case "CANCELAR":
					snapshot.TeamBudgets[index].Status = domain.BudgetCancelled
					now := time.Now().UTC().Format(time.RFC3339Nano)
					snapshot.TeamBudgets[index].CancelledAt = &now
				case "RECEBIDO":
					paid := true
					snapshot.TeamBudgets[index].Paid = &paid
				}
			}
		case "/api/historico":
			if mutation.Method == http.MethodDelete {
				snapshot.TeamHistory = filterOfflineRows(snapshot.TeamHistory, "id", id)
			}
		}
	}
}

func mergeOfflineFields(row, fields map[string]any) {
	for key, value := range fields {
		row[key] = value
	}
}

func filterOfflineRows(rows []map[string]any, key, id string) []map[string]any {
	if id == "" {
		return rows
	}
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if portalText(row[key]) != id {
			result = append(result, row)
		}
	}
	return result
}

func filterOfflineAnyRows(value any, key, id string) []any {
	rows, _ := value.([]any)
	result := make([]any, 0, len(rows))
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row == nil || portalText(row[key]) != id {
			result = append(result, raw)
		}
	}
	return result
}

func filterOfflineBudgets(rows []domain.BudgetEstimate, id string) []domain.BudgetEstimate {
	result := make([]domain.BudgetEstimate, 0, len(rows))
	for _, row := range rows {
		if row.ID != id {
			result = append(result, row)
		}
	}
	return result
}
