package whatsapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizePhoneUsesLegacyBrazilRules(t *testing.T) {
	cases := []struct {
		input string
		want  string
		valid bool
	}{
		{"(27) 99999-1234", "5527999991234", true},
		{"+55 27 99999-1234", "5527999991234", true},
		{"1 415 555 0100", "5514155550100", true},
		{"12345", "12345", false},
	}
	for _, test := range cases {
		got, valid := NormalizePhone(test.input)
		if got != test.want || valid != test.valid {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q, %v", test.input, got, valid, test.want, test.valid)
		}
	}
}

func TestSenderUsesWhatsAppGoServiceAndPreservesUTF8(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/inovar/messages" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer proprio-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["to"] != "5527999991234@s.whatsapp.net" || body["text"] != "Olá, João!" {
			t.Errorf("body = %#v", body)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	sender := Sender{HTTPClient: server.Client()}
	err := sender.SendText(context.Background(), Config{
		ProprioURL: server.URL, ProprioToken: "proprio-key", ProprioSession: "inovar",
	}, "(27) 99999-1234", "Olá, João!")
	if err != nil {
		t.Fatal(err)
	}
}

func TestSenderSendsPDFByProprioWithCaption(t *testing.T) {
	var gotCaption, gotTo, gotFilename, gotContent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/inovar/messages" || r.Method != http.MethodPost {
			t.Errorf("request=%s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatal(err)
		}
		gotTo = r.FormValue("to")
		gotCaption = r.FormValue("caption")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		gotFilename = header.Filename
		content, _ := io.ReadAll(file)
		gotContent = string(content)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	// Serve o documento baixado pelo sender na mesma URL assinada do teste.
	doc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("%PDF-1.7 documento de teste"))
	}))
	defer doc.Close()

	sender := Sender{HTTPClient: doc.Client()}
	delivery, err := sender.SendDocumentWithResult(context.Background(), Config{ProprioURL: server.URL, ProprioToken: "proprio-key", ProprioSession: "inovar"}, "(27) 99999-1234", "Sua OS foi concluída", doc.URL+"/signed.pdf", "OS_João.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !delivery.Attached || delivery.LinkSent {
		t.Fatalf("delivery=%+v; expected PDF attachment", delivery)
	}
	if gotTo != "5527999991234@s.whatsapp.net" || gotCaption != "Sua OS foi concluída" || gotFilename != "OS_João.pdf" || !strings.HasPrefix(gotContent, "%PDF-") {
		t.Errorf("multipart recebido: to=%q caption=%q filename=%q content=%q", gotTo, gotCaption, gotFilename, gotContent[:12])
	}
}

func TestSenderFallsBackToSignedLinkWhenProprioMediaFails(t *testing.T) {
	var text string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/documento-indisponivel.pdf" {
			_, _ = w.Write([]byte("%PDF-1.7 documento de teste"))
			return
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		text = body["text"]
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	// Upload multipart falha (502); o fallback envia o link como texto.
	sender := Sender{HTTPClient: server.Client()}
	delivery, err := sender.SendDocumentWithResult(context.Background(), Config{ProprioURL: server.URL, ProprioToken: "proprio-key", ProprioSession: "inovar"}, "27999991234", "Ordem concluída", server.URL+"/documento-indisponivel.pdf", "OS.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if delivery.Attached || !delivery.LinkSent {
		t.Fatalf("delivery=%+v; expected signed-link fallback", delivery)
	}
	if text != "Ordem concluída\n\n📎 Documento: "+server.URL+"/documento-indisponivel.pdf" {
		t.Fatalf("fallback text=%q", text)
	}
}

func TestNormalizePhoneExtraBrazilCases(t *testing.T) {
	cases := []struct {
		input string
		want  string
		valid bool
	}{
		{"5527999991234", "5527999991234", true},
		{"27 3333-4444", "552733334444", true},
		{"27999991234", "5527999991234", true},
		{"", "", false},
		{"999", "999", false},
	}
	for _, test := range cases {
		got, valid := NormalizePhone(test.input)
		if got != test.want || valid != test.valid {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q, %v", test.input, got, valid, test.want, test.valid)
		}
	}
}

func TestSenderSendTextValidationErrors(t *testing.T) {
	sender := Sender{}
	cfg := Config{ProprioURL: "http://localhost:1", ProprioToken: "k", ProprioSession: "inovar"}
	if err := sender.SendText(context.Background(), cfg, "123", "oi"); err == nil || !strings.Contains(err.Error(), "telefone") {
		t.Errorf("invalid phone err=%v", err)
	}
	if err := sender.SendText(context.Background(), cfg, "(27) 99999-1234", "   "); err == nil || !strings.Contains(err.Error(), "mensagem") {
		t.Errorf("empty message err=%v", err)
	}
	if err := sender.SendText(context.Background(), Config{}, "(27) 99999-1234", "oi"); err == nil || !strings.Contains(err.Error(), "nao configurado") {
		t.Errorf("unconfigured err=%v", err)
	}
}

func TestSenderProprioConfigAndDefaultSession(t *testing.T) {
	sender := Sender{}
	if sender.proprioConfigured(Config{ProprioURL: "http://x", ProprioToken: "k"}) {
		t.Error("missing session must not be configured")
	}
	if sender.proprioConfigured(Config{ProprioURL: "http://x", ProprioToken: "k", ProprioSession: "inovar"}) != true {
		t.Error("full config must be configured")
	}
	if got := sender.proprioSession(Config{}); got != "inovar" {
		t.Errorf("default session=%q", got)
	}
	if got := sender.proprioSession(Config{ProprioSession: "  loja  "}); got != "loja" {
		t.Errorf("session=%q", got)
	}
}

func TestSenderSendTextProprioFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	sender := Sender{HTTPClient: server.Client()}
	err := sender.SendText(context.Background(), Config{ProprioURL: server.URL, ProprioToken: "k", ProprioSession: "inovar"}, "(27) 99999-1234", "oi")
	// Mapeamento do provedor (W-06/W-07): o erro preserva o status HTTP em
	// vez do genérico "falha sistema proprio".
	var provider *ProviderError
	if err == nil || !errors.As(err, &provider) || provider.Status != http.StatusBadGateway || !strings.Contains(err.Error(), "sistema proprio WhatsApp (HTTP 502)") {
		t.Errorf("err=%v", err)
	}
}

func TestSenderSendDocumentValidationAndDefaultFilename(t *testing.T) {
	sender := Sender{}
	cfg := Config{ProprioURL: "http://localhost:1", ProprioToken: "k", ProprioSession: "inovar"}
	if _, err := sender.SendDocumentWithResult(context.Background(), cfg, "123", "m", "http://x/d.pdf", "d.pdf"); err == nil {
		t.Error("invalid phone must fail")
	}
	if _, err := sender.SendDocumentWithResult(context.Background(), cfg, "(27) 99999-1234", "m", "  ", "d.pdf"); err == nil || !strings.Contains(err.Error(), "documento") {
		t.Errorf("empty url err=%v", err)
	}
	if _, err := sender.SendDocumentWithResult(context.Background(), Config{}, "(27) 99999-1234", "m", "http://x/d.pdf", "d.pdf"); err == nil {
		t.Error("unconfigured must fail")
	}
	// Nome vazio vira "Inovar.pdf" no anexo multipart.
	var gotFilename string
	proprio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatal(err)
		}
		_, header, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		gotFilename = header.Filename
		w.WriteHeader(http.StatusOK)
	}))
	defer proprio.Close()
	doc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("%PDF-1.7 x"))
	}))
	defer doc.Close()
	delivery, err := sender.SendDocumentWithResult(context.Background(), Config{ProprioURL: proprio.URL, ProprioToken: "k", ProprioSession: "inovar"}, "(27) 99999-1234", "m", doc.URL+"/d.pdf", "")
	if err != nil || !delivery.Attached || gotFilename != "Inovar.pdf" {
		t.Fatalf("delivery=%+v filename=%q err=%v", delivery, gotFilename, err)
	}
}

func TestSenderDownloadDocumentRejectsNon2xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	sender := Sender{HTTPClient: server.Client()}
	if _, err := sender.downloadDocument(context.Background(), server.URL+"/missing.pdf"); err == nil || !strings.Contains(err.Error(), "baixar") {
		t.Errorf("err=%v", err)
	}
}

func TestSenderMapsProviderErrorWithStatusAndBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"not_connected","message":"session is not connected"}`))
	}))
	defer server.Close()

	err := Sender{HTTPClient: server.Client()}.SendText(context.Background(), Config{
		ProprioURL: server.URL, ProprioToken: "test-token", ProprioSession: "inovar",
	}, "27999991234", "olá")
	if err == nil {
		t.Fatal("expected a provider error, got nil")
	}
	var provider *ProviderError
	if !errors.As(err, &provider) {
		t.Fatalf("error is not a ProviderError: %T %v", err, err)
	}
	if provider.Status != http.StatusBadGateway {
		t.Fatalf("status=%d, want 502", provider.Status)
	}
	if !strings.Contains(err.Error(), "not_connected") {
		t.Fatalf("error lost the provider body: %v", err)
	}
}
