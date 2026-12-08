package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"

	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/whatsappqueue"
	"inovarapp/core/domain"
)

type ServicesHandler struct {
	Supabase            *supabase.Client
	ScheduleMaintenance MaintenanceScheduler
}

type AppointmentsHandler struct {
	Supabase            *supabase.Client
	ScheduleMaintenance MaintenanceScheduler
}

type resourceMutation struct {
	ID        string                     `json:"id"`
	ServiceID string                     `json:"service_id"`
	Fields    map[string]json.RawMessage `json:"fields"`
}

var serviceFields = map[string]bool{
	"cliente_id": true, "aparelho_id": true, "tecnico_id": true, "tipo": true,
	"descricao": true, "problema": true, "data_solicitacao": true,
	"data_agendamento": true, "hora_agendamento": true, "data_inicio": true,
	"data_conclusao": true, "data_cancelamento": true, "motivo_cancelamento": true,
	"status": true, "valor": true, "observacoes": true,
}

var serviceCreateFields = func() map[string]bool {
	fields := make(map[string]bool, len(serviceFields)+1)
	for field, allowed := range serviceFields {
		fields[field] = allowed
	}
	fields["id"] = true
	return fields
}()

var appointmentFields = map[string]bool{
	"service_id": true, "cliente_id": true, "data": true, "hora": true,
	"status": true, "observacoes": true, "duracao_minutos": true,
}

func (h ServicesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Supabase == nil {
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Backend não configurado"})
		return
	}
	caller, err := h.Supabase.AuthenticateCaller(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")))
	if err != nil {
		writeResourceJSON(w, http.StatusUnauthorized, map[string]string{"error": "Não autenticado"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		query := url.Values{"select": {"*,customers:cliente_id(id,nome,whatsapp,endereco,bairro,cidade,estado),air_conditioners:aparelho_id(id,marca,modelo,btus,ambiente)"}, "order": {"data_solicitacao.desc"}}
		if caller.Role == domain.RoleCustomer {
			// D-03: CLIENTE só vê os próprios serviços — o RLS não é a
			// única fronteira; o filtro vai na query do servidor.
			customerID, ok := clientIDForList(r.Context(), w, h.Supabase, caller)
			if !ok {
				return
			}
			if customerID == "" {
				writeEmptyJSONArray(w)
				return
			}
			query.Set("cliente_id", "eq."+customerID)
		}
		// D-10: paginação em vez do select único (teto silencioso de 1000).
		forwardUserResourcePaged(w, r, h.Supabase, "/rest/v1/services?"+query.Encode())
	case http.MethodPost:
		if !isTeamRole(caller.Role) {
			writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe pode cadastrar serviços por esta rota"})
			return
		}
		fields, ok := decodeResourceFields(w, r, serviceCreateFields)
		if !ok {
			return
		}
		if rawID, exists := fields["id"]; exists {
			var id string
			if json.Unmarshal(rawID, &id) != nil || uuid.Validate(id) != nil {
				writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Identificador de serviço inválido"})
				return
			}
		}
		if forwardUserResource(w, r, h.Supabase, "/rest/v1/services", http.MethodPost, fields, "", true) {
			syncMaintenanceAfterMutation(r.Context(), h.ScheduleMaintenance)
		}
	case http.MethodPatch, http.MethodPut:
		if !isTeamRole(caller.Role) {
			writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe pode alterar serviços"})
			return
		}
		mutation, ok := decodeResourceMutation(w, r, serviceFields)
		if !ok {
			return
		}
		if forwardUserResource(w, r, h.Supabase, resourceByID("services", "id", mutation.ID), http.MethodPatch, mutation.Fields, "", true) {
			if serviceQueueMustBeCancelled(mutation.Fields) {
				_ = whatsappqueue.CancelPendingBySource(r.Context(), h.Supabase, "servico", mutation.ID, "Agendamento alterado ou serviço encerrado; aviso anterior cancelado")
			}
			syncMaintenanceAfterMutation(r.Context(), h.ScheduleMaintenance)
		}
	case http.MethodDelete:
		if !isTeamRole(caller.Role) {
			writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe pode excluir serviços"})
			return
		}
		mutation, ok := decodeResourceMutation(w, r, nil)
		if !ok {
			return
		}
		if forwardUserResource(w, r, h.Supabase, resourceByID("services", "id", mutation.ID), http.MethodDelete, nil, "return=minimal", false) {
			_ = whatsappqueue.CancelPendingBySource(r.Context(), h.Supabase, "servico", mutation.ID, "Ordem de serviço excluída; aviso pendente cancelado")
			syncMaintenanceAfterMutation(r.Context(), h.ScheduleMaintenance)
		}
	default:
		writeResourceJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
	}
}

// CustomerServicesHandler returns only rows linked to the authenticated customer's profile.
type CustomerServicesHandler struct {
	Supabase *supabase.Client
	Notifier PushNotifier
}

func (h CustomerServicesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeResourceJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
		return
	}
	if h.Supabase == nil {
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Backend não configurado"})
		return
	}
	caller, err := h.Supabase.AuthenticateCaller(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")))
	if err != nil {
		writeResourceJSON(w, http.StatusUnauthorized, map[string]string{"error": "Não autenticado"})
		return
	}
	if caller.Role != "CLIENTE" {
		writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Área exclusiva do cliente"})
		return
	}
	// Resolve profile -> customer using RLS, then scope services to that customer.
	profiles, err := h.Supabase.UserRequest(r.Context(), caller.Token, "/rest/v1/customers?"+url.Values{"select": {"id"}, "profile_id": {"eq." + caller.UserID}, "limit": {"2"}}.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil || profiles.StatusCode != http.StatusOK {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar as solicitações."})
		return
	}
	var customers []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(profiles.Body, &customers); err != nil || len(customers) > 1 {
		writeResourceJSON(w, http.StatusConflict, map[string]string{"error": "Não foi possível identificar o cadastro do cliente."})
		return
	}
	if len(customers) == 0 {
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			writeResourceJSON(w, http.StatusConflict, map[string]string{"error": "Não foi possível identificar seu cadastro."})
			return
		}
		writeEmptyJSONArray(w)
		return
	}
	if r.Method == http.MethodPatch {
		h.cancelCustomerService(w, r, customers[0].ID)
		return
	}
	if r.Method == http.MethodPost {
		fields, ok := decodeResourceFields(w, r, map[string]bool{"aparelho_id": true, "tipo": true, "problema": true, "data_agendamento": true, "observacoes": true})
		if !ok {
			return
		}
		var serviceType string
		if err := json.Unmarshal(fields["tipo"], &serviceType); err != nil || !validCustomerServiceType(serviceType) {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Selecione um tipo de serviço válido."})
			return
		}
		if raw := fields["data_agendamento"]; len(raw) > 0 && string(raw) != "null" {
			var date string
			if json.Unmarshal(raw, &date) != nil || date != "" && !validCustomerServiceDate(date) {
				writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "A data preferida é inválida."})
				return
			}
		}
		if applianceRaw := fields["aparelho_id"]; len(applianceRaw) > 0 && string(applianceRaw) != "null" {
			var applianceID string
			if json.Unmarshal(applianceRaw, &applianceID) != nil || strings.TrimSpace(applianceID) == "" {
				writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Aparelho inválido."})
				return
			}
			ownedQuery := url.Values{"select": {"id"}, "id": {"eq." + applianceID}, "cliente_id": {"eq." + customers[0].ID}, "limit": {"1"}}
			owned, err := h.Supabase.UserRequest(r.Context(), caller.Token, "/rest/v1/air_conditioners?"+ownedQuery.Encode(), supabase.RequestOptions{Method: http.MethodGet})
			var ownedAppliances []struct {
				ID string `json:"id"`
			}
			if err != nil || owned.StatusCode != http.StatusOK || json.Unmarshal(owned.Body, &ownedAppliances) != nil || len(ownedAppliances) != 1 || ownedAppliances[0].ID != applianceID {
				writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Aparelho não pertence ao seu cadastro."})
				return
			}
		}
		customerID, _ := json.Marshal(customers[0].ID)
		fields["cliente_id"], fields["status"] = customerID, json.RawMessage(`"PENDENTE"`)
		response := httptest.NewRecorder()
		forwardUserResource(response, r, h.Supabase, "/rest/v1/services", http.MethodPost, fields, "", true)
		if response.Code >= 200 && response.Code < 300 && h.Notifier != nil {
			h.Notifier.NotifyTeam(r.Context(), "Novo chamado de cliente", "Um cliente solicitou atendimento — confira a Central de Atendimento.")
		}
		for key, values := range response.Header() {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(response.Code)
		_, _ = w.Write(response.Body.Bytes())
		return
	}
	query := url.Values{"select": {"*"}, "cliente_id": {"eq." + customers[0].ID}, "order": {"data_solicitacao.desc"}}
	// D-10: paginação em vez do select único (teto silencioso de 1000).
	forwardUserResourcePaged(w, r, h.Supabase, "/rest/v1/services?"+query.Encode())
}

// cancelCustomerService lets a client cancel their own service (W-17).
// Only CANCELADO is accepted, and only for a service whose cliente_id
// matches the resolved customer. The write goes through the service
// role: the services_update RLS policy allows only admin/technician,
// so a client JWT could never update the row itself — the backend is
// the trust boundary here, and the ownership check below is what makes
// the service-role write safe.
func (h CustomerServicesHandler) cancelCustomerService(w http.ResponseWriter, r *http.Request, customerID string) {
	mutation, ok := decodeResourceMutation(w, r, map[string]bool{"status": true, "motivo_cancelamento": true})
	if !ok {
		return
	}
	if mutation.ID == "" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Atendimento não informado"})
		return
	}
	if status := strings.ToUpper(strings.TrimSpace(fieldString(mutation.Fields["status"]))); status != "CANCELADO" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "O cliente só pode cancelar o atendimento"})
		return
	}
	ownedQuery := url.Values{"select": {"id,status"}, "id": {"eq." + mutation.ID}, "cliente_id": {"eq." + customerID}, "limit": {"1"}}
	owned, err := h.Supabase.ServiceRequest(r.Context(), "/rest/v1/services?"+ownedQuery.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil || owned.StatusCode != http.StatusOK {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar o atendimento."})
		return
	}
	var rows []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(owned.Body, &rows); err != nil || len(rows) != 1 {
		writeResourceJSON(w, http.StatusNotFound, map[string]string{"error": "Atendimento não encontrado"})
		return
	}
	if strings.ToUpper(strings.TrimSpace(rows[0].Status)) == "CANCELADO" {
		writeResourceJSON(w, http.StatusConflict, map[string]string{"error": "Este atendimento já está cancelado."})
		return
	}
	body := map[string]any{
		"status": "CANCELADO", "data_cancelamento": time.Now().In(domain.SaoPauloLocation()).Format("2006-01-02"),
	}
	if reason := strings.TrimSpace(fieldString(mutation.Fields["motivo_cancelamento"])); reason != "" {
		body["motivo_cancelamento"] = reason
	}
	updated, err := h.Supabase.ServiceRequest(r.Context(), resourceByID("services", "id", mutation.ID), supabase.RequestOptions{Method: http.MethodPatch, Body: body, Prefer: "return=minimal"})
	if err != nil || updated.StatusCode < http.StatusOK || updated.StatusCode >= http.StatusMultipleChoices {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível cancelar o atendimento."})
		return
	}
	_ = whatsappqueue.CancelPendingBySource(r.Context(), h.Supabase, "servico", mutation.ID, "Atendimento cancelado pelo cliente; aviso pendente cancelado")
	if h.Notifier != nil {
		h.Notifier.NotifyTeam(r.Context(), "Atendimento cancelado pelo cliente", "Um cliente cancelou um atendimento — confira a Central de Atendimento.")
	}
	writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "mensagem": "Atendimento cancelado. Se precisar, solicite um novo atendimento pelo app."})
}

func validCustomerServiceType(serviceType string) bool {
	switch serviceType {
	case "INSTALACAO", "MANUTENCAO_PREVENTIVA", "MANUTENCAO_CORRETIVA", "LIMPEZA", "RECARGA_GAS", "AVALIACAO", "OUTRO":
		return true
	default:
		return false
	}
}

func validCustomerServiceDate(date string) bool {
	parsed, err := time.Parse("2006-01-02", date)
	return err == nil && parsed.Format("2006-01-02") == date
}

func (h AppointmentsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Supabase == nil {
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Backend não configurado"})
		return
	}
	caller, err := h.Supabase.AuthenticateCaller(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")))
	if err != nil {
		writeResourceJSON(w, http.StatusUnauthorized, map[string]string{"error": "Não autenticado"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		query := url.Values{"select": {"*"}, "order": {"data.asc"}}
		if caller.Role == domain.RoleCustomer {
			// D-03: CLIENTE só vê os agendamentos dos próprios serviços.
			customerID, ok := clientIDForList(r.Context(), w, h.Supabase, caller)
			if !ok {
				return
			}
			if customerID == "" {
				writeEmptyJSONArray(w)
				return
			}
			serviceIDs, err := clientServiceIDs(r.Context(), h.Supabase, caller, customerID)
			if err != nil {
				writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar os agendamentos."})
				return
			}
			if len(serviceIDs) == 0 {
				writeEmptyJSONArray(w)
				return
			}
			query.Set("service_id", "in.("+strings.Join(serviceIDs, ",")+")")
		}
		// D-10: paginação em vez do select único (teto silencioso de 1000).
		forwardUserResourcePaged(w, r, h.Supabase, "/rest/v1/appointments?"+query.Encode())
	case http.MethodPost:
		if !isTeamRole(caller.Role) {
			writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe pode criar agendamentos"})
			return
		}
		fields, ok := decodeResourceFields(w, r, appointmentFields)
		if !ok {
			return
		}
		if err := validateAppointmentFields(fields, true); err != nil {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if conflict, err := h.appointmentConflict(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")), fieldString(fields["data"]), fieldString(fields["hora"]), appointmentDurationMinutes(fields), ""); err != nil {
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível verificar conflitos de agenda"})
			return
		} else if conflict {
			writeResourceJSON(w, http.StatusConflict, map[string]string{"error": "Já existe um agendamento para essa data e hora"})
			return
		}
		if forwardUserResource(w, r, h.Supabase, "/rest/v1/appointments", http.MethodPost, fields, "", true) {
			syncMaintenanceAfterMutation(r.Context(), h.ScheduleMaintenance)
		}
	case http.MethodPatch, http.MethodPut:
		if !isTeamRole(caller.Role) {
			writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe pode alterar agendamentos"})
			return
		}
		mutation, ok := decodeResourceMutation(w, r, appointmentFields)
		if !ok {
			return
		}
		if mutation.ServiceID == "" {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Agendamento não informado"})
			return
		}
		if err := validateAppointmentFields(mutation.Fields, false); err != nil {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if date, hour, changed := appointmentSlotChange(mutation.Fields); changed {
			if date != "" && hour != "" {
				if conflict, err := h.appointmentConflict(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")), date, hour, appointmentDurationMinutes(mutation.Fields), mutation.ServiceID); err != nil {
					writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível verificar conflitos de agenda"})
					return
				} else if conflict {
					writeResourceJSON(w, http.StatusConflict, map[string]string{"error": "Já existe um agendamento para essa data e hora"})
					return
				}
			}
		}
		if forwardUserResource(w, r, h.Supabase, resourceByID("appointments", "service_id", mutation.ServiceID), http.MethodPatch, mutation.Fields, "", true) {
			if appointmentQueueMustBeCancelled(mutation.Fields) {
				_ = whatsappqueue.CancelPendingBySource(r.Context(), h.Supabase, "servico", mutation.ServiceID, "Agendamento alterado ou encerrado; aviso anterior cancelado")
			}
			syncMaintenanceAfterMutation(r.Context(), h.ScheduleMaintenance)
		}
	case http.MethodDelete:
		if !isTeamRole(caller.Role) {
			writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe pode excluir agendamentos"})
			return
		}
		mutation, ok := decodeResourceMutation(w, r, nil)
		if !ok {
			return
		}
		serviceID := mutation.ServiceID
		key := "service_id"
		if serviceID == "" {
			serviceID, key = mutation.ID, "id"
		}
		if serviceID == "" {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Agendamento não informado"})
			return
		}
		if forwardUserResource(w, r, h.Supabase, resourceByID("appointments", key, serviceID), http.MethodDelete, nil, "return=minimal", false) {
			_ = whatsappqueue.CancelPendingBySource(r.Context(), h.Supabase, "servico", serviceID, "Agendamento excluído; aviso pendente cancelado")
			syncMaintenanceAfterMutation(r.Context(), h.ScheduleMaintenance)
		}
	default:
		writeResourceJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
	}
}

func isTeamRole(role domain.Role) bool {
	return role == domain.RoleAdmin || role == domain.RoleTechnician
}

// writeEmptyJSONArray devolve uma lista vazia (D-03: CLIENTE sem cadastro
// ou sem serviços vê lista vazia, nunca linhas de outro cliente).
func writeEmptyJSONArray(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = io.WriteString(w, "[]")
}

// clientIDForList resolve o customers.id do chamador CLIENTE (D-03).
// Devolve ("", true) quando não há um único cadastro (lista vazia) e
// ("", false) após escrever a resposta de erro, quando a busca falhou.
func clientIDForList(ctx context.Context, w http.ResponseWriter, client *supabase.Client, caller supabase.Caller) (string, bool) {
	customerID, err := callerCustomerIDFor(ctx, client, caller)
	if err != nil {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar as solicitações."})
		return "", false
	}
	return customerID, true
}

// clientServiceIDs devolve os ids dos serviços do cliente (D-03), lidos
// com o JWT do chamador (RLS continua valendo) e com paginação (D-10).
func clientServiceIDs(ctx context.Context, client *supabase.Client, caller supabase.Caller, customerID string) ([]string, error) {
	query := url.Values{"select": {"id"}, "cliente_id": {"eq." + customerID}}
	rows, err := client.UserReadAllRows(ctx, caller.Token, "/rest/v1/services?"+query.Encode())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, raw := range rows {
		var row struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &row); err != nil || row.ID == "" {
			continue
		}
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// appointmentStatuses are the only status values the backend accepts for
// appointments (W-09). Anything else is rejected before reaching Supabase.
var appointmentStatuses = map[string]bool{
	"AGENDADO": true, "PENDENTE": true, "EM_ANDAMENTO": true,
	"CONCLUIDO": true, "CANCELADO": true,
}

func fieldString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

// validateAppointmentFields checks the date/time/status of an appointment
// before it reaches Supabase (W-09). On create every field is required;
// on update only the fields being changed are checked.
func validateAppointmentFields(fields map[string]json.RawMessage, create bool) error {
	if create {
		for _, required := range []string{"service_id", "data", "hora"} {
			if strings.TrimSpace(fieldString(fields[required])) == "" {
				return errors.New("agendamento precisa de serviço, data e hora")
			}
		}
	}
	if raw, exists := fields["data"]; exists {
		date := fieldString(raw)
		parsed, err := time.Parse("2006-01-02", date)
		if err != nil || parsed.Format("2006-01-02") != date {
			return errors.New("data do agendamento inválida (use AAAA-MM-DD)")
		}
		today := time.Now().In(domain.SaoPauloLocation()).Format("2006-01-02")
		if date < today {
			return errors.New("a data do agendamento não pode estar no passado")
		}
	}
	if raw, exists := fields["hora"]; exists {
		hour := fieldString(raw)
		parsed, err := time.Parse("15:04", hour)
		if err != nil || parsed.Format("15:04") != hour {
			return errors.New("hora do agendamento inválida (use HH:MM)")
		}
	}
	if raw, exists := fields["status"]; exists {
		status := strings.ToUpper(strings.TrimSpace(fieldString(raw)))
		if !appointmentStatuses[status] {
			return errors.New("status do agendamento inválido")
		}
	}
	if raw, exists := fields["duracao_minutos"]; exists {
		minutes, ok := parseDurationMinutes(raw)
		if !ok || minutes < 15 || minutes > 480 {
			return errors.New("duração do agendamento inválida (15 a 480 minutos)")
		}
	}
	return nil
}

// parseDurationMinutes lê a duração em minutos de um campo JSON (número
// ou string numérica). Devolve false quando o valor não é um inteiro.
func parseDurationMinutes(raw json.RawMessage) (int, bool) {
	var minutes int
	if err := json.Unmarshal(raw, &minutes); err == nil {
		return minutes, true
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return 0, false
	}
	minutes, err := strconv.Atoi(strings.TrimSpace(text))
	return minutes, err == nil
}

// appointmentDurationMinutes devolve a duração pedida nos campos (0 quando
// ausente — o padrão de 2h vale). A validação já rejeitou valores fora de
// 15–480 antes desta chamada.
func appointmentDurationMinutes(fields map[string]json.RawMessage) int {
	raw, exists := fields["duracao_minutos"]
	if !exists {
		return 0
	}
	minutes, ok := parseDurationMinutes(raw)
	if !ok {
		return 0
	}
	return minutes
}

// appointmentSlotChange reports the date/time an update is moving the
// appointment to. When only one half changes, the other half is unknown
// to this handler (it lives in the stored row) and the caller must resolve
// it; here only the fully-known case is checked.
func appointmentSlotChange(fields map[string]json.RawMessage) (date, hour string, changed bool) {
	_, dateChanged := fields["data"]
	_, hourChanged := fields["hora"]
	if !dateChanged && !hourChanged {
		return "", "", false
	}
	if dateChanged && hourChanged {
		return fieldString(fields["data"]), fieldString(fields["hora"]), true
	}
	return "", "", false
}

// appointmentConflict reports whether another appointment overlaps the
// requested slot (W-09, upgraded by W-17). Each appointment lasts its own
// duracao_minutos (migration Fase 3; linhas legadas sem a coluna usam o
// padrão de 2h), so the check compares intervals, not just exact times:
// a 10:00 appointment of 30 min blocks 10:00–10:30.
func (h AppointmentsHandler) appointmentConflict(ctx context.Context, token, date, hour string, durationMinutes int, excludeServiceID string) (bool, error) {
	newStart, err := parseAppointmentHour(hour)
	if err != nil {
		return false, err
	}
	newDuration := domain.DefaultAppointmentDuration
	if durationMinutes > 0 {
		newDuration = time.Duration(durationMinutes) * time.Minute
	}
	newEnd := newStart.Add(newDuration)
	query := url.Values{
		"select": {"service_id,hora,duracao_minutos"}, "data": {"eq." + date}, "limit": {"100"},
	}
	result, err := h.Supabase.UserRequest(ctx, token, "/rest/v1/appointments?"+query.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil {
		return false, err
	}
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		return false, errors.New("conflict check failed")
	}
	var rows []struct {
		ServiceID       string `json:"service_id"`
		Hour            string `json:"hora"`
		DurationMinutes *int   `json:"duracao_minutos"`
	}
	if err := json.Unmarshal(result.Body, &rows); err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.ServiceID == excludeServiceID {
			continue
		}
		otherStart, err := parseAppointmentHour(row.Hour)
		if err != nil {
			continue
		}
		otherDuration := domain.DefaultAppointmentDuration
		if row.DurationMinutes != nil && *row.DurationMinutes >= 15 && *row.DurationMinutes <= 480 {
			otherDuration = time.Duration(*row.DurationMinutes) * time.Minute
		}
		otherEnd := otherStart.Add(otherDuration)
		if newStart.Before(otherEnd) && otherStart.Before(newEnd) {
			return true, nil
		}
	}
	return false, nil
}

// parseAppointmentHour parses the HH:MM (or HH:MM:SS) stored for an
// appointment into a time on the zero date, for interval comparison.
func parseAppointmentHour(hour string) (time.Time, error) {
	trimmed := strings.TrimSpace(hour)
	if parsed, err := time.Parse("15:04", trimmed); err == nil {
		return parsed, nil
	}
	return time.Parse("15:04:05", trimmed)
}

// appointmentQueueMustBeCancelled mirrors serviceQueueMustBeCancelled for
// appointment fields: a date/time move or a status leaving AGENDADO
// invalidates the pending WhatsApp reminders for that service.
func appointmentQueueMustBeCancelled(fields map[string]json.RawMessage) bool {
	if _, changed := fields["data"]; changed {
		return true
	}
	if _, changed := fields["hora"]; changed {
		return true
	}
	if raw, exists := fields["status"]; exists {
		if status := strings.ToUpper(strings.TrimSpace(fieldString(raw))); status != "AGENDADO" {
			return true
		}
	}
	return false
}

func decodeResourceFields(w http.ResponseWriter, r *http.Request, allow map[string]bool) (map[string]json.RawMessage, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var fields map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&fields); err != nil || fields == nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Solicitação inválida"})
		return nil, false
	}
	fields = filterResourceFields(fields, allow)
	if len(fields) == 0 {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Nenhum campo válido foi informado"})
		return nil, false
	}
	return fields, true
}

func decodeResourceMutation(w http.ResponseWriter, r *http.Request, allow map[string]bool) (resourceMutation, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var mutation resourceMutation
	if err := json.NewDecoder(r.Body).Decode(&mutation); err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Solicitação inválida"})
		return resourceMutation{}, false
	}
	if mutation.ID == "" && mutation.ServiceID == "" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Registro não informado"})
		return resourceMutation{}, false
	}
	if allow != nil {
		mutation.Fields = filterResourceFields(mutation.Fields, allow)
		if len(mutation.Fields) == 0 {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Nenhum campo válido foi informado"})
			return resourceMutation{}, false
		}
	}
	return mutation, true
}

func filterResourceFields(fields map[string]json.RawMessage, allow map[string]bool) map[string]json.RawMessage {
	filtered := make(map[string]json.RawMessage, len(fields))
	for key, value := range fields {
		if allow[key] && len(value) != 0 {
			filtered[key] = value
		}
	}
	return filtered
}

func resourceByID(table, key, id string) string {
	query := url.Values{}
	query.Set(key, "eq."+id)
	return "/rest/v1/" + table + "?" + query.Encode()
}

func forwardUserResource(w http.ResponseWriter, r *http.Request, client *supabase.Client, path, method string, body any, prefer string, single bool) bool {
	headers := make(http.Header)
	if single {
		headers.Set("Accept", "application/vnd.pgrst.object+json")
	}
	result, err := client.UserRequest(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")), path, supabase.RequestOptions{
		Method: method, Body: body, Prefer: prefer, Headers: headers,
	})
	if err != nil {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível acessar os dados do atendimento"})
		return false
	}
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		message := "Não foi possível acessar os dados do atendimento"
		if result.StatusCode == http.StatusUnauthorized || result.StatusCode == http.StatusForbidden {
			message = "Você não tem permissão para esta operação"
		}
		writeResourceJSON(w, result.StatusCode, map[string]string{"error": message})
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(result.StatusCode)
	if len(result.Body) != 0 {
		_, _ = io.Copy(w, bytes.NewReader(result.Body))
	} else {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}
	return true
}

func serviceQueueMustBeCancelled(fields map[string]json.RawMessage) bool {
	if _, changedDate := fields["data_agendamento"]; changedDate {
		return true
	}
	if _, changedTime := fields["hora_agendamento"]; changedTime {
		return true
	}
	if rawStatus, exists := fields["status"]; exists {
		var status string
		if json.Unmarshal(rawStatus, &status) == nil && strings.ToUpper(strings.TrimSpace(status)) != "AGENDADO" {
			return true
		}
	}
	return false
}

func writeResourceJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
