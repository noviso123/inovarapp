package webapp

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	qrcode "github.com/skip2/go-qrcode"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

// P1-7: testes de regressão do QR temporário corrigido em 08/10/2026
// (2ed1e4e, d138af4, d265cd6, 950548c, c75fe6b, b2ea49b).
// Aqueles commits chegaram em pares/trincas de mesma mensagem a segundos
// de distância, sem teste que travasse o comportamento: URL do arquivo
// preparada antes do gesto de download no mobile, fallback para salvar a
// imagem, e rastreamento do arquivo temporário. Estes testes travam o
// comportamento final — e a correção de um bug real encontrado ao escrevê-los
// (download desatualizado sobrevivendo a uma regeneração com erro).
// Um commit único por correção (sem pares de mesma mensagem a 2 segundos)
// é o padrão adotado a partir daqui.

// A-21: the QR image alt names the WhatsApp number it encodes, so a
// screen reader user knows which number the code opens.
func TestTeamQRCodeAltIncludesPhoneNumber(t *testing.T) {
	if got := teamQRCodeAlt("(27) 99999-9999"); got != "QR Code do WhatsApp da Inovar Refrigeração: (27) 99999-9999" {
		t.Errorf("QR alt with phone = %q", got)
	}
	if got := teamQRCodeAlt(""); got != "QR Code de alta resolução da Inovar Refrigeração" {
		t.Errorf("QR alt without phone = %q", got)
	}
	p := &serviceCatalogPage{caller: &supabase.Caller{Role: domain.RoleAdmin}, teamQRCodePhone: "(27) 99999-9999", teamQRCodePNG: "data:image/png;base64,AAA"}
	markup := app.HTMLString(p.teamQRCodePanel())
	if !strings.Contains(markup, `alt="QR Code do WhatsApp da Inovar Refrigeração: (27) 99999-9999"`) {
		t.Errorf("QR panel image alt must include the phone number")
	}
}

func mustQRBitmap(t *testing.T, content string) [][]bool {
	t.Helper()
	code, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		t.Fatalf("qrcode.New(%q): %v", content, err)
	}
	bitmap := code.Bitmap()
	if len(bitmap) == 0 {
		t.Fatalf("qrcode.New(%q) returned an empty bitmap", content)
	}
	return bitmap
}

func TestTeamQRCodePNGIsValidSquareImageWithQuietZone(t *testing.T) {
	bitmap := mustQRBitmap(t, "https://wa.me/5527999999999?text=Ol%C3%A1%21")
	encoded, err := teamQRCodePNG(bitmap)
	if err != nil {
		t.Fatalf("teamQRCodePNG: %v", err)
	}
	if !bytes.HasPrefix(encoded, []byte("\x89PNG\r\n\x1a\n")) {
		t.Errorf("teamQRCodePNG should return PNG bytes, got prefix %q", encoded[:8])
	}
	img, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("teamQRCodePNG output is not a decodable PNG: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != bounds.Dy() {
		t.Errorf("QR PNG should be square, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	modules := len(bitmap)
	if bounds.Dx()%modules != 0 {
		t.Errorf("QR PNG width %d should be a whole multiple of the module count %d", bounds.Dx(), modules)
	}
	scale := bounds.Dx() / modules
	if scale < 12 || scale > 128 {
		t.Errorf("QR PNG scale should be clamped to [12,128], got %d", scale)
	}
	if bounds.Dx() < 2000 {
		t.Errorf("QR PNG should stay high resolution (>=2000px), got %dpx", bounds.Dx())
	}
	// The bitmap includes the library's quiet zone, so the first and last
	// module rows/columns must render white ("margem de leitura preservada").
	whiteAt := func(moduleX, moduleY int) bool {
		r, g, b, _ := img.At(moduleX*scale+scale/2, moduleY*scale+scale/2).RGBA()
		return r == 0xffff && g == 0xffff && b == 0xffff
	}
	for _, at := range [][2]int{{0, 0}, {modules - 1, 0}, {0, modules - 1}, {modules - 1, modules - 1}, {modules / 2, 0}} {
		if !whiteAt(at[0], at[1]) {
			t.Errorf("QR PNG quiet zone should be white at module %v", at)
		}
	}
	// A dark module (finder-pattern corner, just inside the quiet zone)
	// must render in the brand dark color, not black or another shade.
	r, g, b, _ := img.At(4*scale+scale/2, 4*scale+scale/2).RGBA()
	if r>>8 != 7 || g>>8 != 19 || b>>8 != 38 {
		t.Errorf("QR PNG dark modules should be #071326, got RGBA(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestTeamQRCodePNGRejectsEmptyBitmap(t *testing.T) {
	for _, bitmap := range [][][]bool{nil, {}} {
		if _, err := teamQRCodePNG(bitmap); err == nil {
			t.Errorf("teamQRCodePNG with %d modules should fail, got no error", len(bitmap))
		}
	}
}

func TestTeamQRCodePNGScaleClamps(t *testing.T) {
	// One module: scale would be 2200, clamped to 128.
	tiny := [][]bool{{true}}
	encoded, err := teamQRCodePNG(tiny)
	if err != nil {
		t.Fatalf("teamQRCodePNG(tiny): %v", err)
	}
	img, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("decode tiny QR PNG: %v", err)
	}
	if img.Bounds().Dx() != 128 || img.Bounds().Dy() != 128 {
		t.Errorf("1-module bitmap should render 128x128, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
	// 200 modules: scale would be 11, clamped to 12.
	huge := make([][]bool, 200)
	for i := range huge {
		huge[i] = make([]bool, 200)
	}
	encoded, err = teamQRCodePNG(huge)
	if err != nil {
		t.Fatalf("teamQRCodePNG(huge): %v", err)
	}
	img, err = png.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("decode huge QR PNG: %v", err)
	}
	if img.Bounds().Dx() != 2400 || img.Bounds().Dy() != 2400 {
		t.Errorf("200-module bitmap should render 2400x2400, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestTeamQRCodeSVGMatchesBitmap(t *testing.T) {
	bitmap := [][]bool{
		{true, false, true},
		{false, true, false},
		{true, false, true},
	}
	svg := teamQRCodeSVG(bitmap)
	for _, expected := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"`,
		`width="3" height="3" viewBox="0 0 3 3"`,
		`fill="#ffffff"`,
		`fill="#071326"`,
		"M0 0h1v1h-1z", "M2 0h1v1h-1z", "M1 1h1v1h-1z", "M0 2h1v1h-1z", "M2 2h1v1h-1z",
	} {
		if !strings.Contains(svg, expected) {
			t.Errorf("QR SVG missing %q: %s", expected, svg)
		}
	}
	for _, unexpected := range []string{"M1 0h1v1h-1z", "M0 1h1v1h-1z"} {
		if strings.Contains(svg, unexpected) {
			t.Errorf("QR SVG should not draw a path for a light module %q: %s", unexpected, svg)
		}
	}
}

func TestTeamQRCodeWhatsAppPayload(t *testing.T) {
	for _, tc := range []struct {
		name    string
		phone   string
		message string
		want    string
		wantErr bool
	}{
		{"formatted number with DDD", "(27) 99999-9999", "", "https://wa.me/5527999999999", false},
		{"number already with country code", "5527999999999", "", "https://wa.me/5527999999999", false},
		{"landline with DDD", "(27) 3333-4444", "", "https://wa.me/552733334444", false},
		{"leading zero is stripped", "027999999999", "", "https://wa.me/5527999999999", false},
		{"message is URL-encoded", "(27) 99999-9999", "Olá! Gostaria de agendar.", "https://wa.me/5527999999999?text=Ol%C3%A1%21+Gostaria+de+agendar.", false},
		{"blank message adds no query", "(27) 99999-9999", "   ", "https://wa.me/5527999999999", false},
		{"too short", "9999", "", "", true},
		{"empty", "", "", "", true},
		{"too long", "55123456789012345", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := teamQRCodeWhatsAppPayload(tc.phone, tc.message)
			if tc.wantErr {
				if err == nil {
					t.Errorf("teamQRCodeWhatsAppPayload(%q) should fail, got %q", tc.phone, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("teamQRCodeWhatsAppPayload(%q): %v", tc.phone, err)
			}
			if got != tc.want {
				t.Errorf("teamQRCodeWhatsAppPayload(%q, %q) = %q, want %q", tc.phone, tc.message, got, tc.want)
			}
		})
	}
}

func TestNormalizeBusinessPhone(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"(27) 99999-9999", "5527999999999"},
		{"27 99999 9999", "5527999999999"},
		{"+55 (27) 99999-9999", "5527999999999"},
		{"027999999999", "5527999999999"},
		{"5527999999999", "5527999999999"},
		{"", ""},
		{"abc", ""},
	} {
		if got := normalizeBusinessPhone(tc.in); got != tc.want {
			t.Errorf("normalizeBusinessPhone(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// P2-2: os modos Contato/Site/Personalizado foram removidos — o QR da
// empresa é só WhatsApp por decisão do usuário (5191cb3 removeu o cartão
// de contato e c75fe6b simplificou a ferramenta para número do WhatsApp
// + download do PNG). O nome do arquivo e o rótulo são fixos.
func TestTeamQRCodeFilenameAndModeLabel(t *testing.T) {
	if got := teamQRCodeFilename("png"); got != "inovarapp-qr-whatsapp.png" {
		t.Errorf("teamQRCodeFilename(\"png\") = %q, want %q", got, "inovarapp-qr-whatsapp.png")
	}
	if got := teamQRCodeModeLabel(); got != "Destino: conversa no WhatsApp comercial" {
		t.Errorf("teamQRCodeModeLabel() = %q, want %q", got, "Destino: conversa no WhatsApp comercial")
	}
}

// P2-2: guarda contra a ressurreição dos modos mortos — o painel não
// pode oferecer seletor de modo nem mencionar os destinos removidos.
func TestTeamQRCodePanelHasNoDeadModes(t *testing.T) {
	page := teamQRAdminPage()
	page.generateTeamQRCode()
	markup := app.HTMLString(page.teamQRCodePanel())
	for _, dead := range []string{"vCard", "personalizado", "contato da empresa", "site do InovarApp", "<select"} {
		if strings.Contains(markup, dead) {
			t.Errorf("QR panel should not mention removed mode %q: %s", dead, markup)
		}
	}
}

func teamQRAdminPage() *serviceCatalogPage {
	return &serviceCatalogPage{
		caller:            &supabase.Caller{Role: domain.RoleAdmin},
		teamProfile:       domain.TechnicianProfile{BusinessName: "Inovar Refrigeração", Phone: "(27) 99999-9999"},
		teamQRCodePhone:   "(27) 99999-9999",
		teamQRCodeMessage: "Olá! Gostaria de agendar um atendimento.",
	}
}

func TestGenerateTeamQRCodePreparesPNGAndDownload(t *testing.T) {
	page := teamQRAdminPage()
	page.generateTeamQRCode()
	if page.teamQRCodeError != "" {
		t.Fatalf("generateTeamQRCode: %s", page.teamQRCodeError)
	}
	if !strings.HasPrefix(page.teamQRCodePNG, "data:image/png;base64,") {
		t.Errorf("generated QR PNG should be a PNG data URL, got %q", page.teamQRCodePNG[:min(40, len(page.teamQRCodePNG))])
	}
	if _, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(page.teamQRCodePNG, "data:image/png;base64,")); err != nil {
		t.Errorf("generated QR PNG is not valid base64: %v", err)
	}
	// In the native (non-WASM) build the download URL falls back to the
	// same data URL; in WASM it is a blob: URL prepared before the tap.
	// Either way the download must be set, non-empty and decodable or a blob.
	if page.teamQRCodeDownload == "" {
		t.Errorf("generated QR should prepare a download URL")
	}
	if page.teamQRCodeDownload != page.teamQRCodePNG && !strings.HasPrefix(page.teamQRCodeDownload, "blob:") {
		t.Errorf("download URL should be the PNG data URL or a blob: URL, got %q", page.teamQRCodeDownload[:min(40, len(page.teamQRCodeDownload))])
	}
	if !strings.HasPrefix(page.teamQRCodePayload, "https://wa.me/5527999999999?text=") {
		t.Errorf("generated QR payload should be the WhatsApp link, got %q", page.teamQRCodePayload)
	}
	if !strings.Contains(page.teamQRCodeSVG, "<svg") {
		t.Errorf("generated QR should also prepare the SVG")
	}
}

func TestGenerateTeamQRCodeErrorClearsStaleDownload(t *testing.T) {
	page := teamQRAdminPage()
	page.generateTeamQRCode()
	if page.teamQRCodeDownload == "" {
		t.Fatalf("setup: first generation should prepare a download URL")
	}
	// A failed regeneration must not leave the previous file behind:
	// the panel hides the links (PNG is empty) but the stale download URL
	// used to survive, leaking the blob: URL in WASM.
	page.teamQRCodePhone = "123"
	page.generateTeamQRCode()
	if page.teamQRCodeError == "" {
		t.Fatalf("generateTeamQRCode with an invalid phone should set an error")
	}
	for name, value := range map[string]string{
		"teamQRCodePNG":      page.teamQRCodePNG,
		"teamQRCodeSVG":      page.teamQRCodeSVG,
		"teamQRCodePayload":  page.teamQRCodePayload,
		"teamQRCodeDownload": page.teamQRCodeDownload,
	} {
		if value != "" {
			t.Errorf("failed generation should clear %s, got %q", name, value)
		}
	}
}

func TestTeamQRCodePanelShowsDownloadAndSaveFallback(t *testing.T) {
	page := teamQRAdminPage()
	page.generateTeamQRCode()
	markup := app.HTMLString(page.teamQRCodePanel())
	for _, expected := range []string{
		`id="team-qr-code"`,
		"Baixar PNG em alta resolução",
		`download="inovarapp-qr-whatsapp.png"`,
		"Abrir PNG para salvar",
		`target="_blank"`,
		`rel="noopener"`,
		"Salvar em Arquivos",
	} {
		if !strings.Contains(markup, expected) {
			t.Errorf("QR panel missing %q: %s", expected, markup)
		}
	}
	// Both links must point at the prepared download URL, not at the
	// preview data URL field (d138af4: file download with fallback).
	if strings.Count(markup, `href="data:image/png;base64,`) < 2 {
		t.Errorf("QR panel should link both actions to the prepared download URL: %s", markup)
	}
	// Before any generation there is no download link at all.
	fresh := teamQRAdminPage()
	if markup := app.HTMLString(fresh.teamQRCodePanel()); strings.Contains(markup, "Baixar PNG") {
		t.Errorf("QR panel must not offer a download before generation: %s", markup)
	}
}

func TestTeamQRCodePanelHiddenWithoutTeamRole(t *testing.T) {
	for _, caller := range []*supabase.Caller{
		nil,
		{Role: domain.RoleCustomer},
	} {
		page := &serviceCatalogPage{caller: caller}
		markup := app.HTMLString(page.teamQRCodePanel())
		if strings.Contains(markup, "Gerar QR Code") || strings.Contains(markup, "team-qr-code") {
			t.Errorf("QR panel should be hidden for caller %v, got: %s", caller, markup)
		}
	}
	technician := &serviceCatalogPage{caller: &supabase.Caller{Role: domain.RoleTechnician}}
	if markup := app.HTMLString(technician.teamQRCodePanel()); !strings.Contains(markup, "Gerar QR Code") {
		t.Errorf("QR panel should be visible to technicians, got: %s", markup)
	}
}

// Native build: the download helpers degrade to the data-URL fallback
// (the WASM build creates a blob: URL instead; covered by the panel test
// above asserting blob: or data: URLs). Must not panic on any input.
func TestPrepareQRCodeDownloadNativeReturnsFallback(t *testing.T) {
	fallback := "data:image/png;base64,AAAA"
	if got := prepareQRCodeDownload([]byte{0x89, 0x50, 0x4e, 0x47}, fallback); got != fallback {
		t.Errorf("prepareQRCodeDownload should return the fallback in the native build, got %q", got)
	}
	if got := prepareQRCodeDownload(nil, fallback); got != fallback {
		t.Errorf("prepareQRCodeDownload(nil) should return the fallback, got %q", got)
	}
	for _, value := range []string{"", "blob:https://example.com/abc", fallback} {
		releaseQRCodeDownload(value) // must not panic
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
