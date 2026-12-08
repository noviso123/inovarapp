package webapp

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Rate limit por IP da API (O-08): middleware na função Go, sem dependência
// externa. Limites por janela fixa de 1 minuto, por IP e por rota:
//   - /api/backup: 10/min — exporta/restaura o banco inteiro (6 leituras de
//     tabela por GET); a rota mais pesada e mais sensível.
//   - /api/contas: 20/min — criação de conta e reset de senha (superfície
//     de abuso: enumeração/criação em massa).
//   - demais /api/*: 120/min.
//   - isentos: /api/health, /api/version (observabilidade barata) e
//     /api/cron/* (chamadas autenticadas por secret do pg_cron/Vercel,
//     poucas por dia — limitar aqui quebraria o cron).
//
// Limitação conhecida: o estado é em memória, por instância serverless.
// Com N instâncias concorrentes o limite efetivo é N× o configurado —
// suficiente contra abuso acidental e loops, mas não substitui o WAF da
// Vercel (rate limiting por IP no painel, plano Pro) para bloqueio global.
// O limiter vive em variável de pacote para sobreviver entre invocações
// da mesma instância: NewAPIHandler() é construído por request (ver O-02),
// então um limiter criado dentro dele nasceria zerado a cada request.
type rateLimitConfig struct {
	BackupPerMinute   int
	AccountsPerMinute int
	DefaultPerMinute  int
}

var defaultAPIRateLimits = rateLimitConfig{
	BackupPerMinute:   10,
	AccountsPerMinute: 20,
	DefaultPerMinute:  120,
}

// apiRateLimiter é o limiter da API em produção/servidor local.
var apiRateLimiter = newIPRateLimiter(defaultAPIRateLimits)

type rateBucket struct {
	count       int
	windowStart time.Time
}

type ipRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
	config  rateLimitConfig
	now     func() time.Time
}

func newIPRateLimiter(config rateLimitConfig) *ipRateLimiter {
	return &ipRateLimiter{
		buckets: make(map[string]*rateBucket),
		config:  config,
		now:     time.Now,
	}
}

// limitForRoute devolve o limite da rota e se ela é isenta.
func (l *ipRateLimiter) limitForRoute(path string) (limit int, exempt bool) {
	switch {
	case path == "/api/health" || path == "/api/version":
		return 0, true
	case strings.HasPrefix(path, "/api/cron/"):
		return 0, true
	case path == "/api/backup":
		return l.config.BackupPerMinute, false
	case path == "/api/contas":
		return l.config.AccountsPerMinute, false
	default:
		return l.config.DefaultPerMinute, false
	}
}

// allow consome um token do IP para a rota. Janela fixa de 1 minuto; o
// balde é por (IP, rota), então o teto de cada rota prioritária (/api/backup
// 10/min, /api/contas 20/min) vale sozinho, sem depender do tráfego das
// outras rotas.
func (l *ipRateLimiter) allow(ip, path string) bool {
	limit, exempt := l.limitForRoute(path)
	if exempt {
		return true
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 1024 {
		for key, bucket := range l.buckets {
			if now.Sub(bucket.windowStart) > 2*time.Minute {
				delete(l.buckets, key)
			}
		}
	}
	bucket, ok := l.buckets[ip+"\x00"+path]
	if !ok || now.Sub(bucket.windowStart) >= time.Minute {
		l.buckets[ip+"\x00"+path] = &rateBucket{count: 1, windowStart: now}
		return true
	}
	if bucket.count >= limit {
		return false
	}
	bucket.count++
	return true
}

// rateLimitAPIMiddleware limita só /api/* (o resto — shell, /downloads —
// passa direto). Fica DENTRO do CORS: o preflight OPTIONS já é respondido
// pelo mobileCORSMiddleware e não deve consumir o orçamento da rota.
func rateLimitAPIMiddleware(next http.Handler, limiter *ipRateLimiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if !limiter.allow(clientIP(r), r.URL.Path) {
			w.Header().Set("Retry-After", "60")
			writeAPIJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Muitas requisições; tente novamente em instantes"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP extrai o IP do cliente: a Vercel preenche X-Forwarded-For com o
// IP real na primeira posição; sem ele, X-Real-IP; por último, RemoteAddr.
func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if ip, _, ok := strings.Cut(forwarded, ","); ok {
			return strings.TrimSpace(ip)
		}
		return strings.TrimSpace(forwarded)
	}
	if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
		return real
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
