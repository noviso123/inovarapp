package whatsappsender

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"inovarapp/core/adapter/whatsapp"
)

// fakeDriver answers the session-device lookup with a canned device JID,
// so loadDeviceJID is tested against the real *sql.DB path without a
// Postgres server.
type fakeDriver struct{}

var (
	fakeDeviceID  = "5511999999999@s.whatsapp.net"
	fakeDeviceErr error
)

func (fakeDriver) Open(string) (driver.Conn, error) { return fakeConn{}, nil }

type fakeConn struct{}

func (fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("prepare not supported") }
func (fakeConn) Close() error                        { return nil }
func (fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("transactions not supported") }
func (fakeConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	if fakeDeviceErr != nil {
		return nil, fakeDeviceErr
	}
	return &fakeRows{values: []driver.Value{fakeDeviceID}, done: false}, nil
}

type fakeRows struct {
	values []driver.Value
	done   bool
}

func (r *fakeRows) Columns() []string { return []string{"device_id"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	copy(dest, r.values)
	r.done = true
	return nil
}

func init() {
	sql.Register("whatsappsender-fake", fakeDriver{})
}

func TestNewValidatesDSN(t *testing.T) {
	if _, err := New(Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty DSN: err=%v, want ErrNotConfigured", err)
	}
	if _, err := New(Config{DSN: "not a connection string"}); err == nil {
		t.Fatal("invalid DSN accepted")
	}
	sender, err := New(Config{DSN: "postgres://user:pass@localhost:5432/inovar?sslmode=require"})
	if err != nil {
		t.Fatalf("valid DSN rejected: %v", err)
	}
	if sender.SessionID() != DefaultSessionID {
		t.Fatalf("session=%q, want %q", sender.SessionID(), DefaultSessionID)
	}
	if sender.cfg.ConnectTimeout != DefaultConnectTimeout || sender.cfg.SendTimeout != DefaultSendTimeout || sender.cfg.MinConnectInterval != DefaultMinConnectInterval {
		t.Fatalf("defaults not applied: %+v", sender.cfg)
	}
}

func TestLoadDeviceJIDReadsStoredSession(t *testing.T) {
	fakeDeviceID = "5511999999999@s.whatsapp.net"
	fakeDeviceErr = nil
	db, err := sql.Open("whatsappsender-fake", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	jid, err := loadDeviceJID(context.Background(), db, "inovar")
	if err != nil {
		t.Fatal(err)
	}
	if jid.String() != "5511999999999@s.whatsapp.net" {
		t.Fatalf("jid=%q", jid.String())
	}
}

func TestLoadDeviceJIDRejectsInvalidStoredJID(t *testing.T) {
	fakeDeviceID = "not-a-jid"
	fakeDeviceErr = nil
	db, err := sql.Open("whatsappsender-fake", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := loadDeviceJID(context.Background(), db, "inovar"); err == nil {
		t.Fatal("invalid stored JID accepted")
	}
}

func TestConnectEnforcesMinIntervalWithoutTouchingTheDatabase(t *testing.T) {
	sender, err := New(Config{DSN: "postgres://user:pass@localhost:5432/inovar", MinConnectInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	sender.lastDisconnectAt = time.Now()
	if err := sender.Connect(context.Background()); !errors.Is(err, ErrConnectTooSoon) {
		t.Fatalf("Connect err=%v, want ErrConnectTooSoon", err)
	}
}

func TestHealthReportsNotConfiguredWithoutDSN(t *testing.T) {
	health, err := (&Sender{}).Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if health.Status != "not_configured" || health.Connected {
		t.Fatalf("health=%+v", health)
	}
}

// TestResumeSessionFromPostgres is the real resume proof: it connects to
// the Postgres named by WHATSAPP_TEST_DSN, resumes the stored session and
// disconnects without sending anything. It is skipped in CI/local runs
// because it needs the production (or a paired staging) database and a
// live WhatsApp handshake. Run it with the owner's DSN, with Render
// suspended, to prove the cutover:
//
//	WHATSAPP_TEST_DSN='postgres://...' go test ./core/adapter/whatsappsender/ -run TestResumeSessionFromPostgres -v -count=1
func TestResumeSessionFromPostgres(t *testing.T) {
	dsn := os.Getenv("WHATSAPP_TEST_DSN")
	if dsn == "" {
		t.Skip("WHATSAPP_TEST_DSN not set: real resume needs a paired Postgres session")
	}
	sender, err := New(Config{DSN: dsn, ConnectTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	health, err := sender.Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("resume health: connected=%v status=%q account=%q detail=%q", health.Connected, health.Status, health.Account, health.Detail)
	if !health.Connected {
		t.Fatalf("session did not resume: status=%q detail=%q (pair it first; see the Fase 3 report)", health.Status, health.Detail)
	}
}

// TestLiveSendToOwnerNumber is the only live-send test in the repo. It
// sends one "[TESTE InovarApp]" text through the serverless sender to the
// owner's test phone, read from WHATSAPP_TEST_PHONE — the number is NEVER
// written in code, commits, logs or reports (masked form in docs:
// +55 27 9****-3420). Sending to any client number is prohibited.
//
// It is skipped unless both WHATSAPP_TEST_DSN (paired session) and
// WHATSAPP_TEST_PHONE are set, and it must run with the Render service
// suspended, so only one process holds the session. Run:
//
//	WHATSAPP_TEST_DSN='postgres://...' WHATSAPP_TEST_PHONE='+5527999999999' \
//	  go test ./core/adapter/whatsappsender/ -run TestLiveSendToOwnerNumber -v -count=1
//
// (use the owner's test number in place of the placeholder above).
func TestLiveSendToOwnerNumber(t *testing.T) {
	dsn := os.Getenv("WHATSAPP_TEST_DSN")
	phone := os.Getenv("WHATSAPP_TEST_PHONE")
	if dsn == "" || phone == "" {
		t.Skip("WHATSAPP_TEST_DSN/WHATSAPP_TEST_PHONE not set: live sends only go to the owner's test number, never to clients")
	}
	sender, err := New(Config{DSN: dsn, ConnectTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	ctx := context.Background()
	message := "[TESTE InovarApp] Envio de teste do remetente serverless (Vercel). Pode ignorar."
	if err := sender.SendText(ctx, whatsapp.Config{}, phone, message); err != nil {
		t.Fatalf("live test send failed: %v (check pairing and that Render is suspended)", err)
	}
	t.Log("live test message sent to the owner's test number")
}
