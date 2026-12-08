package supabase

import (
	"context"
	"encoding/json"
	"net/url"
)

// ListTeamProfileIDs returns only administrator and technician profile IDs for
// server-side fan-out after an authenticated customer action.
func (c *Client) ListTeamProfileIDs(ctx context.Context) ([]string, error) {
	query := url.Values{"select": {"id"}, "tipo": {"in.(ADMIN,TECNICO)"}}
	// D-10: percorre todas as páginas em vez de um único select (o teto
	// de 1000 do PostgREST cortaria a equipe em silêncio).
	raw, err := c.ServiceReadAllRows(ctx, "/rest/v1/profiles?"+query.Encode())
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var profiles []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(encoded, &profiles); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(profiles))
	for _, profile := range profiles {
		if profile.ID != "" {
			ids = append(ids, profile.ID)
		}
	}
	return ids, nil
}
