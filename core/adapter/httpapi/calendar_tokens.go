package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// CalendarFeedTokensHandler manages per-user calendar-feed subscriptions
// (P1-2). Each team member has their own token, valid for
// supabase.CalendarFeedTokenValidityDays, and can generate a new one
// (rotating revokes the previous link immediately) or revoke one.
//
//   - GET  /api/calendario-ics/token            lists the caller's tokens
//   - POST /api/calendario-ics/token {"acao":"gerar"|"rotacionar"}
//     creates a fresh token for the caller, revoking their previous ones
//   - POST /api/calendario-ics/token {"acao":"revogar","id":"ct_..."}
//     revokes one token (admins may revoke any token)
//
// Only the team (ADMIN/TECNICO) may use it; customers get 403. The full
// token value is returned only to its authenticated owner, so they can copy
// the subscription link into Google Agenda, Apple, or Outlook.
type CalendarFeedTokensHandler struct {
	Supabase *supabase.Client
}

type calendarFeedTokenView struct {
	ID        string `json:"id"`
	Label     string `json:"rotulo,omitempty"`
	Token     string `json:"token,omitempty"`
	CreatedAt string `json:"criado_em"`
	ExpiresAt string `json:"expira_em"`
	Revoked   bool   `json:"revogado"`
	Active    bool   `json:"ativo"`
}

type calendarFeedTokensResponse struct {
	OK     bool                    `json:"ok"`
	Tokens []calendarFeedTokenView `json:"tokens,omitempty"`
	Error  string                  `json:"error,omitempty"`
}

type calendarFeedTokenAction struct {
	Action string `json:"acao"`
	ID     string `json:"id"`
	Label  string `json:"rotulo"`
}

func (h CalendarFeedTokensHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeCalendarFeedTokensJSON(w, http.StatusMethodNotAllowed, calendarFeedTokensResponse{Error: "Método não permitido"})
		return
	}
	if h.Supabase == nil {
		writeCalendarFeedTokensJSON(w, http.StatusInternalServerError, calendarFeedTokensResponse{Error: "Backend não configurado"})
		return
	}
	caller, err := h.Supabase.AuthenticateCaller(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")))
	if err != nil {
		writeCalendarFeedTokensJSON(w, http.StatusUnauthorized, calendarFeedTokensResponse{Error: "Não autenticado"})
		return
	}
	if caller.Role == domain.RoleCustomer {
		writeCalendarFeedTokensJSON(w, http.StatusForbidden, calendarFeedTokensResponse{Error: "Somente a equipe Inovar gerencia o feed de calendário"})
		return
	}
	if r.Method == http.MethodGet {
		h.list(w, r, caller)
		return
	}
	h.act(w, r, caller)
}

func (h CalendarFeedTokensHandler) list(w http.ResponseWriter, r *http.Request, caller supabase.Caller) {
	tokens, err := h.Supabase.ListCalendarFeedTokens(r.Context(), caller.UserID)
	if err != nil {
		writeCalendarFeedTokensJSON(w, http.StatusInternalServerError, calendarFeedTokensResponse{Error: "Não foi possível carregar os links do calendário."})
		return
	}
	writeCalendarFeedTokensJSON(w, http.StatusOK, calendarFeedTokensResponse{OK: true, Tokens: calendarFeedTokenViews(tokens, time.Now())})
}

func (h CalendarFeedTokensHandler) act(w http.ResponseWriter, r *http.Request, caller supabase.Caller) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var action calendarFeedTokenAction
	if err := json.NewDecoder(r.Body).Decode(&action); err != nil || action.Action == "" {
		writeCalendarFeedTokensJSON(w, http.StatusBadRequest, calendarFeedTokensResponse{Error: "Solicitação inválida"})
		return
	}
	switch strings.ToLower(strings.TrimSpace(action.Action)) {
	case "gerar", "rotacionar":
		created, err := h.Supabase.RotateCalendarFeedToken(r.Context(), caller.UserID, action.Label, time.Now())
		if err != nil {
			writeCalendarFeedTokensJSON(w, http.StatusInternalServerError, calendarFeedTokensResponse{Error: "Não foi possível gerar o link do calendário."})
			return
		}
		tokens, err := h.Supabase.ListCalendarFeedTokens(r.Context(), caller.UserID)
		if err != nil {
			writeCalendarFeedTokensJSON(w, http.StatusOK, calendarFeedTokensResponse{OK: true, Tokens: calendarFeedTokenViews([]supabase.CalendarFeedToken{created}, time.Now())})
			return
		}
		writeCalendarFeedTokensJSON(w, http.StatusOK, calendarFeedTokensResponse{OK: true, Tokens: calendarFeedTokenViews(tokens, time.Now())})
	case "revogar":
		if strings.TrimSpace(action.ID) == "" {
			writeCalendarFeedTokensJSON(w, http.StatusBadRequest, calendarFeedTokensResponse{Error: "Informe o link a revogar"})
			return
		}
		if err := h.Supabase.RevokeCalendarFeedToken(r.Context(), caller.UserID, action.ID, caller.Role == domain.RoleAdmin); err != nil {
			if errors.Is(err, supabase.ErrCalendarFeedNotFound) {
				writeCalendarFeedTokensJSON(w, http.StatusNotFound, calendarFeedTokensResponse{Error: "Link do calendário não encontrado"})
				return
			}
			writeCalendarFeedTokensJSON(w, http.StatusInternalServerError, calendarFeedTokensResponse{Error: "Não foi possível revogar o link do calendário."})
			return
		}
		tokens, err := h.Supabase.ListCalendarFeedTokens(r.Context(), caller.UserID)
		if err != nil {
			writeCalendarFeedTokensJSON(w, http.StatusOK, calendarFeedTokensResponse{OK: true})
			return
		}
		writeCalendarFeedTokensJSON(w, http.StatusOK, calendarFeedTokensResponse{OK: true, Tokens: calendarFeedTokenViews(tokens, time.Now())})
	default:
		writeCalendarFeedTokensJSON(w, http.StatusBadRequest, calendarFeedTokensResponse{Error: "Ação desconhecida"})
	}
}

func calendarFeedTokenViews(tokens []supabase.CalendarFeedToken, now time.Time) []calendarFeedTokenView {
	views := make([]calendarFeedTokenView, 0, len(tokens))
	for _, token := range tokens {
		views = append(views, calendarFeedTokenView{
			ID:        token.ID,
			Label:     token.Label,
			Token:     token.Token,
			CreatedAt: token.CreatedAt,
			ExpiresAt: token.ExpiresAt,
			Revoked:   token.Revoked,
			Active:    token.IsActive(now),
		})
	}
	return views
}

func writeCalendarFeedTokensJSON(w http.ResponseWriter, status int, response calendarFeedTokensResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
