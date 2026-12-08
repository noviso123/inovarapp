package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/whatsapp"
	"inovarapp/core/adapter/whatsappqueue"
)

type WhatsAppHandler struct {
	Supabase *supabase.Client
	Sender   whatsapp.Sender
	Defaults whatsapp.Config
	HTTP     whatsapp.HTTPDoer
	// Direct is the serverless whatsmeow sender (Fase 3, W-01), when
	// WHATSAPP_DB_DSN is configured. It shares the instance used by the
	// queue drain. When set, status/health use a session resume instead
	// of the Render HTTP API, and pairing actions are refused with an
	// explanation: pairing needs a live connection and does not fit a
	// serverless invocation.
	Direct whatsapp.MessageSender
}

type whatsappRequest struct {
	Action           string     `json:"acao"`
	Text             string     `json:"texto"`
	DocumentURL      string     `json:"documento_url"`
	DocumentName     string     `json:"documento_nome"`
	Mode             string     `json:"modo"`
	Phone            string     `json:"telefone"`
	EventType        string     `json:"evento"`
	IdempotencyKey   string     `json:"idempotencia"`
	SourceEntityType string     `json:"origem_tipo"`
	SourceEntityID   string     `json:"origem_id"`
	ScheduledAt      *time.Time `json:"agendado_para"`
	ExpiresAt        *time.Time `json:"expira_em"`
}

func (h WhatsAppHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeResourceJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
		return
	}
	if h.Supabase == nil {
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Backend não configurado"})
		return
	}
	caller, err := h.Supabase.AuthenticateCaller(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")))
	if err != nil {
		writeResourceJSON(w, http.StatusUnauthorized, map[string]string{"error": "Não autenticado"})
		return
	}
	if !isTeamRole(caller.Role) {
		writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe Inovar"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var input whatsappRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Solicitação inválida"})
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Envie somente um objeto JSON válido"})
		return
	}
	if input.Action != "enviar" && input.Action != "status" && input.Action != "conectar" && input.Action != "desconectar" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Ação inválida"})
		return
	}
	config := h.loadConfig(r.Context())
	switch input.Action {
	case "status":
		h.status(w, r, config)
		return
	case "conectar":
		h.connect(w, r, config, input.Phone)
		return
	case "desconectar":
		h.disconnect(w, r, config, input.Mode)
		return
	}
	if strings.TrimSpace(input.Phone) == "" || strings.TrimSpace(input.Text) == "" && strings.TrimSpace(input.DocumentURL) == "" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe telefone e (texto ou documento_url)"})
		return
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	if key == "" {
		key = "manual:" + uuid.NewString()
	}
	eventType := strings.TrimSpace(input.EventType)
	if eventType == "" {
		eventType = "mensagem_equipe"
	}
	// W-13: o envio manual define expiração (24h) e sensibilidade
	// conforme o evento. Sem isso a mensagem ficava sem prazo na
	// fila (o default do Enqueue cobre, mas o contrato é daqui) e
	// com o texto visível no preview mesmo carregando senha.
	expires := input.ExpiresAt
	if expires == nil {
		base := timeValue(input.ScheduledAt)
		if base.IsZero() {
			base = time.Now().UTC()
		}
		deadline := base.Add(24 * time.Hour)
		expires = &deadline
	}
	if err := whatsappqueue.Enqueue(r.Context(), h.Supabase, whatsappqueue.EnqueueInput{
		IdempotencyKey: key, EventType: eventType, RecipientPhone: input.Phone, MessageText: input.Text,
		DocumentURL: input.DocumentURL, DocumentName: input.DocumentName, ScheduledAt: timeValue(input.ScheduledAt),
		ExpiresAt: expires, Sensitive: sensitiveWhatsAppEvent(eventType), SourceEntityType: input.SourceEntityType, SourceEntityID: input.SourceEntityID,
	}); err != nil {
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "A mensagem não foi enfileirada. Verifique a migração da fila e a configuração do Supabase."})
		return
	}
	configured := strings.TrimSpace(config.ProprioURL) != "" && strings.TrimSpace(config.ProprioToken) != "" && strings.TrimSpace(config.ProprioSession) != ""
	writeResourceJSON(w, http.StatusAccepted, map[string]any{"ok": true, "enfileirado": true, "status": "pendente", "configurado": configured, "mensagem": "Mensagem registrada na fila automática do WhatsApp."})
}

func timeValue(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}
	return *value
}

// sensitiveWhatsAppEvent reports whether the event carries credentials
// (temporary passwords). The queue hides message_text in previews for
// sensitive events, so a password never shows on the team screen.
func sensitiveWhatsAppEvent(eventType string) bool {
	switch strings.TrimSpace(eventType) {
	case "redefinicao_senha", "boas_vindas_tecnico":
		return true
	default:
		return false
	}
}

func (h WhatsAppHandler) status(w http.ResponseWriter, r *http.Request, config whatsapp.Config) {
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	if h.Direct != nil {
		h.directStatus(w, r)
		return
	}
	if strings.TrimSpace(config.ProprioURL) == "" || strings.TrimSpace(config.ProprioToken) == "" || strings.TrimSpace(config.ProprioSession) == "" {
		writeResourceJSON(w, http.StatusOK, map[string]any{"configurado": false, "conectado": false, "mensagem": "A conexão automática do WhatsApp ainda não está disponível no servidor. Tente novamente mais tarde."})
		return
	}
	body, status, err := h.proprioRequest(r.Context(), config, http.MethodGet, "/v1/sessions/"+url.PathEscape(config.ProprioSession), nil)
	if err != nil {
		writeResourceJSON(w, http.StatusOK, map[string]any{"configurado": true, "conectado": false, "estado": "indisponivel", "mensagem": "O serviço WhatsApp está temporariamente indisponível. A tela tentará novamente."})
		return
	}
	state := whatsappStateFromSession(body, status)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		state = "credenciais_invalidas"
	} else if status >= 500 {
		state = "indisponivel"
	}
	connected := state == "open"
	message := "Sessão criada, mas o WhatsApp ainda não foi pareado. Gere o QR na tela de conexão."
	if connected {
		message = "WhatsApp conectado! Os disparos automáticos estão ativos."
	} else if state == "connecting" {
		message = "Conectando... aguarde alguns segundos e verifique novamente."
	} else if state == "nao_encontrada" {
		message = "A sessão ainda não foi criada. Toque em Conectar para iniciar o pareamento."
	} else if state == "credenciais_invalidas" {
		message = "O serviço WhatsApp recusou a credencial configurada no servidor. Revise WHATSAPP_OWN_TOKEN."
	} else if state == "indisponivel" {
		message = "O serviço WhatsApp está temporariamente indisponível. A tela tentará novamente."
	} else if state == "passkey_required" || state == "passkey_processing" || state == "passkey_confirmation" {
		message = "O WhatsApp solicitou uma chave de acesso. Conclua a confirmação no cliente de pareamento do serviço e atualize o estado."
	} else if state == "pairing_failed" {
		message = "O pareamento falhou. Gere um novo QR ou código e tente novamente."
	} else if state == "logged_out" {
		message = "A sessão foi encerrada pelo WhatsApp. Remova a sessão e conecte a conta novamente."
	} else if state == "temporarily_banned" {
		message = "O WhatsApp bloqueou temporariamente esta sessão. Aguarde e verifique o estado antes de tentar novamente."
	} else if state == "client_outdated" {
		message = "O serviço de conexão precisa de atualização para acompanhar o protocolo atual do WhatsApp."
	} else if state == "stream_replaced" {
		message = "A sessão foi substituída por outra conexão. Atualize o estado e conecte novamente se necessário."
	} else if state == "connection_failed" {
		message = "A conexão falhou no serviço WhatsApp. Verifique o serviço e tente gerar um novo QR."
	}
	result := map[string]any{"configurado": true, "instancia": config.ProprioSession, "conta": stringValue(body["account"]), "conectado": connected, "estado": state, "mensagem": message}
	if !connected && state == "connecting" {
		session := url.PathEscape(config.ProprioSession)
		if stringValue(body["pairing_method"]) == "phone" {
			pairing, pairingStatus, pairingErr := h.proprioRequest(r.Context(), config, http.MethodGet, "/v1/sessions/"+session+"/pairing", nil)
			if pairingErr == nil && pairingStatus == http.StatusOK {
				result["pairingCode"] = stringValue(pairing["code"])
			}
		} else if qr, qrErr := h.qrImageBase64(r, config, session); qrErr == nil && qr != "" {
			result["qr"] = qr
		}
	} else if !connected && state == "close" {
		if qr, qrErr := h.qrImageBase64(r, config, url.PathEscape(config.ProprioSession)); qrErr == nil && qr != "" {
			result["qr"] = qr
		}
	}
	writeResourceJSON(w, http.StatusOK, result)
}

// directStatus is the health-check of the serverless sender (Fase 3,
// W-01 / W-12): it resumes the stored session, reports the state, and
// sends nothing. A failed resume surfaces as a state the UI can show,
// never as a 500.
func (h WhatsAppHandler) directStatus(w http.ResponseWriter, r *http.Request) {
	checker, ok := h.Direct.(whatsapp.HealthChecker)
	if !ok {
		writeResourceJSON(w, http.StatusOK, map[string]any{"configurado": true, "conectado": false, "estado": "desconhecido", "mensagem": "O remetente direto não informa o estado da sessão."})
		return
	}
	health, err := checker.Health(r.Context())
	if err != nil {
		writeResourceJSON(w, http.StatusOK, map[string]any{"configurado": true, "conectado": false, "estado": "indisponivel", "mensagem": "Não foi possível verificar a sessão WhatsApp agora. A fila continua guardando as mensagens."})
		return
	}
	state := whatsappStateFromDirect(health.Status)
	message := health.Detail
	if message == "" {
		switch state {
		case "open":
			message = "WhatsApp conectado! Os disparos automáticos estão ativos."
		case "logged_out":
			message = "A sessão foi encerrada pelo WhatsApp. Pareie novamente pelo serviço de pareamento."
		case "nao_encontrada":
			message = "A sessão ainda não foi pareada. Faça o primeiro pareamento e tente novamente."
		case "connection_failed":
			message = "A conexão falhou. Verifique o banco da sessão e tente novamente."
		default:
			message = "WhatsApp desconectado. As mensagens ficam na fila até a sessão voltar."
		}
	}
	writeResourceJSON(w, http.StatusOK, map[string]any{
		"configurado": true, "instancia": h.Defaults.ProprioSession, "conta": health.Account,
		"conectado": health.Connected, "estado": state, "mensagem": message, "modo": "direto",
	})
}

func whatsappStateFromDirect(status string) string {
	switch status {
	case "connected":
		return "open"
	case "pairing":
		return "connecting"
	case "logged_out":
		return "logged_out"
	case "connection_failed":
		return "connection_failed"
	case "not_paired":
		return "nao_encontrada"
	case "disconnected":
		return "close"
	default:
		return "desconhecido"
	}
}

func whatsappStateFromSession(body map[string]any, httpStatus int) string {
	state := stringValue(body["status"])
	switch state {
	case "connected":
		return "open"
	case "connecting", "pairing", "reconnecting":
		return "connecting"
	case "temporarily_banned", "client_outdated", "stream_replaced", "logged_out", "connection_failed", "pairing_failed", "passkey_required", "passkey_processing", "passkey_confirmation":
		return state
	case "disconnected":
		return "close"
	case "":
		if httpStatus == 404 {
			return "nao_encontrada"
		}
		if httpStatus >= 200 && httpStatus < 300 {
			return "desconhecido"
		}
		return "nao_encontrada"
	}
	return "close"
}

func (h WhatsAppHandler) connect(w http.ResponseWriter, r *http.Request, config whatsapp.Config, phone string) {
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	if h.Direct != nil {
		// Pairing does not fit serverless: the QR/code flow needs a live
		// connection held for up to ~60s, and it dies when the function
		// returns. The first pairing stays on the Render service (or a
		// one-off local run with the same DSN); the direct sender only
		// resumes an already-paired session.
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "O pareamento não pode ser feito por aqui: ele precisa de uma conexão contínua. Use o serviço de pareamento (Render) ou uma execução local com a mesma base, e depois o envio direto assume sozinho."})
		return
	}
	if strings.TrimSpace(config.ProprioURL) == "" || strings.TrimSpace(config.ProprioToken) == "" || strings.TrimSpace(config.ProprioSession) == "" {
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "A conexão automática do WhatsApp ainda não está disponível no servidor."})
		return
	}
	session := url.PathEscape(config.ProprioSession)
	if phone = strings.TrimSpace(phone); phone != "" {
		number, valid := whatsapp.NormalizePhone(phone)
		if !valid {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe um telefone válido com DDD."})
			return
		}
		phone = number
	}
	connectBody, connectStatus, err := h.proprioRequest(r.Context(), config, http.MethodPost, "/v1/sessions/"+session+"/connect", nil)
	if err != nil {
		// O-22: o detalhe do provedor vai só para o log; o cliente recebe
		// a mensagem genérica, sem o "detalhe" com o erro bruto.
		log.Printf("whatsapp connect failed: %v", err)
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Falha ao falar com o sistema WhatsApp"})
		return
	}
	if connectStatus == http.StatusNotFound {
		_, createStatus, createErr := h.proprioRequest(r.Context(), config, http.MethodPost, "/v1/sessions", map[string]string{"id": config.ProprioSession})
		if createErr == nil && (createStatus >= 200 && createStatus < 300 || createStatus == http.StatusConflict) {
			connectBody, connectStatus, err = h.proprioRequest(r.Context(), config, http.MethodPost, "/v1/sessions/"+session+"/connect", nil)
		}
		if err != nil || connectStatus < 200 || connectStatus >= 300 {
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível criar ou iniciar a sessão WhatsApp no serviço próprio."})
			return
		}
	}
	state := whatsappStateFromSession(connectBody, connectStatus)
	if connectStatus == http.StatusUnauthorized || connectStatus == http.StatusForbidden {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "O serviço WhatsApp recusou a credencial configurada no servidor."})
		return
	}
	if connectStatus < 200 || connectStatus >= 300 {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": firstNonEmptyWhatsApp(stringValue(connectBody["message"]), stringValue(connectBody["error"]), "Não foi possível iniciar a conexão WhatsApp.")})
		return
	}
	if state == "open" {
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "conectado": true, "mensagem": "WhatsApp já está conectado!"})
		return
	}
	if phone != "" {
		number, valid := whatsapp.NormalizePhone(phone)
		if !valid {
			writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe um telefone válido com DDD."})
			return
		}
		pairBody, pairStatus, pairErr := h.proprioRequest(r.Context(), config, http.MethodPost, "/v1/sessions/"+session+"/pair", map[string]string{"phone": number})
		if pairErr != nil || pairStatus < 200 || pairStatus >= 300 {
			statusCode := http.StatusBadGateway
			message := "Não foi possível gerar o código de pareamento. Atualize a conexão e tente novamente."
			if pairErr != nil {
				message = "O serviço WhatsApp não respondeu durante a geração do código. Tente novamente em alguns segundos."
			} else if pairStatus == http.StatusGatewayTimeout {
				statusCode = http.StatusGatewayTimeout
				message = "O WhatsApp ainda está preparando o pareamento. Aguarde alguns segundos e tente gerar o código novamente."
			} else if code := whatsappRemoteErrorCode(pairBody); code == "passkey_pending" {
				message = "O WhatsApp solicitou uma confirmação de chave de acesso. Conclua essa etapa antes de gerar outro código."
			} else if remote := whatsappRemoteError(pairBody); remote != "" {
				message = remote
			}
			writeResourceJSON(w, statusCode, map[string]string{"error": message})
			return
		}
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "conectado": false, "pairingCode": stringValue(pairBody["code"]), "estado": state})
		return
	}
	qrBase64, qrErr := h.qrImageBase64(r, config, session)
	if qrErr != nil || qrBase64 == "" {
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "configurado": true, "conectado": false, "estado": state, "mensagem": "A sessão Go iniciou a conexão e está aguardando o QR Code. Esta tela será atualizada automaticamente."})
		return
	}
	writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "conectado": false, "qr": qrBase64, "estado": state})
}

func (h WhatsAppHandler) qrImageBase64(r *http.Request, config whatsapp.Config, session string) (string, error) {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, strings.TrimRight(config.ProprioURL, "/")+"/v1/sessions/"+url.PathEscape(session)+"/pairing?format=png", nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+config.ProprioToken)
	client := h.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("QR indisponível (HTTP %d)", response.StatusCode)
	}
	png, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}

func (h WhatsAppHandler) disconnect(w http.ResponseWriter, r *http.Request, config whatsapp.Config, mode string) {
	if mode != "logout" && mode != "apagar" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "modo deve ser \"logout\" ou \"apagar\""})
		return
	}
	if h.Direct != nil {
		// The direct sender holds no persistent connection to drop; the
		// session lives in Postgres. Removing it is a pairing-service
		// action, not a serverless one.
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "A desconexão da sessão direta é feita no serviço de pareamento (Render) ou apagando a sessão no banco. O remetente direto não mantém conexão persistente."})
		return
	}
	if strings.TrimSpace(config.ProprioURL) == "" || strings.TrimSpace(config.ProprioToken) == "" || strings.TrimSpace(config.ProprioSession) == "" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Sistema WhatsApp não configurado"})
		return
	}
	session := url.PathEscape(config.ProprioSession)
	if mode == "apagar" {
		body, status, err := h.proprioRequest(r.Context(), config, http.MethodDelete, "/v1/sessions/"+session, nil)
		if err != nil || status < 200 || status >= 300 && status != http.StatusNotFound {
			detail, _ := json.Marshal(body)
			// O-22: detalhe do provedor só no log; o cliente recebe genérico.
			log.Printf("whatsapp %s failed: status=%d err=%v detail=%s", mode, status, err, truncateWhatsAppError(firstNonEmptyWhatsApp(string(detail), errorText(err, status)), 180))
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Falha ao " + mode})
			return
		}
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "modo": mode, "mensagem": "Conta removida. Ao gerar o QR, uma sessão nova será criada para o número que você conectar."})
		return
	}
	body, status, err := h.proprioRequest(r.Context(), config, http.MethodPost, "/v1/sessions/"+session+"/disconnect", nil)
	if err != nil || status < 200 || status >= 300 {
		detail, _ := json.Marshal(body)
		// O-22: detalhe do provedor só no log; o cliente recebe genérico.
		log.Printf("whatsapp %s failed: status=%d err=%v detail=%s", mode, status, err, truncateWhatsAppError(firstNonEmptyWhatsApp(string(detail), errorText(err, status)), 180))
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Falha ao " + mode})
		return
	}
	writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "modo": mode, "mensagem": "WhatsApp desconectado. Gere um novo QR para conectar (mesmo ou outro número)."})
}

func (h WhatsAppHandler) proprioRequest(ctx context.Context, config whatsapp.Config, method, route string, payload any) (map[string]any, int, error) {
	base := strings.TrimRight(strings.TrimSpace(config.ProprioURL), "/")
	endpoint := base + "/" + strings.TrimLeft(route, "/")
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+config.ProprioToken)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := h.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return nil, response.StatusCode, readErr
	}
	var decoded map[string]any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &decoded); err != nil {
			decoded = map[string]any{}
		}
	}
	return decoded, response.StatusCode, nil
}

func (h WhatsAppHandler) loadConfig(_ context.Context) whatsapp.Config {
	config := h.Defaults
	if config.ProprioSession == "" {
		config.ProprioSession = "inovar"
	}
	return config
}

func stringValue(value any) string { text, _ := value.(string); return text }

func whatsappRemoteError(body map[string]any) string {
	if value := stringValue(body["message"]); value != "" {
		return value
	}
	if value := stringValue(body["error"]); value != "" {
		return value
	}
	if nested, ok := body["error"].(map[string]any); ok {
		return stringValue(nested["message"])
	}
	return ""
}

func whatsappRemoteErrorCode(body map[string]any) string {
	if nested, ok := body["error"].(map[string]any); ok {
		return stringValue(nested["code"])
	}
	return stringValue(body["code"])
}

func firstNonEmptyWhatsApp(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func truncateWhatsAppError(value string, max int) string {
	if len(value) > max {
		return value[:max]
	}
	return value
}

func errorText(err error, status int) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("Sistema WhatsApp returned %d", status)
}

// WhatsApp inbox (Fase 3, W-08): the Go service already persists received
// messages in its own api_messages table and re-emits them as webhooks
// (event message.received, HMAC-SHA256 in X-Webhook-Signature). This side
// receives those webhooks, verifies the signature, and stores the inbound
// message in Supabase so the team can see and answer it in the app.
//
// The table whatsapp_received_messages does NOT exist yet: applying the
// migration is a coordinator step (exact SQL in the Fase 3 report). Until
// it exists the webhook answers 503 and the inbox list answers 503 —
// never a silent drop, never an invented row.
const whatsappReceivedMessagesTable = "/rest/v1/whatsapp_received_messages"

const maxInboxTextLength = 4000

// WhatsAppWebhookHandler receives message.received webhooks from the
// WhatsApp Go service. The shared secret is WHATSAPP_WEBHOOK_SECRET
// (Vercel env; same value as WEBHOOK_SECRET on the service). Never
// invent it: without the env the endpoint refuses with 503.
type WhatsAppWebhookHandler struct {
	Supabase      *supabase.Client
	WebhookSecret string
}

type whatsappWebhookEvent struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	SessionID string          `json:"session_id"`
	Timestamp time.Time       `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

type whatsappIncomingMessage struct {
	ID        string    `json:"id"`
	Chat      string    `json:"chat"`
	Sender    string    `json:"sender"`
	PushName  string    `json:"push_name"`
	FromMe    bool      `json:"from_me"`
	Text      string    `json:"text"`
	Timestamp time.Time `json:"timestamp"`
	Media     *struct {
		Type string `json:"type"`
	} `json:"media"`
}

func (h WhatsAppWebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeResourceJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
		return
	}
	if h.Supabase == nil {
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Backend não configurado"})
		return
	}
	if strings.TrimSpace(h.WebhookSecret) == "" {
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Webhook de mensagens recebidas não configurado (WHATSAPP_WEBHOOK_SECRET)"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Solicitação inválida"})
		return
	}
	if !validWhatsAppWebhookSignature(h.WebhookSecret, body, r.Header.Get("X-Webhook-Signature")) {
		writeResourceJSON(w, http.StatusUnauthorized, map[string]string{"error": "Assinatura do webhook inválida"})
		return
	}
	var event whatsappWebhookEvent
	if err := json.Unmarshal(body, &event); err != nil || len(event.Data) == 0 {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Evento inválido"})
		return
	}
	// The service also emits session/receipt events on the same webhook.
	// They are acknowledged, not stored: only inbound messages belong
	// in the inbox.
	if event.Type != "message.received" {
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "ignorado": true, "motivo": "evento não é mensagem recebida"})
		return
	}
	var message whatsappIncomingMessage
	if err := json.Unmarshal(event.Data, &message); err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Mensagem inválida"})
		return
	}
	if message.FromMe {
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "ignorado": true, "motivo": "mensagem própria"})
		return
	}
	// A malformed chat is acknowledged, not retried: the service
	// redelivers non-2xx forever, and retrying cannot fix the payload.
	phone, valid := whatsapp.NormalizePhone(strings.SplitN(message.Chat, "@", 2)[0])
	if !valid {
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "ignorado": true, "motivo": "remetente inválido"})
		return
	}
	receivedAt := message.Timestamp
	if receivedAt.IsZero() {
		receivedAt = event.Timestamp
	}
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	mediaType := ""
	if message.Media != nil {
		mediaType = message.Media.Type
	}
	text := message.Text
	if len([]rune(text)) > maxInboxTextLength {
		text = string([]rune(text)[:maxInboxTextLength])
	}
	result, err := h.Supabase.ServiceRequest(r.Context(), whatsappReceivedMessagesTable, supabase.RequestOptions{
		Method: http.MethodPost,
		Body: map[string]any{
			"session_id": event.SessionID, "chat_jid": message.Chat, "message_id": message.ID,
			"sender_phone": phone, "push_name": message.PushName, "text": text,
			"media_type": mediaType, "received_at": receivedAt.UTC().Format(time.RFC3339Nano),
		},
		Prefer: "return=minimal",
	})
	if err != nil {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível guardar a mensagem recebida"})
		return
	}
	switch {
	case result.StatusCode == http.StatusConflict:
		// Redelivery of an already-stored message: acknowledge it.
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "duplicada": true})
	case result.StatusCode == http.StatusNotFound:
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Tabela de mensagens recebidas não configurada (aplique a migração whatsapp_received_messages)"})
	case result.StatusCode >= 200 && result.StatusCode < 300:
		writeResourceJSON(w, http.StatusOK, map[string]any{"ok": true, "armazenada": true})
	default:
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível guardar a mensagem recebida"})
	}
}

func validWhatsAppWebhookSignature(secret string, body []byte, header string) bool {
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	expected, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(expected, mac.Sum(nil))
}

// WhatsAppInboxHandler lists received WhatsApp messages for the team
// (GET /api/whatsapp/recebidas). Replies reuse the existing manual send
// (/api/whatsapp, ação enviar).
type WhatsAppInboxHandler struct {
	Supabase *supabase.Client
}

func (h WhatsAppInboxHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeResourceJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
		return
	}
	if h.Supabase == nil {
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Backend não configurado"})
		return
	}
	caller, err := h.Supabase.AuthenticateCaller(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")))
	if err != nil {
		writeResourceJSON(w, http.StatusUnauthorized, map[string]string{"error": "Não autenticado"})
		return
	}
	if !isTeamRole(caller.Role) {
		writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe Inovar"})
		return
	}
	query := url.Values{
		"select": {"id,session_id,chat_jid,message_id,sender_phone,push_name,text,media_type,received_at,read_at"},
		"order":  {"received_at.desc"}, "limit": {"50"},
	}
	result, err := h.Supabase.UserRequest(r.Context(), supabase.BearerToken(r.Header.Get("Authorization")), whatsappReceivedMessagesTable+"?"+query.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar as mensagens recebidas"})
		return
	}
	if result.StatusCode == http.StatusNotFound {
		writeResourceJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Tabela de mensagens recebidas não configurada (aplique a migração whatsapp_received_messages)"})
		return
	}
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar as mensagens recebidas"})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Body)
}
