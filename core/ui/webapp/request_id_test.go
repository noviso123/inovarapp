package webapp

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRequestIDMiddlewarePropagatesClientID(t *testing.T) {
	var seen string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusTeapot)
	})
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set(requestIDHeader, "req-abc-123")
	res := httptest.NewRecorder()
	requestIDMiddleware(next).ServeHTTP(res, req)
	if res.Header().Get(requestIDHeader) != "req-abc-123" {
		t.Fatalf("response header=%q", res.Header().Get(requestIDHeader))
	}
	if seen != "req-abc-123" {
		t.Fatalf("context id=%q", seen)
	}
}

func TestRequestIDMiddlewareGeneratesUUIDWhenAbsent(t *testing.T) {
	var seen string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFromContext(r.Context())
	})
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	res := httptest.NewRecorder()
	requestIDMiddleware(next).ServeHTTP(res, req)
	generated := res.Header().Get(requestIDHeader)
	if _, err := uuid.Parse(generated); err != nil {
		t.Fatalf("generated id=%q err=%v", generated, err)
	}
	if seen != generated {
		t.Fatalf("context id=%q header id=%q", seen, generated)
	}
}

func TestRequestIDMiddlewareReplacesInvalidID(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set(requestIDHeader, "bad\r\ninjected: x")
	res := httptest.NewRecorder()
	requestIDMiddleware(next).ServeHTTP(res, req)
	generated := res.Header().Get(requestIDHeader)
	if _, err := uuid.Parse(generated); err != nil {
		t.Fatalf("replaced id=%q err=%v", generated, err)
	}
	if strings.Contains(generated, "\r") || strings.Contains(generated, "\n") {
		t.Fatalf("generated id contains newline: %q", generated)
	}
}

func TestRequestIDMiddlewareGeneratesDistinctIDs(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	ids := map[string]bool{}
	for range 5 {
		res := httptest.NewRecorder()
		requestIDMiddleware(next).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/health", nil))
		id := res.Header().Get(requestIDHeader)
		if ids[id] {
			t.Fatalf("duplicate id %q", id)
		}
		ids[id] = true
	}
}

func TestRequestIDMiddlewareLogsStructuredLineWithDuration(t *testing.T) {
	var buf bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(previous) })
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/cron/alertas", nil)
	req.Header.Set(requestIDHeader, "req-log-1")
	res := httptest.NewRecorder()
	requestIDMiddleware(next).ServeHTTP(res, req)
	line := buf.String()
	for _, field := range []string{"request_id=req-log-1", "method=POST", "path=/api/cron/alertas", "status=201", "duration_ms="} {
		if !strings.Contains(line, field) {
			t.Fatalf("log line missing %q: %q", field, line)
		}
	}
}

func TestRequestIDFromContextEmptyWithoutMiddleware(t *testing.T) {
	if got := RequestIDFromContext(t.Context()); got != "" {
		t.Fatalf("id=%q, want empty outside middleware", got)
	}
}
