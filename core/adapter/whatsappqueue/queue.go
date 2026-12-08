// Package whatsappqueue persists WhatsApp work in Supabase and retries it from
// a server-side cron worker. Provider acceptance is recorded as sent; this is
// an at-least-once queue because the current provider API has no idempotency
// token or end-device delivery receipt.
package whatsappqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/whatsapp"
)

const tablePath = "/rest/v1/whatsapp_message_queue"

var ErrNotConfigured = errors.New("fila WhatsApp não configurada no Supabase")

// MaxAttempts bounds retries: after this many attempts a failing message
// is expired instead of retried forever. With the exponential retryDelay
// (1, 2, 4, 8, 15, 15, 15, 15 min) 8 attempts span about 75 minutes.
// The expiry is enforced through the finish RPC: a failure recorded with
// no retry time expires the row whenever expires_at is set — and W-06
// makes expires_at mandatory, so every row now has one.
const MaxAttempts = 8

// DefaultExpiresAfter is the expiry applied when the caller does not set
// one (manual sends, budget responses, OS receipts, welcome messages):
// a queued message that cannot be delivered within 24h of its scheduled
// time is stale and must never be sent days later after a reconnect.
const DefaultExpiresAfter = 24 * time.Hour

// StuckQueueAfter is the age after which a still-pending message means
// the queue is stuck (W-12): either the session is down (the drain
// reports WaitingForConnection) or the drain itself is not running.
// Both cases surface as a visible alert in the cron response and in the
// queue panel, never as a silent backlog.
const StuckQueueAfter = 30 * time.Minute

// QueueLiveness summarizes the pending backlog from already-loaded
// messages: the age of the oldest pending message (in whole minutes),
// how many pending messages are older than StuckQueueAfter, and whether
// the queue counts as stuck. Pure function, unit-tested (W-12).
func QueueLiveness(messages []Message, now time.Time) map[string]any {
	oldestMinutes := 0
	stale := 0
	for _, message := range messages {
		if message.Status != "pendente" || message.ScheduledAt.IsZero() {
			continue
		}
		age := int(now.Sub(message.ScheduledAt).Minutes())
		if age < 0 {
			age = 0
		}
		if oldestMinutes == 0 || age > oldestMinutes {
			oldestMinutes = age
		}
		if message.ScheduledAt.Add(StuckQueueAfter).Before(now) {
			stale++
		}
	}
	return map[string]any{
		"pendenteMaisAntigoMinutos": oldestMinutes,
		"pendentesAntigos":          stale,
		"travada":                   stale > 0,
	}
}

// OldestPending returns the scheduled time of the oldest still-pending
// message, or the zero time when the queue has no pending message. A
// query failure is returned so the caller can skip the liveness check
// without masking the drain result.
func OldestPending(ctx context.Context, db *supabase.Client) (time.Time, error) {
	if db == nil || db.RequireServiceRole() != nil {
		return time.Time{}, ErrNotConfigured
	}
	query := url.Values{
		"select": {"scheduled_at"}, "status": {"eq.pendente"},
		"order": {"scheduled_at.asc"}, "limit": {"1"},
	}
	result, err := db.ServiceRequest(ctx, tablePath+"?"+query.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil {
		return time.Time{}, err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return time.Time{}, fmt.Errorf("não foi possível consultar a fila (HTTP %d)", result.StatusCode)
	}
	var rows []struct {
		ScheduledAt time.Time `json:"scheduled_at"`
	}
	if err := json.Unmarshal(result.Body, &rows); err != nil || len(rows) == 0 {
		return time.Time{}, err
	}
	return rows[0].ScheduledAt, nil
}

type Message struct {
	ID                  string         `json:"id"`
	IdempotencyKey      string         `json:"idempotency_key"`
	EventType           string         `json:"event_type"`
	RecipientPhone      string         `json:"recipient_phone"`
	MessageText         string         `json:"message_text"`
	DocumentURL         string         `json:"document_url,omitempty"`
	DocumentStoragePath string         `json:"document_storage_path,omitempty"`
	DocumentName        string         `json:"document_name,omitempty"`
	ScheduledAt         time.Time      `json:"scheduled_at"`
	NextAttemptAt       time.Time      `json:"next_attempt_at"`
	ExpiresAt           *time.Time     `json:"expires_at,omitempty"`
	Status              string         `json:"status"`
	AttemptCount        int            `json:"attempt_count"`
	LastError           string         `json:"last_error,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	SentAt              *time.Time     `json:"sent_at,omitempty"`
	Sensitive           bool           `json:"sensitive"`
	SourceEntityType    string         `json:"source_entity_type,omitempty"`
	SourceEntityID      string         `json:"source_entity_id,omitempty"`
	Metadata            map[string]any `json:"metadata,omitempty"`
}

type EnqueueInput struct {
	IdempotencyKey      string
	EventType           string
	RecipientPhone      string
	MessageText         string
	DocumentURL         string
	DocumentStoragePath string
	DocumentName        string
	ScheduledAt         time.Time
	ExpiresAt           *time.Time
	Sensitive           bool
	SourceEntityType    string
	SourceEntityID      string
	Metadata            map[string]any
}

// Enqueue stores work using an idempotency key. Repeated cron runs or client
// retries therefore return success without creating duplicate queue rows.
func Enqueue(ctx context.Context, db *supabase.Client, input EnqueueInput) error {
	if db == nil || db.RequireServiceRole() != nil {
		return ErrNotConfigured
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	phone, valid := whatsapp.NormalizePhone(input.RecipientPhone)
	if key == "" || len(key) > 240 || !valid || strings.TrimSpace(input.MessageText) == "" && strings.TrimSpace(input.DocumentURL) == "" && strings.TrimSpace(input.DocumentStoragePath) == "" {
		return errors.New("dados da mensagem WhatsApp inválidos")
	}
	if input.DocumentURL != "" && input.DocumentStoragePath == "" {
		storagePath, ok := PrivateStoragePath(db, input.DocumentURL)
		if !ok {
			return errors.New("o documento precisa estar em um link assinado do armazenamento privado do Supabase")
		}
		input.DocumentStoragePath, input.DocumentURL = storagePath, ""
	}
	scheduled := input.ScheduledAt
	if scheduled.IsZero() {
		scheduled = time.Now().UTC()
	}
	// W-06: expires_at obrigatório. Quem não define ganha 24h a partir
	// do agendamento; quem define mantém o seu (lembretes com hora
	// certa, validade do orçamento, senha temporária).
	expires := input.ExpiresAt
	if expires == nil {
		defaultExpires := scheduled.Add(DefaultExpiresAfter)
		expires = &defaultExpires
	}
	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	payload := map[string]any{
		"idempotency_key":       key,
		"event_type":            strings.TrimSpace(input.EventType),
		"recipient_phone":       phone,
		"message_text":          input.MessageText,
		"document_url":          optionalString(input.DocumentURL),
		"document_storage_path": optionalString(input.DocumentStoragePath),
		"document_name":         optionalString(input.DocumentName),
		"scheduled_at":          scheduled.UTC().Format(time.RFC3339Nano),
		"next_attempt_at":       scheduled.UTC().Format(time.RFC3339Nano),
		"expires_at":            expires,
		"status":                "pendente",
		"sensitive":             input.Sensitive,
		"source_entity_type":    optionalString(input.SourceEntityType),
		"source_entity_id":      optionalString(input.SourceEntityID),
		"metadata":              metadata,
	}
	path := tablePath + "?on_conflict=idempotency_key"
	var requestBody any = payload
	if input.EventType == "lembrete_manutencao_recorrente" {
		path = "/rest/v1/rpc/schedule_maintenance_whatsapp"
		requestBody = map[string]any{"p_payload": payload}
	} else if input.EventType == "lembrete_agendamento_vespera" || input.EventType == "lembrete_agendamento_uma_hora" {
		path = "/rest/v1/rpc/schedule_appointment_whatsapp"
		requestBody = map[string]any{"p_payload": payload}
	}
	result, err := db.ServiceRequest(ctx, path, supabase.RequestOptions{
		Method: http.MethodPost, Body: requestBody,
		Prefer: "resolution=ignore-duplicates,return=minimal",
	})
	if err != nil {
		return err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return fmt.Errorf("Supabase recusou a fila WhatsApp (status %d)", result.StatusCode)
	}
	return nil
}

// PrivateStoragePath validates and extracts an object path from a signed URL
// belonging to this Supabase project's private documentos-inovar bucket.
func PrivateStoragePath(db *supabase.Client, signedURL string) (string, bool) {
	if db == nil {
		return "", false
	}
	base, err := url.Parse(db.BaseURL())
	if err != nil {
		return "", false
	}
	parsed, err := url.Parse(strings.TrimSpace(signedURL))
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || !strings.EqualFold(parsed.Host, base.Host) {
		return "", false
	}
	const prefix = "/storage/v1/object/sign/documentos-inovar/"
	if !strings.HasPrefix(parsed.EscapedPath(), prefix) {
		return "", false
	}
	path, err := url.PathUnescape(strings.TrimPrefix(parsed.EscapedPath(), prefix))
	if err != nil || strings.TrimSpace(path) == "" || strings.Contains(path, "..") || strings.HasPrefix(path, "/") {
		return "", false
	}
	return path, true
}

func optionalString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

// CancelPendingBySource prevents reminders or documents tied to a cancelled,
// deleted, or rescheduled record from being delivered later.
func CancelPendingBySource(ctx context.Context, db *supabase.Client, sourceType, sourceID, reason string) error {
	if db == nil || db.RequireServiceRole() != nil {
		return ErrNotConfigured
	}
	if strings.TrimSpace(sourceType) == "" || strings.TrimSpace(sourceID) == "" {
		return nil
	}
	query := url.Values{
		"source_entity_type": {"eq." + sourceType},
		"source_entity_id":   {"eq." + sourceID},
		"status":             {"eq.pendente"},
	}
	result, err := db.ServiceRequest(ctx, tablePath+"?"+query.Encode(), supabase.RequestOptions{
		Method: http.MethodPatch,
		Body: map[string]any{
			"status": "cancelado", "last_error": reason,
			"message_text": "", "updated_at": time.Now().UTC(),
		}, Prefer: "return=minimal",
	})
	if err != nil {
		return err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return fmt.Errorf("não foi possível cancelar avisos pendentes (status %d)", result.StatusCode)
	}
	return nil
}

type ProcessResult struct {
	Claimed              int  `json:"claimed"`
	Skipped              int  `json:"skipped"`
	Sent                 int  `json:"sent"`
	Retried              int  `json:"retried"`
	Expired              int  `json:"expired"`
	WaitingForConnection bool `json:"waiting_for_connection"`
}

// ProcessDue claims messages atomically via a PostgreSQL RPC. A lease allows a
// later cron run to recover work if a serverless invocation is interrupted.
//
// Transport rules: a sender that implements whatsapp.BatchSender (the
// serverless whatsmeow sender) is connected ONCE per drain, and only after
// the claim proves the queue is non-empty — never one connection per
// message and never a connection for an empty queue. If that connect fails
// (or the minimum interval has not elapsed), the result reports
// WaitingForConnection and the claimed rows stay leased until the lease
// expires, when a later drain reclaims them. Legacy HTTP senders keep the
// previous behavior: the provider is probed before claiming.
func ProcessDue(ctx context.Context, db *supabase.Client, sender whatsapp.MessageSender, config whatsapp.Config, now time.Time, limit int) (ProcessResult, error) {
	if db == nil || db.RequireServiceRole() != nil {
		return ProcessResult{}, ErrNotConfigured
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	if err := expireDue(ctx, db, now); err != nil {
		return ProcessResult{}, err
	}
	direct, isDirect := sender.(whatsapp.BatchSender)
	if !isDirect {
		if !configured(config) || !providerConnected(ctx, config) {
			return ProcessResult{WaitingForConnection: true}, nil
		}
	}
	result, err := db.ServiceRequest(ctx, "/rest/v1/rpc/claim_whatsapp_message_queue", supabase.RequestOptions{
		Method: http.MethodPost,
		Body:   map[string]any{"batch_size": limit, "lease_seconds": 150},
	})
	if err != nil {
		return ProcessResult{}, err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return ProcessResult{}, fmt.Errorf("não foi possível reservar mensagens da fila (status %d)", result.StatusCode)
	}
	var messages []Message
	if err := json.Unmarshal(result.Body, &messages); err != nil {
		return ProcessResult{}, fmt.Errorf("resposta inválida ao reservar mensagens: %w", err)
	}
	processed := ProcessResult{Claimed: len(messages)}
	if len(messages) == 0 {
		return processed, nil
	}
	if isDirect {
		// Only now — with messages actually claimed — open the session.
		if err := direct.Connect(ctx); err != nil {
			return ProcessResult{Claimed: len(messages), WaitingForConnection: true}, nil
		}
		defer direct.Disconnect()
	}
	for _, message := range messages {
		if message.Status != "processando" {
			continue
		}
		if message.ExpiresAt != nil && !message.ExpiresAt.After(now) {
			if _, err := recordAttempt(ctx, db, message, "falha", "mensagem expirou antes do envio", now, now, time.Time{}); err != nil {
				return processed, err
			}
			processed.Expired++
			continue
		}
		if message.ExpiresAt == nil {
			// W-15: linhas antigas não têm expires_at (o default de
			// 24h do W-06 só vale para as novas). Sem ele, uma mensagem
			// genérica com data (retorno_agendado, mensagem_equipe)
			// podia ser enviada dias depois de uma reconexão. A
			// expiração é derivada da data do evento nos metadados
			// (+2h de tolerância) ou, sem ela, de scheduled_at +24h.
			if expiry, ok := derivedExpiry(message); ok && !expiry.After(now) {
				if err := expireClaimedMessage(ctx, db, message, "mensagem expirou antes do envio (prazo do evento encerrado)"); err != nil {
					return processed, err
				}
				processed.Expired++
				continue
			}
		}
		attemptAt := now.UTC()
		valid, deliveryError := validateReminder(ctx, db, message)
		if deliveryError == nil && !valid {
			// W-14: o caminho !valid registrava a tentativa. Sem
			// recordAttempt a linha ficava sem histórico de tentativa:
			// quando a validação falha por motivo transitório (o RPC
			// não finalizou a linha) ela voltava a pendente sem
			// registro; quando o RPC já a finalizou (cancelado/
			// expirado) o finish devolve "stale" e só a contamos.
			retryAt := now.UTC().Add(retryDelay(message.AttemptCount))
			status, err := recordAttempt(ctx, db, message, "falha", "lembrete desatualizado: manutenção, cadastro ou agendamento alterado", attemptAt, time.Now().UTC(), retryAt)
			if err != nil {
				return processed, err
			}
			switch status {
			case "pendente":
				processed.Retried++
			case "expirado":
				processed.Expired++
			default:
				processed.Skipped++
			}
			continue
		}
		if deliveryError == nil {
			deliveryError = sendMessage(ctx, db, sender, config, message)
		}
		if deliveryError == nil {
			finishedAt := time.Now().UTC()
			status, err := recordAttempt(ctx, db, message, "enviado", "", attemptAt, finishedAt, time.Time{})
			if err != nil {
				return processed, err
			}
			if status == "enviado" {
				processed.Sent++
			}
			continue
		}
		failure := safeError(deliveryError)
		retryAt := now.UTC().Add(retryDelay(message.AttemptCount))
		if message.AttemptCount >= MaxAttempts {
			// W-06: teto de tentativas. Sem horário de nova tentativa o
			// RPC finaliza a linha como expirada (expires_at agora é
			// sempre definido no Enqueue), em vez de re-enfileirar para
			// sempre. Linhas antigas sem expires_at seguem o caminho
			// antigo até expirarem por outro motivo.
			retryAt = time.Time{}
		}
		status, err := recordAttempt(ctx, db, message, "falha", failure, attemptAt, time.Now().UTC(), retryAt)
		if err != nil {
			return processed, err
		}
		if status == "pendente" {
			processed.Retried++
		} else if status == "expirado" {
			processed.Expired++
		}
	}
	return processed, nil
}

func validateReminder(ctx context.Context, db *supabase.Client, message Message) (bool, error) {
	switch message.EventType {
	case "lembrete_manutencao_recorrente", "lembrete_agendamento_vespera", "lembrete_agendamento_uma_hora":
	default:
		return true, nil
	}
	result, err := db.ServiceRequest(ctx, "/rest/v1/rpc/validate_whatsapp_reminder", supabase.RequestOptions{
		Method: http.MethodPost,
		Body:   map[string]any{"p_message_id": message.ID, "p_attempt_number": message.AttemptCount},
	})
	if err != nil || result.StatusCode < 200 || result.StatusCode >= 300 {
		return false, errors.New("não foi possível validar o lembrete antes do envio; será tentado novamente")
	}
	var valid bool
	if json.Unmarshal(result.Body, &valid) != nil {
		return false, errors.New("resposta inválida ao validar o lembrete; será tentado novamente")
	}
	return valid, nil
}

func sendMessage(ctx context.Context, db *supabase.Client, sender whatsapp.MessageSender, config whatsapp.Config, message Message) error {
	text := message.MessageText
	if message.DocumentStoragePath != "" {
		signedURL, err := db.CreatePrivateSignedURL(ctx, message.DocumentStoragePath, 30*24*60*60)
		if err != nil {
			return fmt.Errorf("não foi possível renovar o link do documento: %w", err)
		}
		_, err = sender.SendDocumentWithResult(ctx, config, message.RecipientPhone, text, signedURL, message.DocumentName)
		return err
	}
	if message.DocumentURL != "" {
		_, err := sender.SendDocumentWithResult(ctx, config, message.RecipientPhone, text, message.DocumentURL, message.DocumentName)
		return err
	}
	return sender.SendText(ctx, config, message.RecipientPhone, text)
}

func configured(config whatsapp.Config) bool {
	return strings.TrimSpace(config.ProprioURL) != "" && strings.TrimSpace(config.ProprioToken) != "" && strings.TrimSpace(config.ProprioSession) != ""
}

func providerConnected(ctx context.Context, config whatsapp.Config) bool {
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(config.ProprioURL), "/"))
	if err != nil || base.Host == "" {
		return false
	}
	base.Path += "/v1/sessions/" + url.PathEscape(strings.TrimSpace(config.ProprioSession))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return false
	}
	request.Header.Set("Authorization", "Bearer "+config.ProprioToken)
	client := &http.Client{Timeout: 8 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false
	}
	var state struct {
		Status    string `json:"status"`
		Connected bool   `json:"connected"`
	}
	if json.NewDecoder(response.Body).Decode(&state) != nil {
		return false
	}
	return state.Connected || strings.EqualFold(strings.TrimSpace(state.Status), "connected")
}

func expireDue(ctx context.Context, db *supabase.Client, now time.Time) error {
	query := url.Values{"status": {"eq.pendente"}, "expires_at": {"lte." + now.UTC().Format(time.RFC3339Nano)}}
	result, err := db.ServiceRequest(ctx, tablePath+"?"+query.Encode(), supabase.RequestOptions{
		Method: http.MethodPatch,
		Body:   map[string]any{"status": "expirado", "message_text": "", "last_error": "mensagem expirada antes do envio", "updated_at": now.UTC()},
	})
	if err != nil {
		return err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return fmt.Errorf("não foi possível expirar mensagens vencidas (status %d)", result.StatusCode)
	}
	return nil
}

func recordAttempt(ctx context.Context, db *supabase.Client, message Message, attemptStatus, failure string, started, finished, retryAt time.Time) (string, error) {
	result, err := db.ServiceRequest(ctx, "/rest/v1/rpc/finish_whatsapp_message_attempt", supabase.RequestOptions{
		Method: http.MethodPost,
		Body: map[string]any{
			"p_message_id": message.ID, "p_attempt_number": message.AttemptCount,
			"p_attempt_status": attemptStatus, "p_error_message": optionalString(failure),
			"p_started_at": started.UTC(), "p_finished_at": finished.UTC(),
			"p_retry_at": optionalTime(retryAt),
		},
	})
	if err != nil {
		return "", err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return "", fmt.Errorf("não foi possível registrar o resultado da mensagem (status %d)", result.StatusCode)
	}
	var status string
	if err := json.Unmarshal(result.Body, &status); err != nil || status == "" {
		return "", errors.New("resposta inválida ao registrar o resultado da mensagem")
	}
	return status, nil
}

func optionalTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC()
}

// derivedExpiry computes the expiry of a queued message that has no
// expires_at (legacy rows). Appointment messages expire 2h after the
// scheduled time; anything else expires 24h after it was scheduled.
func derivedExpiry(message Message) (time.Time, bool) {
	if message.Metadata != nil {
		if date, ok := message.Metadata["data_agendamento"].(string); ok && strings.TrimSpace(date) != "" {
			location, err := time.LoadLocation("America/Sao_Paulo")
			if err != nil {
				location = time.UTC
			}
			day, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(date)[:min(10, len(strings.TrimSpace(date)))], location)
			if err == nil {
				hour, minute := 23, 59
				if clock, ok := message.Metadata["hora_agendamento"].(string); ok && len(strings.TrimSpace(clock)) >= 5 {
					clock = strings.TrimSpace(clock)
					if h, err := strconv.Atoi(clock[:2]); err == nil {
						hour = h
					}
					if m, err := strconv.Atoi(clock[3:5]); err == nil {
						minute = m
					}
				}
				return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, location).Add(2 * time.Hour).UTC(), true
			}
		}
	}
	if !message.ScheduledAt.IsZero() {
		return message.ScheduledAt.Add(24 * time.Hour), true
	}
	return time.Time{}, false
}

// expireClaimedMessage expires a claimed row directly. The finish RPC
// cannot do it: without expires_at it would send the row back to
// "pendente" instead of expiring it.
func expireClaimedMessage(ctx context.Context, db *supabase.Client, message Message, reason string) error {
	query := url.Values{"id": {"eq." + message.ID}, "status": {"eq.processando"}}
	result, err := db.ServiceRequest(ctx, tablePath+"?"+query.Encode(), supabase.RequestOptions{
		Method: http.MethodPatch,
		Body:   map[string]any{"status": "expirado", "message_text": "", "last_error": reason, "updated_at": time.Now().UTC()},
	})
	if err != nil {
		return err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return fmt.Errorf("não foi possível expirar a mensagem vencida (status %d)", result.StatusCode)
	}
	return nil
}

func retryDelay(attempt int) time.Duration {
	minutes := 1
	if attempt > 1 {
		minutes = 1 << min(attempt-1, 10)
	}
	if minutes > 15 {
		minutes = 15
	}
	return time.Duration(minutes) * time.Minute
}

func safeError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	if len(message) > 500 {
		message = message[:500]
	}
	return message
}
