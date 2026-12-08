package webapp

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// O-24: log estruturado mínimo central. Todos os handlers críticos
// (cron /api/cron/*, WhatsApp, backup, e-mail e PDFs) passam por este
// middleware, então uma linha por requisição — com request_id, método,
// caminho, status e duração — já cobre a correlação de ponta a ponta sem
// espalhar log.Printf por cada handler. Os handlers que precisam de
// detalhe de falha mantêm o seu próprio log (O-22) com o mesmo formato
// chave=valor. Log de detalhe dentro de alertcron, cmd/cron e
// core/adapter/pdf está fora do escopo desta worktree (ver relatório).
//
// O middleware lê o X-Request-Id enviado pelo cliente (quando houver) e,
// na falta dele, gera um UUID v4. O id vai para o cabeçalho da resposta
// (para o cliente correlacionar) e para o contexto da requisição (para os
// handlers incluírem nos seus logs via RequestIDFromContext). Cada
// requisição gera uma linha de log com método, caminho, status e id — o
// ponto de correlação único entre o log do servidor e o erro que o
// cliente reporta.
//
// O id é aceito do cliente porque é só um correlacionador opaco, não um
// segredo: o servidor nunca confia nele para autorização nem o devolve
// para outro fim. Valores inválidos (em branco ou com quebra de linha)
// são descartados e substituídos por um UUID gerado.
const requestIDHeader = "X-Request-Id"

type requestIDContextKey struct{}

// RequestIDFromContext devolve o X-Request-Id da requisição, ou "" quando
// o handler roda fora do middleware (ex.: testes unitários diretos).
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

type statusRecordingWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusRecordingWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get(requestIDHeader))
		if id == "" || strings.ContainsAny(id, "\r\n") {
			id = uuid.NewString()
		}
		w.Header().Set(requestIDHeader, id)
		ctx := context.WithValue(r.Context(), requestIDContextKey{}, id)
		recorder := &statusRecordingWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(recorder, r.WithContext(ctx))
		log.Printf("request_id=%s method=%s path=%s status=%d duration_ms=%d", id, r.Method, r.URL.Path, recorder.status, time.Since(start).Milliseconds())
	})
}
