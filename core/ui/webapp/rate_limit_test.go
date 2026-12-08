package webapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIPRateLimiterEnforcesPerRouteBudgets(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	limiter := newIPRateLimiter(rateLimitConfig{BackupPerMinute: 2, AccountsPerMinute: 3, DefaultPerMinute: 5})
	limiter.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if !limiter.allow("203.0.113.7", "/api/backup") {
			t.Fatalf("backup request %d denied, want allowed (limit 2)", i+1)
		}
	}
	if limiter.allow("203.0.113.7", "/api/backup") {
		t.Error("3rd backup request allowed, want denied (limit 2/min)")
	}
	// O teto é por (IP, rota): outro IP e outra rota têm orçamento próprio.
	if !limiter.allow("203.0.113.8", "/api/backup") {
		t.Error("backup from another IP denied, want allowed")
	}
	if !limiter.allow("203.0.113.7", "/api/contas") {
		t.Error("contas from the same IP denied, want allowed (own budget)")
	}
	// Janela nova zera o contador.
	limiter.now = func() time.Time { return now.Add(61 * time.Second) }
	if !limiter.allow("203.0.113.7", "/api/backup") {
		t.Error("backup in a new window denied, want allowed")
	}
}

func TestIPRateLimiterExemptsHealthVersionAndCron(t *testing.T) {
	limiter := newIPRateLimiter(rateLimitConfig{BackupPerMinute: 1, AccountsPerMinute: 1, DefaultPerMinute: 1})
	for _, path := range []string{"/api/health", "/api/version", "/api/cron/alertas", "/api/cron/whatsapp-fila"} {
		for i := 0; i < 50; i++ {
			if !limiter.allow("203.0.113.7", path) {
				t.Fatalf("%s request %d denied, want exempt", path, i+1)
			}
		}
	}
}

func TestClientIPPrefersForwardedFor(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/backup", nil)
	request.Header.Set("X-Forwarded-For", "203.0.113.7, 198.51.100.1, 192.0.2.1")
	request.RemoteAddr = "192.0.2.99:1234"
	if got := clientIP(request); got != "203.0.113.7" {
		t.Fatalf("client IP=%q, want first X-Forwarded-For entry", got)
	}
	request.Header.Del("X-Forwarded-For")
	request.Header.Set("X-Real-IP", "198.51.100.2")
	if got := clientIP(request); got != "198.51.100.2" {
		t.Fatalf("client IP=%q, want X-Real-IP", got)
	}
	request.Header.Del("X-Real-IP")
	if got := clientIP(request); got != "192.0.2.99" {
		t.Fatalf("client IP=%q, want RemoteAddr host", got)
	}
}

func TestRateLimitMiddlewareReturns429WithRetryAfter(t *testing.T) {
	limiter := newIPRateLimiter(rateLimitConfig{BackupPerMinute: 1, AccountsPerMinute: 1, DefaultPerMinute: 1})
	limiter.now = func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) }
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAPIJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	handler := rateLimitAPIMiddleware(backend, limiter)

	// 1ª passa; 2ª no mesmo minuto vira 429 com Retry-After e JSON.
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		request := httptest.NewRequest(http.MethodGet, "/api/backup", nil)
		request.Header.Set("X-Forwarded-For", "203.0.113.7")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("request %d status=%d, want %d", i+1, response.Code, want)
		}
		if want == http.StatusTooManyRequests {
			if response.Header().Get("Retry-After") != "60" {
				t.Errorf("Retry-After=%q, want 60", response.Header().Get("Retry-After"))
			}
			if !strings.Contains(response.Body.String(), "Muitas requisições") {
				t.Errorf("429 body=%q, want generic rate limit message", response.Body.String())
			}
		}
	}
	// Rotas fora de /api/* não são limitadas.
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("X-Forwarded-For", "203.0.113.7")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("non-API request status=%d, want 200", response.Code)
	}
}
