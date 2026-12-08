package supabase

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func pagedTestRows(n int) []map[string]any {
	rows := make([]map[string]any, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, map[string]any{"id": fmt.Sprintf("row-%04d", i), "nome": fmt.Sprintf("Cliente %04d", i)})
	}
	return rows
}

func pagedTestServer(t *testing.T, rows []map[string]any, failPage int) (*httptest.Server, *[]string) {
	t.Helper()
	var orders []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		orders = append(orders, r.URL.Query().Get("order"))
		if failPage >= 0 && offset/pagedReadPageSize == failPage {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if limit <= 0 {
			limit = pagedReadPageSize
		}
		if offset < 0 {
			offset = 0
		}
		if offset >= len(rows) {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		end := min(offset+limit, len(rows))
		encoded, err := json.Marshal(rows[offset:end])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(encoded)
	}))
	return server, &orders
}

func TestUserReadAllRowsPagesBeyondTheDefaultCap(t *testing.T) {
	rows := pagedTestRows(1200)
	server, orders := pagedTestServer(t, rows, -1)
	defer server.Close()
	client, err := New(Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	read, err := client.UserReadAllRows(t.Context(), "user-token", "/rest/v1/customers?select=id,nome")
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != len(rows) {
		t.Fatalf("rows=%d want=%d", len(read), len(rows))
	}
	var first, last map[string]any
	if json.Unmarshal(read[0], &first) != nil || json.Unmarshal(read[len(read)-1], &last) != nil || first["id"] != "row-0000" || last["id"] != "row-1199" {
		t.Fatalf("page order broken: first=%v last=%v", first, last)
	}
	// Três páginas (500+500+200): ordem estável id.asc em todas.
	if len(*orders) != 3 {
		t.Fatalf("pages=%d orders=%v", len(*orders), *orders)
	}
	for _, order := range *orders {
		if order != "id.asc" {
			t.Fatalf("order=%q want id.asc", order)
		}
	}
}

func TestUserReadAllRowsKeepsCallerOrderAndAppendsStableKey(t *testing.T) {
	rows := pagedTestRows(10)
	server, orders := pagedTestServer(t, rows, -1)
	defer server.Close()
	client, err := New(Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	read, err := client.UserReadAllRows(t.Context(), "user-token", "/rest/v1/customers?select=id,nome&order=nome.asc")
	if err != nil || len(read) != len(rows) {
		t.Fatalf("rows=%d err=%v", len(read), err)
	}
	if len(*orders) != 1 || (*orders)[0] != "nome.asc,id.asc" {
		t.Fatalf("order=%v want [nome.asc,id.asc]", *orders)
	}
}

func TestServiceReadAllRowsUsesServiceRoleAndFailsMidway(t *testing.T) {
	rows := pagedTestRows(1200)
	var authHeaders []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeaders = append(authHeaders, r.Header.Get("Authorization")+"|"+r.Header.Get("apikey"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if offset >= pagedReadPageSize {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		end := min(offset+limit, len(rows))
		encoded, _ := json.Marshal(rows[offset:end])
		_, _ = w.Write(encoded)
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "server-secret", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ServiceReadAllRows(t.Context(), "/rest/v1/customers?select=id,nome")
	if err == nil {
		t.Fatal("expected an error when a later page fails")
	}
	if len(authHeaders) != 2 || authHeaders[0] != "Bearer server-secret|server-secret" {
		t.Fatalf("service role headers=%v", authHeaders)
	}
}

func TestUserReadAllRowsRejectsNonArrayPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"not-an-array"}`)
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.UserReadAllRows(t.Context(), "user-token", "/rest/v1/customers?select=id"); err == nil {
		t.Fatal("expected an error for a non-array page")
	}
}
