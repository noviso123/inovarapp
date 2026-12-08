package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"inovarapp/core/adapter/supabase"
)

func TestForwardUserResourcePagedCombinesEveryPage(t *testing.T) {
	rows := make([]map[string]any, 0, 1200)
	for i := 0; i < 1200; i++ {
		rows = append(rows, map[string]any{"id": fmt.Sprintf("svc-%04d", i)})
	}
	var orders []string
	var pages int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-token" {
			t.Errorf("page request did not use the caller token: %q", r.Header.Get("Authorization"))
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		orders = append(orders, r.URL.Query().Get("order"))
		pages++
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
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/historico?origem=services", nil)
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	ok := forwardUserResourcePaged(response, request, client, "/rest/v1/services?select=id&order=data_solicitacao.desc")
	if !ok || response.Code != http.StatusOK {
		t.Fatalf("ok=%v status=%d body=%s", ok, response.Code, response.Body.String())
	}
	var combined []map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &combined); err != nil || len(combined) != len(rows) {
		t.Fatalf("combined=%d want=%d err=%v", len(combined), len(rows), err)
	}
	if combined[0]["id"] != "svc-0000" || combined[len(combined)-1]["id"] != "svc-1199" {
		t.Fatalf("page order broken: first=%v last=%v", combined[0], combined[len(combined)-1])
	}
	if pages != 3 {
		t.Fatalf("pages=%d want 3", pages)
	}
	for _, order := range orders {
		if order != "data_solicitacao.desc,id.asc" {
			t.Fatalf("order=%q want data_solicitacao.desc,id.asc", order)
		}
	}
}

func TestForwardUserResourcePagedFailsClosedOnPageError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if offset > 0 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		rows := make([]map[string]any, 0, 500)
		for i := 0; i < 500; i++ {
			rows = append(rows, map[string]any{"id": fmt.Sprintf("svc-%04d", i)})
		}
		encoded, _ := json.Marshal(rows)
		_, _ = w.Write(encoded)
	}))
	defer server.Close()
	client, err := supabase.New(supabase.Config{URL: server.URL, AnonKey: "anon", ServiceRoleKey: "service", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/historico", nil)
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	if ok := forwardUserResourcePaged(response, request, client, "/rest/v1/service_history?select=id"); ok || response.Code != http.StatusBadGateway {
		t.Fatalf("ok=%v status=%d body=%s", ok, response.Code, response.Body.String())
	}
}
