package webapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"inovarapp/core/domain"
)

func offlineTestNow() time.Time {
	return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
}

func offlineTestQueuedAt(daysAgo int) string {
	return offlineTestNow().Add(-time.Duration(daysAgo) * 24 * time.Hour).Format(time.RFC3339Nano)
}

func offlineTestSave() (func(offlineAccountSnapshot) error, *[]offlineAccountSnapshot) {
	saved := &[]offlineAccountSnapshot{}
	return func(snapshot offlineAccountSnapshot) error {
		*saved = append(*saved, snapshot)
		return nil
	}, saved
}

func TestOfflineReplayFailureDecidesDeadLetterOnlyForRepeatedServerErrors(t *testing.T) {
	networkErr := &url.Error{Op: "Post", URL: "https://api.test/api/servicos", Err: errors.New("connection refused")}
	if deadLetter, abort := offlineReplayFailure(networkErr, 4); deadLetter || !abort {
		t.Fatalf("network error must abort without dead-letter: deadLetter=%v abort=%v", deadLetter, abort)
	}
	serverErr := errors.New("a API respondeu com status 422")
	for attempts := 0; attempts < offlineMutationMaxAttempts-1; attempts++ {
		if deadLetter, abort := offlineReplayFailure(serverErr, attempts); deadLetter || !abort {
			t.Fatalf("server error at attempts=%d must abort without dead-letter: deadLetter=%v abort=%v", attempts, deadLetter, abort)
		}
	}
	if deadLetter, abort := offlineReplayFailure(serverErr, offlineMutationMaxAttempts-1); !deadLetter || abort {
		t.Fatalf("server error at attempts=%d must dead-letter and continue: deadLetter=%v abort=%v", offlineMutationMaxAttempts-1, deadLetter, abort)
	}
}

func TestOfflineReplayFailureNeverCountsNetworkErrorsAsAttempts(t *testing.T) {
	attempts := 0
	lastError := ""
	networkErr := &url.Error{Op: "Post", URL: "https://api.test/api/servicos", Err: errors.New("connection refused")}
	deadLetter, abortErr := applyOfflineReplayFailure(networkErr, &attempts, &lastError)
	if deadLetter || abortErr == nil || attempts != 0 || lastError != "" {
		t.Fatalf("network error must not count an attempt: deadLetter=%v abortErr=%v attempts=%d lastError=%q", deadLetter, abortErr, attempts, lastError)
	}
}

func TestOfflineQueuePruneDropsExpiredAndOldestFirst(t *testing.T) {
	now := offlineTestNow()
	items := []offlineTeamMutation{
		{ID: "expired", Queued: offlineTestQueuedAt(8)},
		{ID: "old", Queued: offlineTestQueuedAt(2)},
		{ID: "new", Queued: offlineTestQueuedAt(0)},
	}
	pruned, dropped := pruneOfflineMutations(items, now, 100)
	if dropped != 1 || len(pruned) != 2 || pruned[0].ID != "old" || pruned[1].ID != "new" {
		t.Fatalf("expired item was not dropped first: dropped=%d pruned=%#v", dropped, pruned)
	}
	many := make([]offlineTeamMutation, 0, offlineQueueMaxItems+5)
	for i := 0; i < offlineQueueMaxItems+5; i++ {
		many = append(many, offlineTeamMutation{ID: string(rune('a'+i%26)) + "-" + string(rune('0'+i%10)), Queued: offlineTestQueuedAt(0)})
	}
	pruned, dropped = pruneOfflineMutations(many, now, offlineQueueMaxItems)
	if dropped != 5 || len(pruned) != offlineQueueMaxItems {
		t.Fatalf("over-limit queue was not trimmed oldest-first: dropped=%d len=%d", dropped, len(pruned))
	}
	if pruned[0].ID != many[5].ID || pruned[len(pruned)-1].ID != many[len(many)-1].ID {
		t.Fatalf("prune did not keep the newest items in order: first=%q last=%q", pruned[0].ID, pruned[len(pruned)-1].ID)
	}
}

func TestOfflineQueuePruneKeepsItemsWithoutQueueDate(t *testing.T) {
	now := offlineTestNow()
	items := []offlineTeamCustomer{{CustomerID: "undated"}}
	pruned, dropped := pruneOfflineCustomers(items, now, offlineQueueMaxItems)
	if dropped != 0 || len(pruned) != 1 {
		t.Fatalf("undated item must never expire: dropped=%d pruned=%#v", dropped, pruned)
	}
}

func TestOfflineQueuePruneBudgetsCleansAuxiliaryMaps(t *testing.T) {
	now := offlineTestNow()
	idOld, idNew := uuid.NewString(), uuid.NewString()
	items := []domain.BudgetEstimate{{ID: idOld}, {ID: idNew}}
	queuedAt := map[string]string{idOld: offlineTestQueuedAt(9), idNew: offlineTestQueuedAt(0)}
	attempts := map[string]int{idOld: 2, idNew: 0}
	pruned, queuedAt, attempts, dropped := pruneOfflineBudgets(items, queuedAt, attempts, now, offlineQueueMaxItems)
	if dropped != 1 || len(pruned) != 1 || pruned[0].ID != idNew {
		t.Fatalf("expired budget was not pruned: dropped=%d pruned=%#v", dropped, pruned)
	}
	if _, ok := queuedAt[idOld]; ok {
		t.Fatalf("dropped budget kept its queue date: %#v", queuedAt)
	}
	if _, ok := attempts[idOld]; ok {
		t.Fatalf("dropped budget kept its attempt count: %#v", attempts)
	}
}

func TestOfflineJSONEqualDistinguishesNumbersFromStrings(t *testing.T) {
	if !offlineJSONEqual(float64(250), float64(250)) {
		t.Fatal("equal numbers must compare equal")
	}
	if offlineJSONEqual("250", float64(250)) {
		t.Fatal("string 250 must not equal number 250")
	}
	if !offlineJSONEqual(nil, nil) {
		t.Fatal("nil must equal nil")
	}
	if offlineJSONEqual(map[string]any{"a": float64(1)}, map[string]any{"a": float64(2)}) {
		t.Fatal("different nested values must not compare equal")
	}
}

func TestCaptureOfflineMutationBaseRecordsSeenValues(t *testing.T) {
	customerID, serviceID, budgetID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	paid := false
	snapshot := offlineAccountSnapshot{
		TeamCustomers: []map[string]any{{"id": customerID, "nome": "Ana", "valor": float64(100), "appliances": []any{map[string]any{"id": "device-1", "marca": "LG"}}}},
		TeamServices:  []map[string]any{{"id": serviceID, "status": "AGENDADO", "valor": float64(100)}},
		TeamBudgets:   []domain.BudgetEstimate{{ID: budgetID, Status: domain.BudgetPending, Paid: &paid}},
	}
	patchBase := captureOfflineMutationBase(&snapshot, "/api/servicos", http.MethodPatch, map[string]any{
		"id": serviceID, "fields": map[string]any{"valor": float64(250), "status": "EM_ANDAMENTO"},
	})
	if patchBase["valor"] != float64(100) || patchBase["status"] != "AGENDADO" || len(patchBase) != 2 {
		t.Fatalf("patch base must hold the seen values: %#v", patchBase)
	}
	deleteBase := captureOfflineMutationBase(&snapshot, "/api/clientes", http.MethodDelete, map[string]any{"id": customerID})
	if deleteBase["nome"] != "Ana" || deleteBase["valor"] != float64(100) {
		t.Fatalf("delete base must hold the whole row: %#v", deleteBase)
	}
	if _, nested := deleteBase["appliances"]; nested {
		t.Fatalf("delete base must skip nested structures: %#v", deleteBase)
	}
	budgetBase := captureOfflineMutationBase(&snapshot, "/api/orcamento-equipe?id="+budgetID, http.MethodPatch, map[string]any{
		"id": budgetID, "acao": "STATUS", "status": "APROVAR",
	})
	if budgetBase["status"] != string(domain.BudgetPending) || budgetBase["pago"] != false {
		t.Fatalf("budget base must hold status and paid: %#v", budgetBase)
	}
	if unknown := captureOfflineMutationBase(&snapshot, "/api/servicos", http.MethodPatch, map[string]any{
		"id": uuid.NewString(), "fields": map[string]any{"valor": float64(1)},
	}); unknown != nil {
		t.Fatalf("unknown row must have no base: %#v", unknown)
	}
}

func TestOfflineMutationDispositionForServerChanges(t *testing.T) {
	base := map[string]any{"valor": float64(100), "status": "AGENDADO"}
	unchanged := map[string]any{"id": "s-1", "valor": float64(100), "status": "AGENDADO"}
	if disposition, _ := offlineMutationDispositionFor(unchanged, true, offlineTeamMutation{Method: http.MethodPatch, Base: base}); disposition != offlineMutationSend {
		t.Fatalf("unchanged server row must send: %v", disposition)
	}
	changed := map[string]any{"id": "s-1", "valor": float64(300), "status": "AGENDADO"}
	disposition, reason := offlineMutationDispositionFor(changed, true, offlineTeamMutation{Method: http.MethodPatch, Base: base})
	if disposition != offlineMutationConflict || !strings.Contains(reason, "valor") {
		t.Fatalf("changed field must conflict naming the field: disposition=%v reason=%q", disposition, reason)
	}
	if disposition, _ := offlineMutationDispositionFor(nil, false, offlineTeamMutation{Method: http.MethodPatch, Base: base}); disposition != offlineMutationConflict {
		t.Fatalf("patch of a deleted record must conflict: %v", disposition)
	}
	if disposition, _ := offlineMutationDispositionFor(nil, false, offlineTeamMutation{Method: http.MethodDelete, Base: base}); disposition != offlineMutationSkipApplied {
		t.Fatalf("delete of a deleted record must be skipped as applied: %v", disposition)
	}
	if disposition, _ := offlineMutationDispositionFor(changed, true, offlineTeamMutation{Method: http.MethodPatch}); disposition != offlineMutationSend {
		t.Fatalf("mutation without base must send (no way to check): %v", disposition)
	}
}

type offlineTestServer struct {
	rows    map[string][]map[string]any
	budgets []domain.BudgetEstimate
	fetched []string
	sent    []offlineTestSent
	sendErr func(call int, method, path string, payload any) error
}

type offlineTestSent struct {
	method  string
	path    string
	payload any
}

func (s *offlineTestServer) fetchRows(ctx context.Context, endpoint, token string) ([]map[string]any, error) {
	s.fetched = append(s.fetched, endpoint)
	for suffix, rows := range s.rows {
		if strings.HasSuffix(endpoint, suffix) {
			return rows, nil
		}
	}
	return nil, errors.New("unexpected endpoint " + endpoint)
}

func (s *offlineTestServer) fetchBudgets(ctx context.Context, endpoint, token string) ([]domain.BudgetEstimate, error) {
	s.fetched = append(s.fetched, endpoint)
	return s.budgets, nil
}

func (s *offlineTestServer) send(ctx context.Context, endpoint, token, method string, payload any) (map[string]any, error) {
	call := len(s.sent)
	s.sent = append(s.sent, offlineTestSent{method: method, path: endpoint, payload: payload})
	if s.sendErr != nil {
		if err := s.sendErr(call, method, endpoint, payload); err != nil {
			return nil, err
		}
	}
	return map[string]any{"ok": true}, nil
}

func TestReplayOfflineMutationsInOrderAndOnlyWhenUnchanged(t *testing.T) {
	serviceID, customerID := uuid.NewString(), uuid.NewString()
	server := &offlineTestServer{rows: map[string][]map[string]any{
		"/api/servicos": {{"id": serviceID, "status": "AGENDADO", "valor": float64(100)}},
		"/api/clientes": {{"id": customerID, "nome": "Ana"}},
	}}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodPatch, Path: "/api/servicos", Payload: json.RawMessage(`{"id":"` + serviceID + `","fields":{"valor":250}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"valor": float64(100)}},
		{ID: "m2", Method: http.MethodPatch, Path: "/api/clientes", Payload: json.RawMessage(`{"id":"` + customerID + `","fields":{"nome":"Ana Atualizada"}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"nome": "Ana"}},
	}}
	save, _ := offlineTestSave()
	if err := replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.PendingMutations) != 0 || len(server.sent) != 2 {
		t.Fatalf("both mutations must replay in order: pending=%d sent=%#v", len(snapshot.PendingMutations), server.sent)
	}
	if !strings.HasSuffix(server.sent[0].path, "/api/servicos") || !strings.HasSuffix(server.sent[1].path, "/api/clientes") {
		t.Fatalf("replay order changed: %#v", server.sent)
	}
}

func TestReplayOfflineMutationConflictSkipsAndContinues(t *testing.T) {
	serviceID, customerID := uuid.NewString(), uuid.NewString()
	server := &offlineTestServer{rows: map[string][]map[string]any{
		"/api/servicos": {{"id": serviceID, "status": "AGENDADO", "valor": float64(300)}},
		"/api/clientes": {{"id": customerID, "nome": "Ana"}},
	}}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodPatch, Path: "/api/servicos", Payload: json.RawMessage(`{"id":"` + serviceID + `","fields":{"valor":250}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"valor": float64(100)}},
		{ID: "m2", Method: http.MethodPatch, Path: "/api/clientes", Payload: json.RawMessage(`{"id":"` + customerID + `","fields":{"nome":"Ana Atualizada"}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"nome": "Ana"}},
	}}
	save, _ := offlineTestSave()
	if err := replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save); err != nil {
		t.Fatal(err)
	}
	if len(server.sent) != 1 || !strings.HasSuffix(server.sent[0].path, "/api/clientes") {
		t.Fatalf("conflicting mutation must not be sent and the queue must continue: sent=%#v", server.sent)
	}
	if len(snapshot.ConflictingMutations) != 1 || snapshot.ConflictingMutations[0].ID != "m1" || snapshot.ConflictingMutations[0].LastError == "" {
		t.Fatalf("conflicting mutation must be preserved with a reason: %#v", snapshot.ConflictingMutations)
	}
	if len(snapshot.PendingMutations) != 0 {
		t.Fatalf("queue must drain past the conflict: %#v", snapshot.PendingMutations)
	}
}

func TestReplayOfflineMutationDeleteOfMissingRecordIsApplied(t *testing.T) {
	serviceID := uuid.NewString()
	server := &offlineTestServer{rows: map[string][]map[string]any{
		"/api/servicos": {},
	}}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodDelete, Path: "/api/servicos", Payload: json.RawMessage(`{"id":"` + serviceID + `"}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"status": "AGENDADO"}},
	}}
	save, _ := offlineTestSave()
	if err := replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save); err != nil {
		t.Fatal(err)
	}
	if len(server.sent) != 0 || len(snapshot.PendingMutations) != 0 || len(snapshot.ConflictingMutations) != 0 {
		t.Fatalf("delete of a missing record must be dropped silently: sent=%d pending=%d conflicts=%d", len(server.sent), len(snapshot.PendingMutations), len(snapshot.ConflictingMutations))
	}
}

func TestReplayOfflineMutationPatchOfMissingRecordConflicts(t *testing.T) {
	serviceID := uuid.NewString()
	server := &offlineTestServer{rows: map[string][]map[string]any{
		"/api/servicos": {},
	}}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodPatch, Path: "/api/servicos", Payload: json.RawMessage(`{"id":"` + serviceID + `","fields":{"valor":250}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"valor": float64(100)}},
	}}
	save, _ := offlineTestSave()
	if err := replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save); err != nil {
		t.Fatal(err)
	}
	if len(server.sent) != 0 || len(snapshot.ConflictingMutations) != 1 {
		t.Fatalf("patch of a deleted record must conflict without sending: sent=%d conflicts=%#v", len(server.sent), snapshot.ConflictingMutations)
	}
}

func TestReplayOfflineMutationBudgetStatusConflict(t *testing.T) {
	budgetID := uuid.NewString()
	server := &offlineTestServer{budgets: []domain.BudgetEstimate{{ID: budgetID, Status: domain.BudgetApproved}}}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodPatch, Path: "/api/orcamento-equipe?id=" + budgetID, Payload: json.RawMessage(`{"id":"` + budgetID + `","acao":"STATUS","status":"APROVAR"}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"status": string(domain.BudgetPending)}},
	}}
	save, _ := offlineTestSave()
	if err := replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save); err != nil {
		t.Fatal(err)
	}
	if len(server.sent) != 0 || len(snapshot.ConflictingMutations) != 1 {
		t.Fatalf("budget approved on the server must block the offline approval: sent=%d conflicts=%#v", len(server.sent), snapshot.ConflictingMutations)
	}
}

func TestReplayOfflineMutationRepeatedServerFailureDeadLettersAndContinues(t *testing.T) {
	serviceID, customerID := uuid.NewString(), uuid.NewString()
	serverErr := errors.New("a API respondeu com status 422")
	server := &offlineTestServer{
		rows: map[string][]map[string]any{
			"/api/servicos": {{"id": serviceID, "status": "AGENDADO", "valor": float64(100)}},
			"/api/clientes": {{"id": customerID, "nome": "Ana"}},
		},
		sendErr: func(call int, method, path string, payload any) error {
			if strings.HasSuffix(path, "/api/servicos") {
				return serverErr
			}
			return nil
		},
	}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodPatch, Path: "/api/servicos", Payload: json.RawMessage(`{"id":"` + serviceID + `","fields":{"valor":250}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"valor": float64(100)}},
		{ID: "m2", Method: http.MethodPatch, Path: "/api/clientes", Payload: json.RawMessage(`{"id":"` + customerID + `","fields":{"nome":"Ana Atualizada"}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"nome": "Ana"}},
	}}
	save, _ := offlineTestSave()
	var err error
	for attempt := 0; attempt < offlineMutationMaxAttempts; attempt++ {
		err = replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save)
		if attempt < offlineMutationMaxAttempts-1 && err == nil {
			t.Fatalf("attempt %d must still fail while the head item is rejected", attempt+1)
		}
	}
	if err != nil {
		t.Fatalf("final replay must drain the queue: %v", err)
	}
	if len(snapshot.FailedMutations) != 1 || snapshot.FailedMutations[0].ID != "m1" || snapshot.FailedMutations[0].Attempts != offlineMutationMaxAttempts {
		t.Fatalf("rejected mutation must dead-letter after %d attempts: %#v", offlineMutationMaxAttempts, snapshot.FailedMutations)
	}
	if len(server.sent) == 0 || !strings.HasSuffix(server.sent[len(server.sent)-1].path, "/api/clientes") {
		t.Fatalf("queue must continue past the dead-lettered item: sent=%#v", server.sent)
	}
	if len(snapshot.PendingMutations) != 0 {
		t.Fatalf("queue must be empty after the dead-letter: %#v", snapshot.PendingMutations)
	}
}

func TestReplayOfflineMutationNetworkErrorAbortsWithoutCounting(t *testing.T) {
	serviceID := uuid.NewString()
	networkErr := &url.Error{Op: "Post", URL: "https://api.test/api/servicos", Err: errors.New("connection refused")}
	server := &offlineTestServer{
		rows:    map[string][]map[string]any{"/api/servicos": {{"id": serviceID, "valor": float64(100)}}},
		sendErr: func(call int, method, path string, payload any) error { return networkErr },
	}
	snapshot := offlineAccountSnapshot{PendingMutations: []offlineTeamMutation{
		{ID: "m1", Method: http.MethodPatch, Path: "/api/servicos", Payload: json.RawMessage(`{"id":"` + serviceID + `","fields":{"valor":250}}`), Queued: offlineTestQueuedAt(0), Base: map[string]any{"valor": float64(100)}},
	}}
	save, _ := offlineTestSave()
	err := replayOfflineTeamMutations(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.fetchBudgets, server.send, save)
	if !errors.Is(err, networkErr) {
		t.Fatalf("network error must abort the pass: err=%v", err)
	}
	if len(snapshot.PendingMutations) != 1 || snapshot.PendingMutations[0].Attempts != 0 {
		t.Fatalf("network error must not count an attempt: %#v", snapshot.PendingMutations)
	}
}

func TestReplayOfflineCustomersDeadLetterUnblocksQueue(t *testing.T) {
	firstID, secondID := uuid.NewString(), uuid.NewString()
	serverErr := errors.New("a API respondeu com status 400")
	server := &offlineTestServer{
		rows: map[string][]map[string]any{"/api/clientes": {}},
		sendErr: func(call int, method, path string, payload any) error {
			body, _ := json.Marshal(payload)
			if strings.Contains(string(body), firstID) {
				return serverErr
			}
			return nil
		},
	}
	snapshot := offlineAccountSnapshot{PendingCustomers: []offlineTeamCustomer{
		{CustomerID: firstID, Customer: map[string]any{"id": firstID, "nome": "Falha"}, QueuedAt: offlineTestQueuedAt(0)},
		{CustomerID: secondID, Customer: map[string]any{"id": secondID, "nome": "Ok"}, QueuedAt: offlineTestQueuedAt(0)},
	}}
	save, _ := offlineTestSave()
	var err error
	for attempt := 0; attempt < offlineMutationMaxAttempts; attempt++ {
		err = replayOfflineTeamCustomers(context.Background(), "https://api.test", "token", &snapshot, server.fetchRows, server.send, save)
	}
	if err != nil {
		t.Fatalf("final replay must drain the queue: %v", err)
	}
	if len(snapshot.FailedCustomers) != 1 || snapshot.FailedCustomers[0].CustomerID != firstID {
		t.Fatalf("rejected customer must dead-letter: %#v", snapshot.FailedCustomers)
	}
	if len(snapshot.PendingCustomers) != 0 {
		t.Fatalf("queue must be empty: %#v", snapshot.PendingCustomers)
	}
	sentSecond := false
	for _, call := range server.sent {
		body, _ := json.Marshal(call.payload)
		if strings.Contains(string(body), secondID) {
			sentSecond = true
		}
	}
	if !sentSecond {
		t.Fatalf("second customer must be sent after the dead-letter: %#v", server.sent)
	}
}

func TestReplayOfflineBudgetsPruneExpiredAndDeadLetterRejected(t *testing.T) {
	oldID, badID, goodID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	serverErr := errors.New("a API respondeu com status 422")
	server := &offlineTestServer{
		budgets: []domain.BudgetEstimate{},
		sendErr: func(call int, method, path string, payload any) error {
			body, _ := json.Marshal(payload)
			if strings.Contains(string(body), badID) {
				return serverErr
			}
			return nil
		},
	}
	snapshot := offlineAccountSnapshot{
		PendingBudgets: []domain.BudgetEstimate{
			{ID: oldID, ClientID: uuid.NewString(), Items: []domain.BudgetItem{{}}},
			{ID: badID, ClientID: uuid.NewString(), Items: []domain.BudgetItem{{}}},
			{ID: goodID, ClientID: uuid.NewString(), Items: []domain.BudgetItem{{}}},
		},
		PendingBudgetQueuedAt: map[string]string{oldID: offlineTestQueuedAt(9), badID: offlineTestQueuedAt(0), goodID: offlineTestQueuedAt(0)},
	}
	save, _ := offlineTestSave()
	var err error
	for attempt := 0; attempt < offlineMutationMaxAttempts; attempt++ {
		err = replayOfflineTeamBudgets(context.Background(), "https://api.test", "token", &snapshot, server.fetchBudgets, server.send, save)
	}
	if err != nil {
		t.Fatalf("final replay must drain the queue: %v", err)
	}
	if snapshot.DroppedOfflineItems != 1 {
		t.Fatalf("expired budget must be counted as dropped: %d", snapshot.DroppedOfflineItems)
	}
	if len(snapshot.FailedBudgets) != 1 || snapshot.FailedBudgets[0].ID != badID || snapshot.FailedBudgetErrors[badID] == "" {
		t.Fatalf("rejected budget must dead-letter with its error: budgets=%#v errors=%#v", snapshot.FailedBudgets, snapshot.FailedBudgetErrors)
	}
	if len(snapshot.PendingBudgets) != 0 {
		t.Fatalf("queue must be empty: %#v", snapshot.PendingBudgets)
	}
}

func TestReplayOfflineSettingsRepeatedFailureDeadLetters(t *testing.T) {
	serverErr := errors.New("a API respondeu com status 400")
	server := &offlineTestServer{
		sendErr: func(call int, method, path string, payload any) error { return serverErr },
	}
	snapshot := offlineAccountSnapshot{
		PendingSettings:   map[string]json.RawMessage{"name": json.RawMessage(`"Técnica"`)},
		PendingSettingsAt: offlineTestQueuedAt(0),
	}
	save, _ := offlineTestSave()
	var err error
	for attempt := 0; attempt < offlineMutationMaxAttempts; attempt++ {
		err = replayOfflineTeamSettings(context.Background(), "https://api.test", "token", &snapshot, server.send, save)
		if attempt < offlineMutationMaxAttempts-1 && err == nil {
			t.Fatalf("attempt %d must still fail", attempt+1)
		}
	}
	if err != nil {
		t.Fatalf("final replay must dead-letter and return nil: %v", err)
	}
	if len(snapshot.FailedSettings) != 1 || snapshot.FailedSettings["name"] == nil || snapshot.FailedSettingsError == "" {
		t.Fatalf("rejected settings must dead-letter with the error: %#v error=%q", snapshot.FailedSettings, snapshot.FailedSettingsError)
	}
	if len(snapshot.PendingSettings) != 0 {
		t.Fatalf("pending settings must be cleared: %#v", snapshot.PendingSettings)
	}
}

func TestOfflineQueueAttentionMessageCoversAllStates(t *testing.T) {
	message := offlineQueueAttentionMessage(2, 1, 3)
	for _, want := range []string{"2 alterações offline entraram em conflito", "1 alteração offline foi recusada", "3 itens offline antigos foram descartados"} {
		if !strings.Contains(message, want) {
			t.Fatalf("attention message missing %q: %q", want, message)
		}
	}
	if got := offlineQueueAttentionMessage(0, 0, 0); got != "" {
		t.Fatalf("no attention must mean no message: %q", got)
	}
	snapshot := offlineAccountSnapshot{
		ConflictingMutations: []offlineTeamMutation{{ID: "c1"}},
		FailedMutations:      []offlineTeamMutation{{ID: "f1"}},
		FailedCustomers:      []offlineTeamCustomer{{CustomerID: "f2"}},
		FailedSettings:       map[string]json.RawMessage{"name": json.RawMessage(`"x"`)},
		DroppedOfflineItems:  4,
	}
	conflicts, failed, dropped := offlineQueueAttention(snapshot)
	if conflicts != 1 || failed != 3 || dropped != 4 {
		t.Fatalf("attention counts wrong: conflicts=%d failed=%d dropped=%d", conflicts, failed, dropped)
	}
}
