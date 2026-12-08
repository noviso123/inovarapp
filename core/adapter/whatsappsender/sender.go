// Package whatsappsender delivers WhatsApp messages straight from a Vercel
// serverless function ("serverless sender"), without the Render service.
//
// The whatsmeow session lives in Supabase Postgres (schema `whatsapp`, the
// same format the Render service already uses: table api_sessions maps a
// session id to a device JID, and the whatsmeow sqlstore tables hold the
// device keys). Each drain invocation does connect → send the claimed batch
// → disconnect. Nothing here runs a persistent process.
//
// Rules that bound the risk of this design (see the Fase 3 report):
//   - Connect only when the queue has a claimed message (ProcessDue does
//     the claim first and only then calls Connect).
//   - One connection per drain batch, never one per message.
//   - A minimum interval between connections (default 30s) so overlapping
//     drains do not flap the session.
//   - Explicit deadlines on connect and on every send, inside the 60s
//     Vercel Hobby limit; a slow connect aborts with a mapped error.
//   - The Render service and this sender must NEVER use the same session
//     at the same time: two processes with the same credentials knock each
//     other off. Cutover: validate with Render suspended, then shut it
//     down for good.
//   - Pairing does NOT fit serverless: the QR/code flow needs a live
//     connection for up to ~60s and dies when the function returns. The
//     first pairing stays on Render (or a one-off local run of the service
//     with the same DSN); this sender only resumes an already-paired
//     session.
//
// Configuration comes from the environment, never from code:
// WHATSAPP_DB_DSN is the Postgres connection string (same value the Render
// service uses as DATABASE_DSN). It does not exist in the Vercel project
// yet; without it the sender reports "not_configured" and the app falls
// back to the legacy HTTP transport.
package whatsappsender

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"inovarapp/core/adapter/whatsapp"
)

const (
	// DefaultConnectTimeout bounds session resume inside the serverless
	// deadline. WhatsApp's own handshake is usually a few seconds.
	DefaultConnectTimeout = 20 * time.Second
	// DefaultSendTimeout bounds a single message send.
	DefaultSendTimeout = 15 * time.Second
	// DefaultMinConnectInterval is the minimum gap between two
	// connections from this process, so overlapping drains (pg_cron
	// 1/min + daily + hourly) do not flap the session. It is enforced
	// in-process; across cold starts the pg_cron cadence itself bounds
	// connects to about one per minute.
	DefaultMinConnectInterval = 30 * time.Second
	// DefaultMaxMediaBytes caps a downloaded document, same as Render.
	DefaultMaxMediaBytes = 16 << 20
	// DefaultSessionID is the session the app has always used.
	DefaultSessionID = "inovar"
)

var (
	// ErrNotConfigured is returned when WHATSAPP_DB_DSN is absent: the
	// sender cannot exist, and the caller must fall back (or report).
	ErrNotConfigured = errors.New("WhatsApp direto não configurado: defina WHATSAPP_DB_DSN na Vercel")
	// ErrSessionNotPaired means no device is stored for the session id:
	// the first pairing has not happened yet (Render/local).
	ErrSessionNotPaired = errors.New("sessão WhatsApp não pareada: faça o primeiro pareamento e tente novamente")
	// ErrSessionLoggedOut means WhatsApp revoked the session on the
	// phone side: reconnecting will not help, a new pairing is needed.
	ErrSessionLoggedOut = errors.New("sessão WhatsApp encerrada no celular: pareie novamente")
	// ErrConnectTooSoon enforces the minimum interval between connects.
	ErrConnectTooSoon = errors.New("conexão WhatsApp recente demais: aguardando intervalo mínimo entre conexões")
	// ErrNotConnected is returned when a send is attempted offline.
	ErrNotConnected = errors.New("WhatsApp desconectado")
)

// Config carries the sender's settings. Only DSN is required.
type Config struct {
	DSN                string
	SessionID          string
	ConnectTimeout     time.Duration
	SendTimeout        time.Duration
	MinConnectInterval time.Duration
	MaxMediaBytes      int64
	HTTPClient         *http.Client
}

// Sender is a whatsmeow client bound to one stored session. It is safe
// for concurrent use: Connect/Disconnect/Send serialize on mu, and the
// connection state is tracked so a drain batch shares one connection.
type Sender struct {
	cfg Config

	mu                 sync.Mutex
	db                 *sql.DB
	store              *sqlstore.Container
	client             *whatsmeow.Client
	connected          bool
	loggedOut          bool
	lastDisconnectAt   time.Time
	lastConnectAttempt time.Time
	account            string
}

// New validates the config without touching the network or the database.
// A missing or non-Postgres DSN fails here, before any drain runs.
func New(cfg Config) (*Sender, error) {
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, ErrNotConfigured
	}
	parsed, err := pgx.ParseConfig(strings.TrimSpace(cfg.DSN))
	if err != nil {
		return nil, fmt.Errorf("WHATSAPP_DB_DSN inválida: %w", err)
	}
	_ = parsed
	if cfg.SessionID == "" {
		cfg.SessionID = DefaultSessionID
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = DefaultConnectTimeout
	}
	if cfg.SendTimeout <= 0 {
		cfg.SendTimeout = DefaultSendTimeout
	}
	if cfg.MinConnectInterval <= 0 {
		cfg.MinConnectInterval = DefaultMinConnectInterval
	}
	if cfg.MaxMediaBytes <= 0 {
		cfg.MaxMediaBytes = DefaultMaxMediaBytes
	}
	return &Sender{cfg: cfg}, nil
}

// SessionID reports the session this sender resumes.
func (s *Sender) SessionID() string { return s.cfg.SessionID }

// Configured reports whether a DSN was supplied.
func (s *Sender) Configured() bool { return strings.TrimSpace(s.cfg.DSN) != "" }

// Connected reports whether the whatsmeow socket is up right now.
func (s *Sender) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected && s.client != nil && s.client.IsConnected()
}

// Connect resumes the stored session. It is a no-op when already
// connected. It connects only after the minimum interval since the last
// disconnect, and it aborts on the connect deadline instead of hanging
// the function.
func (s *Sender) Connect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connected && s.client != nil && s.client.IsConnected() {
		return nil
	}
	now := time.Now()
	if !s.lastDisconnectAt.IsZero() && now.Sub(s.lastDisconnectAt) < s.cfg.MinConnectInterval {
		return ErrConnectTooSoon
	}
	s.lastConnectAttempt = now
	if err := s.openLocked(ctx); err != nil {
		return err
	}
	if s.loggedOut {
		return ErrSessionLoggedOut
	}
	connectCtx, cancel := context.WithTimeout(ctx, s.cfg.ConnectTimeout)
	defer cancel()
	if err := s.client.ConnectContext(connectCtx); err != nil {
		return &whatsapp.ProviderError{Detail: "não foi possível conectar ao WhatsApp: " + shortErr(err), Err: err}
	}
	// ConnectContext returns once the handshake starts; wait briefly for
	// the Connected event (or a LoggedOut) before reporting success.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s.connected {
			return nil
		}
		if s.loggedOut {
			return ErrSessionLoggedOut
		}
		s.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		s.mu.Lock()
	}
	if s.client.IsConnected() {
		s.connected = true
		return nil
	}
	return &whatsapp.ProviderError{Detail: "conexão WhatsApp não confirmada dentro do prazo"}
}

// Disconnect closes the socket and records when it happened, so the
// minimum-interval rule can be enforced on the next Connect.
func (s *Sender) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		s.client.Disconnect()
	}
	if s.connected {
		s.lastDisconnectAt = time.Now()
	}
	s.connected = false
}

// Health resumes the stored session, reports its state, and disconnects
// again, without sending anything. A failed resume is reported as a
// status, not an error, so the caller can show it in the app.
func (s *Sender) Health(ctx context.Context) (whatsapp.SessionHealth, error) {
	if !s.Configured() {
		return whatsapp.SessionHealth{Status: "not_configured", Detail: "WHATSAPP_DB_DSN não definida na Vercel"}, nil
	}
	if err := s.Connect(ctx); err != nil {
		if errors.Is(err, ErrSessionNotPaired) {
			return whatsapp.SessionHealth{Status: "not_paired", Detail: "sessão ainda não pareada"}, nil
		}
		if errors.Is(err, ErrSessionLoggedOut) {
			return whatsapp.SessionHealth{Status: "logged_out", Detail: "sessão encerrada no celular; pareie novamente"}, nil
		}
		if errors.Is(err, ErrConnectTooSoon) {
			return whatsapp.SessionHealth{Status: "disconnected", Detail: "nova verificação em instantes; conexão recente demais"}, nil
		}
		return whatsapp.SessionHealth{Status: "connection_failed", Detail: shortErr(err)}, nil
	}
	health := whatsapp.SessionHealth{Connected: true, Status: "connected", Account: s.account}
	s.Disconnect()
	return health, nil
}

// SendText delivers a text message over the resumed session, connecting
// first when needed. The whatsapp.Config argument is ignored: the direct
// sender authenticates with the stored session, not with WHATSAPP_OWN_*.
func (s *Sender) SendText(ctx context.Context, _ whatsapp.Config, phone, message string) error {
	number, valid := whatsapp.NormalizePhone(phone)
	if !valid {
		return errors.New("telefone invalido")
	}
	if strings.TrimSpace(message) == "" {
		return errors.New("mensagem vazia")
	}
	if err := s.ensureConnected(ctx); err != nil {
		return err
	}
	jid := types.NewJID(number, types.DefaultUserServer)
	sendCtx, cancel := context.WithTimeout(ctx, s.cfg.SendTimeout)
	defer cancel()
	if _, err := s.client.SendMessage(sendCtx, jid, &waE2E.Message{Conversation: proto.String(message)}, whatsmeow.SendRequestExtra{Timeout: s.cfg.SendTimeout}); err != nil {
		return &whatsapp.ProviderError{Detail: "WhatsApp não aceitou a mensagem: " + shortErr(err), Err: err}
	}
	return nil
}

// SendDocumentWithResult delivers a document (PDF) as an attachment, with
// the same fallback as the legacy sender: when the upload fails, the
// signed link goes as text instead of losing the document.
func (s *Sender) SendDocumentWithResult(ctx context.Context, config whatsapp.Config, phone, message, documentURL, documentName string) (whatsapp.DocumentDelivery, error) {
	number, valid := whatsapp.NormalizePhone(phone)
	if !valid {
		return whatsapp.DocumentDelivery{}, errors.New("telefone invalido")
	}
	if strings.TrimSpace(documentURL) == "" {
		return whatsapp.DocumentDelivery{}, errors.New("documento invalido")
	}
	if strings.TrimSpace(documentName) == "" {
		documentName = "Inovar.pdf"
	}
	if err := s.ensureConnected(ctx); err != nil {
		return whatsapp.DocumentDelivery{}, err
	}
	content, err := s.downloadDocument(ctx, documentURL)
	if err != nil {
		return whatsapp.DocumentDelivery{}, err
	}
	jid := types.NewJID(number, types.DefaultUserServer)
	uploadCtx, cancel := context.WithTimeout(ctx, s.cfg.SendTimeout)
	defer cancel()
	uploaded, err := s.client.Upload(uploadCtx, content, whatsmeow.MediaDocument)
	if err != nil {
		return s.sendLinkFallback(ctx, config, phone, message, documentURL)
	}
	mimeType := mime.TypeByExtension(filepath.Ext(documentName))
	if mimeType == "" {
		mimeType = "application/pdf"
	}
	msg := &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		URL:           proto.String(uploaded.URL),
		DirectPath:    proto.String(uploaded.DirectPath),
		Mimetype:      proto.String(mimeType),
		FileName:      proto.String(documentName),
		Caption:       proto.String(message),
		MediaKey:      uploaded.MediaKey,
		FileSHA256:    uploaded.FileSHA256,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileLength:    proto.Uint64(uploaded.FileLength),
	}}
	sendCtx, cancelSend := context.WithTimeout(ctx, s.cfg.SendTimeout)
	defer cancelSend()
	if _, err := s.client.SendMessage(sendCtx, jid, msg, whatsmeow.SendRequestExtra{Timeout: s.cfg.SendTimeout}); err != nil {
		return s.sendLinkFallback(ctx, config, phone, message, documentURL)
	}
	return whatsapp.DocumentDelivery{Attached: true}, nil
}

func (s *Sender) sendLinkFallback(ctx context.Context, config whatsapp.Config, phone, message, documentURL string) (whatsapp.DocumentDelivery, error) {
	fallback := strings.TrimSpace(message) + "\n\n📎 Documento: " + documentURL
	if err := s.SendText(ctx, config, phone, fallback); err != nil {
		return whatsapp.DocumentDelivery{}, err
	}
	return whatsapp.DocumentDelivery{LinkSent: true}, nil
}

func (s *Sender) ensureConnected(ctx context.Context) error {
	s.mu.Lock()
	connected := s.connected && s.client != nil && s.client.IsConnected()
	s.mu.Unlock()
	if connected {
		return nil
	}
	return s.Connect(ctx)
}

// openLocked opens the Postgres store and builds the whatsmeow client for
// the stored device. Caller must hold mu.
func (s *Sender) openLocked(ctx context.Context) error {
	if s.client != nil {
		return nil
	}
	db, err := s.openDB(ctx)
	if err != nil {
		return err
	}
	s.db = db
	s.store = sqlstore.NewWithDB(db, "postgres", nil)
	deviceJID, err := loadDeviceJID(ctx, db, s.cfg.SessionID)
	if err != nil {
		return err
	}
	device, err := s.store.GetDevice(ctx, deviceJID)
	if err != nil {
		return &whatsapp.ProviderError{Detail: "não foi possível carregar a sessão salva: " + shortErr(err), Err: err}
	}
	if device == nil || device.ID == nil {
		return ErrSessionNotPaired
	}
	client := whatsmeow.NewClient(device, nil)
	s.attachEvents(client)
	s.client = client
	s.account = device.ID.String()
	return nil
}

// openDB dials Postgres with the whatsapp schema first, exactly like the
// Render service (search_path whatsapp,public), and verifies the pool.
func (s *Sender) openDB(ctx context.Context) (*sql.DB, error) {
	parsed, err := pgx.ParseConfig(strings.TrimSpace(s.cfg.DSN))
	if err != nil {
		return nil, fmt.Errorf("WHATSAPP_DB_DSN inválida: %w", err)
	}
	parsed.RuntimeParams["search_path"] = "whatsapp,public"
	db := stdlib.OpenDB(*parsed)
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(5 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, &whatsapp.ProviderError{Detail: "não foi possível alcançar o banco da sessão WhatsApp: " + shortErr(err), Err: err}
	}
	return db, nil
}

// rowQuerier is the narrow query surface loadDeviceJID needs; *sql.DB
// satisfies it, and tests substitute a fake driver.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// loadDeviceJID reads the stored device JID for a session id from
// whatsapp.api_sessions, the same table the Render service writes.
func loadDeviceJID(ctx context.Context, db rowQuerier, sessionID string) (types.JID, error) {
	var deviceID string
	if err := db.QueryRowContext(ctx, `SELECT device_id FROM whatsapp.api_sessions WHERE id = $1`, sessionID).Scan(&deviceID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return types.JID{}, ErrSessionNotPaired
		}
		return types.JID{}, &whatsapp.ProviderError{Detail: "não foi possível ler a sessão salva: " + shortErr(err), Err: err}
	}
	jid, err := types.ParseJID(deviceID)
	if err != nil || jid.User == "" {
		return types.JID{}, &whatsapp.ProviderError{Detail: "sessão salva inválida no banco"}
	}
	return jid, nil
}

func (s *Sender) attachEvents(client *whatsmeow.Client) {
	client.AddEventHandler(func(raw any) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch raw.(type) {
		case *events.Connected:
			s.connected = true
			s.loggedOut = false
		case *events.Disconnected:
			s.connected = false
		case *events.LoggedOut:
			s.connected = false
			s.loggedOut = true
			if s.account == "" && client.Store.ID != nil {
				s.account = client.Store.ID.String()
			}
		case *events.ConnectFailure:
			s.connected = false
		}
	})
}

func (s *Sender) downloadDocument(ctx context.Context, documentURL string) ([]byte, error) {
	client := s.cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, documentURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, &whatsapp.ProviderError{Status: response.StatusCode, Detail: "falha ao baixar documento"}
	}
	return io.ReadAll(io.LimitReader(response.Body, s.cfg.MaxMediaBytes+1))
}

// Close releases the database pool. The whatsmeow socket is closed by
// Disconnect; Close is for process shutdown, not per-drain use.
func (s *Sender) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		s.client.Disconnect()
	}
	s.connected = false
	s.client = nil
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	text := strings.Join(strings.Fields(err.Error()), " ")
	if len(text) > 300 {
		text = text[:300]
	}
	return text
}

// redactDSN is only for logs: it keeps the host/database and drops any
// password. It is never used to build a connection string.
func redactDSN(dsn string) string {
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return "postgres://***"
	}
	parsed.User = nil
	return parsed.String()
}

var _ whatsapp.MessageSender = (*Sender)(nil)
var _ whatsapp.BatchSender = (*Sender)(nil)
var _ whatsapp.HealthChecker = (*Sender)(nil)
