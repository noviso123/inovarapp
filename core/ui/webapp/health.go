package webapp

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// Sondas de saúde do /api/health (O-27). Estados:
//   - "disabled": integração não configurada (sem env);
//   - "configured": configurada, sem sonda de rede (cron: não há como
//     verificar os jobs pg_cron a partir daqui);
//   - "ok": sonda de rede respondeu 2xx;
//   - "unreachable": configurada mas a sonda falhou ou não respondeu 2xx.
//
// As sondas têm timeout curto (2 s) e rodam em paralelo; o /api/health
// nunca trava por causa de uma integração fora do ar. Nenhuma sonda envia
// credenciais: o /auth/v1/health do Supabase e o /healthz do serviço de
// WhatsApp são públicos.
var healthProbeClient = &http.Client{Timeout: 2 * time.Second}

func probeHealthURL(url string) bool {
	if strings.TrimSpace(url) == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	response, err := healthProbeClient.Do(request)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}

func healthDatabaseStatus() string {
	base := strings.TrimRight(configuredValue("SUPABASE_URL", "VITE_SUPABASE_URL"), "/")
	if base == "" {
		return "disabled"
	}
	if probeHealthURL(base + "/auth/v1/health") {
		return "ok"
	}
	return "unreachable"
}

func healthWhatsAppStatus() string {
	base := strings.TrimRight(serverWhatsAppConfig().ProprioURL, "/")
	if base == "" {
		return "disabled"
	}
	if probeHealthURL(base + "/healthz") {
		return "ok"
	}
	return "unreachable"
}

func healthCronStatus() string {
	if configuredValue("CRON_SECRET") == "" {
		return "disabled"
	}
	return "configured"
}
