package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"inovarapp/core/adapter/supabase"
)

// forwardUserResourcePaged (D-10) devolve a coleção completa ao chamador:
// percorre todas as páginas com limit+offset e ordem estável, em vez de
// confiar num único select do PostgREST (teto de 1000 linhas). Ao contrário
// de forwardUserResource, ele acumula as páginas e escreve um único array
// JSON — por isso só serve para endpoints de lista cujo resultado precisa
// ser completo (telas da equipe). O JWT do chamador é usado em todas as
// páginas, então o RLS continua valendo.
func forwardUserResourcePaged(w http.ResponseWriter, r *http.Request, client *supabase.Client, path string) bool {
	const pageSize = 500
	const maxRows = 100000
	u, err := url.Parse(path)
	if err != nil {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível acessar os dados do atendimento"})
		return false
	}
	q := u.Query()
	order := q.Get("order")
	if order == "" {
		order = "id.asc"
	} else {
		order += ",id.asc"
	}
	q.Set("order", order)
	q.Set("limit", strconv.Itoa(pageSize))
	rows := make([]json.RawMessage, 0)
	for offset := 0; ; offset += pageSize {
		q.Set("offset", strconv.Itoa(offset))
		u.RawQuery = q.Encode()
		result, err := client.UserRequest(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")), u.String(), supabase.RequestOptions{
			Method: http.MethodGet,
		})
		if err != nil || result.StatusCode != http.StatusOK {
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível acessar os dados do atendimento"})
			return false
		}
		var page []json.RawMessage
		if err := json.Unmarshal(result.Body, &page); err != nil {
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível acessar os dados do atendimento"})
			return false
		}
		rows = append(rows, page...)
		if len(page) < pageSize {
			break
		}
		if len(rows) >= maxRows {
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível acessar os dados do atendimento"})
			return false
		}
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível acessar os dados do atendimento"})
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(encoded)
	return true
}
