package supabase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"inovarapp/core/domain"
)

var ErrCalendarFeedNotFound = errors.New("calendar feed not found")

const calendarFeedConfigPath = "/storage/v1/object/documentos-inovar/config/tecnico.json"

// calendarFeedConfig is the subset of config/tecnico.json the feed trusts.
// Only per-user tokens in calendario_tokens authenticate the feed (P1-2).
// The legacy single calendario_token string is deliberately NOT decoded:
// links built with it stopped working and their owners must generate a new
// per-user link in Configurações.
type calendarFeedConfig struct {
	Tokens []CalendarFeedToken `json:"calendario_tokens"`
}

type calendarFeedService struct {
	ID            string `json:"id"`
	Type          string `json:"tipo"`
	Description   string `json:"descricao"`
	Status        string `json:"status"`
	ScheduledDate string `json:"data_agendamento"`
	ScheduledTime string `json:"hora_agendamento"`
	ClientID      string `json:"cliente_id"`
}

// calendarFeedCustomer carries the minimum the feed needs: the client name,
// so the technician can tell appointments apart in the calendar. Address,
// neighborhood, city, and WhatsApp are NOT fetched and never leave the
// server through this feed (P1-2).
type calendarFeedCustomer struct {
	ID   string `json:"id"`
	Name string `json:"nome"`
}

// CalendarFeedICS reads the existing server configuration and scheduled
// records using service-role access only after validating a per-user
// subscription token. The token must be active: not revoked and not expired.
// Every successful access is logged (token id and user id only, never the
// token value) so a leaked link leaves a trace.
func (c *Client) CalendarFeedICS(ctx context.Context, token string, generatedAt time.Time) (string, error) {
	configResult, err := c.ServiceRequest(ctx, calendarFeedConfigPath, RequestOptions{Method: http.MethodGet})
	if err != nil {
		return "", err
	}
	if configResult.StatusCode < http.StatusOK || configResult.StatusCode >= http.StatusMultipleChoices {
		return "", ErrCalendarFeedNotFound
	}
	var config calendarFeedConfig
	if json.Unmarshal(configResult.Body, &config) != nil {
		return "", ErrCalendarFeedNotFound
	}
	matched, ok := findValidCalendarFeedToken(config.Tokens, token, time.Now())
	if !ok {
		return "", ErrCalendarFeedNotFound
	}

	// D-10: o feed percorre todas as páginas (limit+offset com ordem
	// estável) em vez de confiar num único select — o limit=500 arbitrário
	// anterior truncava a agenda em silêncio acima de 500 serviços, e a
	// leitura de clientes não tinha limite algum (teto de 1000 do PostgREST).
	servicesRaw, err := c.ServiceReadAllRows(ctx, calendarFeedServicesPath())
	if err != nil {
		return "", err
	}
	var services []calendarFeedService
	if encoded, err := json.Marshal(servicesRaw); err == nil {
		_ = json.Unmarshal(encoded, &services)
	}

	customersRaw, err := c.ServiceReadAllRows(ctx, "/rest/v1/customers?select=id,nome")
	if err != nil {
		return "", err
	}
	var customers []calendarFeedCustomer
	if encoded, err := json.Marshal(customersRaw); err == nil {
		_ = json.Unmarshal(encoded, &customers)
	}
	customersByID := make(map[string]calendarFeedCustomer, len(customers))
	for _, customer := range customers {
		customersByID[customer.ID] = customer
	}

	// W-17: a duração por agendamento (appointments.duracao_minutos,
	// migration Fase 3) define o fim do evento; sem ela vale o padrão 2h.
	durationsByService := calendarFeedAppointmentDurations(ctx, c)

	events := make([]domain.CalendarEvent, 0, len(services))
	for _, service := range services {
		start, ok := calendarFeedStart(service.ScheduledDate, service.ScheduledTime)
		if !ok {
			continue
		}
		customer := customersByID[service.ClientID]
		summary := service.Description
		if summary == "" {
			summary = service.Type
		}
		if summary == "" {
			summary = "Atendimento"
		}
		summary = strings.ReplaceAll(summary, "_", " ") + " — "
		if customer.Name == "" {
			summary += "Cliente"
		} else {
			summary += customer.Name
		}
		// No service value, no client contact, no address: the calendar only
		// needs when, what, and for whom. Value, WhatsApp, and the address
		// stay in the app, where the technician already sees them.
		description := fmt.Sprintf("Serviço Inovar Refrigeração (%s).", service.Status)
		duration := domain.DefaultAppointmentDuration
		if minutes, ok := durationsByService[service.ID]; ok {
			duration = time.Duration(minutes) * time.Minute
		}
		events = append(events, domain.CalendarEvent{
			UID:         "inovar-" + service.ID + "@inovarapp",
			Summary:     summary,
			Description: description,
			Start:       start,
			End:         start.Add(duration),
		})
	}
	log.Printf("calendar feed access: token_id=%s user_id=%s events=%d", matched.ID, matched.UserID, len(events))
	return domain.FormatCalendarFeed(events, generatedAt), nil
}

// ServeCalendarFeed preserves the public GET endpoint, response type, and
// subscription behavior while keeping privileged credentials on the server.
func (c *Client) ServeCalendarFeed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	if r.Method != http.MethodGet {
		writeCalendarFeedError(w, http.StatusMethodNotAllowed, "Método não permitido")
		return
	}
	ics, err := c.CalendarFeedICS(r.Context(), r.URL.Query().Get("token"), time.Now())
	if errors.Is(err, ErrCalendarFeedNotFound) {
		writeCalendarFeedError(w, http.StatusNotFound, "Feed de calendário não encontrado ou token inválido")
		return
	}
	if err != nil {
		writeCalendarFeedError(w, http.StatusInternalServerError, "Não foi possível carregar o calendário")
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="inovar-agenda.ics"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(ics))
}

func calendarFeedServicesPath() string {
	query := url.Values{}
	query.Set("status", `in.("AGENDADO","EM_ANDAMENTO")`)
	query.Set("data_agendamento", "not.is.null")
	query.Set("select", "id,tipo,descricao,status,data_agendamento,hora_agendamento,cliente_id")
	query.Set("order", "data_agendamento.asc")
	// Sem limit aqui: ServiceReadAllRows pagina com limit=500 por página
	// (D-10) — o limit=500 fixo anterior truncava a agenda.
	return "/rest/v1/services?" + query.Encode()
}

// calendarFeedAppointmentDurations lê a duração por agendamento (W-17) e
// devolve minutos por service_id. Falha de leitura ou valor fora de 15–480
// não quebra o feed: o serviço fica com a duração padrão de 2h.
func calendarFeedAppointmentDurations(ctx context.Context, c *Client) map[string]int {
	durations := map[string]int{}
	rows, err := c.ServiceReadAllRows(ctx, "/rest/v1/appointments?select=service_id,duracao_minutos")
	if err != nil {
		return durations
	}
	var appointments []struct {
		ServiceID       string `json:"service_id"`
		DurationMinutes *int   `json:"duracao_minutos"`
	}
	if encoded, err := json.Marshal(rows); err == nil {
		_ = json.Unmarshal(encoded, &appointments)
	}
	for _, appointment := range appointments {
		if appointment.ServiceID == "" || appointment.DurationMinutes == nil {
			continue
		}
		if *appointment.DurationMinutes >= 15 && *appointment.DurationMinutes <= 480 {
			durations[appointment.ServiceID] = *appointment.DurationMinutes
		}
	}
	return durations
}

func calendarFeedStart(dateValue, timeValue string) (time.Time, bool) {
	dateValue = strings.TrimSpace(dateValue)
	if len(dateValue) > len("2006-01-02") {
		dateValue = dateValue[:len("2006-01-02")]
	}
	date, err := time.Parse("2006-01-02", dateValue)
	if err != nil {
		return time.Time{}, false
	}
	hour, minute := 9, 0
	if timeValue != "" {
		parts := strings.Split(timeValue, ":")
		if len(parts) > 0 {
			if parsed, parseErr := strconv.Atoi(parts[0]); parseErr == nil {
				hour = parsed
			}
		}
		if len(parts) > 1 {
			if parsed, parseErr := strconv.Atoi(parts[1]); parseErr == nil {
				minute = parsed
			}
		}
	}
	brt := domain.SaoPauloLocation()
	return time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, brt), true
}

func writeCalendarFeedError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
