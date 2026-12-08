package supabase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Paged reads (D-10): PostgREST devolve no máximo 1000 linhas por
// requisição quando não há `limit` — sem paginação, leituras de exportação,
// cron e feed perdiam linhas em silêncio acima do teto. Estes helpers
// percorrem a coleção com limit+offset e ordem estável, como o readAllRows
// do alertcron e do backup, e valem para qualquer tabela com coluna `id`
// (todas as tabelas do app têm PK `id`).
//
// O teto de 100 mil linhas segue o do backup (backup.go): acima disso a
// leitura falha em vez de acumular memória sem limite.

const pagedReadPageSize = 500
const pagedReadMaxRows = 100000

// UserReadAllRows reads every page of a collection with the caller's JWT,
// so RLS stays in force. Use it for application reads (portal, telas,
// sincronização) instead of a single UserRequest without limit.
func (c *Client) UserReadAllRows(ctx context.Context, token, path string) ([]json.RawMessage, error) {
	return c.readAllRowsPaged(ctx, path, func(ctx context.Context, page string) (Result, error) {
		return c.UserRequest(ctx, token, page, RequestOptions{Method: http.MethodGet})
	})
}

// ServiceReadAllRows reads every page of a collection with the service
// role. Call it only after the authorization decision of the use case,
// like any other ServiceRequest.
func (c *Client) ServiceReadAllRows(ctx context.Context, path string) ([]json.RawMessage, error) {
	return c.readAllRowsPaged(ctx, path, func(ctx context.Context, page string) (Result, error) {
		return c.ServiceRequest(ctx, page, RequestOptions{Method: http.MethodGet})
	})
}

func (c *Client) readAllRowsPaged(ctx context.Context, path string, read func(context.Context, string) (Result, error)) ([]json.RawMessage, error) {
	u, err := url.Parse(path)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	order := q.Get("order")
	if order == "" {
		order = "id.asc"
	} else {
		order += ",id.asc"
	}
	q.Set("order", order)
	q.Set("limit", strconv.Itoa(pagedReadPageSize))
	rows := make([]json.RawMessage, 0)
	for offset := 0; ; offset += pagedReadPageSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q.Set("offset", strconv.Itoa(offset))
		u.RawQuery = q.Encode()
		result, err := read(ctx, u.String())
		if err != nil {
			return nil, err
		}
		if result.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("paged Supabase read returned status %d", result.StatusCode)
		}
		var page []json.RawMessage
		if err := json.Unmarshal(result.Body, &page); err != nil {
			return nil, fmt.Errorf("invalid paged Supabase response: %w", err)
		}
		rows = append(rows, page...)
		if len(page) < pagedReadPageSize {
			return rows, nil
		}
		if len(rows) >= pagedReadMaxRows {
			return nil, errors.New("paged Supabase read exceeded the row limit")
		}
	}
}
