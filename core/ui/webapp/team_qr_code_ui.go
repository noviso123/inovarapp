package webapp

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"strings"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	qrcode "github.com/skip2/go-qrcode"
	"inovarapp/core/domain"
)

const teamQRCodeWhatsAppFilename = "inovarapp-qr-whatsapp"

func (p *serviceCatalogPage) canUseTeamQRCode() bool {
	return p != nil && p.caller != nil && (p.caller.Role == domain.RoleAdmin || p.caller.Role == domain.RoleTechnician)
}

func (p *serviceCatalogPage) teamQRCodePanel() app.UI {
	if !p.canUseTeamQRCode() {
		return app.Div()
	}
	if p.teamQRCodePhone == "" && p.teamQRCodeMessage == "" {
		p.teamQRCodePhone = p.teamProfile.Phone
		p.teamQRCodeMessage = "Olá! Gostaria de agendar um atendimento com a Inovar Refrigeração."
	}

	configuration := []app.UI{}
	configuration = append(configuration,
		app.Label().Class("auth-field").Body(
			app.Text("Número do WhatsApp da empresa"),
			app.Input().Type("tel").Value(p.teamQRCodePhone).Placeholder("Ex.: (27) 99999-9999").OnChange(p.changeTeamQRCodePhone),
		),
		app.Label().Class("auth-field").Body(
			app.Text("Mensagem inicial (opcional)"),
			app.Textarea().Rows(4).Text(p.teamQRCodeMessage).Placeholder("Olá! Gostaria de agendar uma manutenção.").OnChange(p.changeTeamQRCodeMessage),
		),
		app.P().Class("team-qr__hint").Body(app.Text("Informe o número com DDD. Para outro país, inclua o código do país. Ao ler o QR, a conversa abre com a mensagem preenchida; o cliente confirma o envio no WhatsApp.")),
	)
	configuration = append(configuration,
		app.Button().Class("auth-submit team-qr__generate").Type("button").OnClick(p.generateTeamQRCodeClick).Body(app.Text("Gerar QR Code")),
	)

	previewContent := []app.UI{
		app.P().Class("team-qr__preview-label").Body(app.Text(teamQRCodeModeLabel())),
	}
	if p.teamQRCodeError != "" {
		previewContent = append(previewContent, app.Div().Class("portal-section__error").Role("alert").Body(app.Text(p.teamQRCodeError)))
	} else if p.teamQRCodePNG != "" {
		previewContent = append(previewContent,
			app.Img().Class("team-qr__image").Src(p.teamQRCodePNG).Alt(teamQRCodeAlt(p.teamQRCodePhone)),
			app.P().Class("team-qr__scan-note").Body(app.Text("Alto contraste, margem de leitura preservada e sem elementos sobre o código.")),
			app.Div().Class("team-qr__downloads").Body(
				app.A().Class("auth-submit team-qr__download").Href(p.teamQRCodeDownload).Attr("download", teamQRCodeFilename("png")).Body(app.Text("Baixar PNG em alta resolução")),
				app.A().Class("auth-link team-qr__download").Href(p.teamQRCodeDownload).Target("_blank").Rel("noopener").Body(app.Text("Abrir PNG para salvar")),
			),
			app.P().Class("team-qr__hint").Body(app.Text("PNG em alta resolução. Se o iPhone abrir a imagem em vez de baixar, use Compartilhar e Salvar em Arquivos ou Salvar Imagem.")),
		)
	}

	return app.Section().ID("team-qr-code").Class("team-qr").Body(
		app.Div().Class("team-view-heading").Body(
			app.Div().Body(
				app.P().Class("catalog__eyebrow").Body(app.Text("MATERIAL DE DIVULGAÇÃO")),
				&teamSectionHeading{page: p, level: 2, className: "catalog__title", text: "QR Code da empresa", focusTarget: true},
				app.P().Class("portal-section__intro").Body(app.Text("Gere e baixe seu QR Code temporário. O código é preparado neste dispositivo, sem salvar no banco e sem precisar de conexão para gerar ou baixar. Informe o número do WhatsApp, gere e baixe o PNG.")),
			),
		),
		app.Div().Class("team-qr__layout").Body(
			app.Div().Class("team-qr__configuration").Body(
				app.H3().Body(app.Text("WhatsApp")),
				app.Div().Class("team-qr__fields").Body(configuration...),
			),
			app.Div().Class("team-qr__preview").Body(previewContent...),
		),
	)
}

func (p *serviceCatalogPage) generateTeamQRCodeClick(ctx app.Context, event app.Event) {
	event.PreventDefault()
	if !p.canUseTeamQRCode() {
		return
	}
	p.generateTeamQRCode()
	ctx.Update()
}

func (p *serviceCatalogPage) generateTeamQRCode() {
	content, err := teamQRCodeWhatsAppPayload(p.teamQRCodePhone, p.teamQRCodeMessage)
	if err != nil {
		p.clearTeamQRCodeGenerated()
		p.teamQRCodeError = err.Error()
		return
	}
	code, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		p.clearTeamQRCodeGenerated()
		p.teamQRCodeError = "Não foi possível gerar este QR Code. Use um link ou texto mais curto."
		return
	}
	bitmap := code.Bitmap()
	if len(bitmap) == 0 {
		p.clearTeamQRCodeGenerated()
		p.teamQRCodeError = "Não foi possível gerar o QR Code."
		return
	}

	svg := teamQRCodeSVG(bitmap)
	pngBytes, err := teamQRCodePNG(bitmap)
	if err != nil {
		p.clearTeamQRCodeGenerated()
		p.teamQRCodeError = "Não foi possível preparar o arquivo PNG. Tente novamente."
		return
	}
	p.teamQRCodePayload = content
	p.teamQRCodeSVG = svg
	p.teamQRCodePNG = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	releaseQRCodeDownload(p.teamQRCodeDownload)
	p.teamQRCodeDownload = prepareQRCodeDownload(pngBytes, p.teamQRCodePNG)
	p.teamQRCodeError = ""
}

// clearTeamQRCodeGenerated discards a previously generated code, including
// its download URL, so a failed regeneration never leaves a stale file
// (or a stale blob: URL) behind for the next attempt.
func (p *serviceCatalogPage) clearTeamQRCodeGenerated() {
	releaseQRCodeDownload(p.teamQRCodeDownload)
	p.teamQRCodePNG, p.teamQRCodeSVG, p.teamQRCodePayload, p.teamQRCodeDownload = "", "", "", ""
}

func (p *serviceCatalogPage) changeTeamQRCodePhone(ctx app.Context, event app.Event) {
	if !p.canUseTeamQRCode() {
		return
	}
	p.teamQRCodePhone = event.Get("target").Get("value").String()
	p.generateTeamQRCode()
	ctx.Update()
}

func (p *serviceCatalogPage) changeTeamQRCodeMessage(ctx app.Context, event app.Event) {
	if !p.canUseTeamQRCode() {
		return
	}
	p.teamQRCodeMessage = event.Get("target").Get("value").String()
	p.generateTeamQRCode()
	ctx.Update()
}

func teamQRCodeAlt(phone string) string {
	if number := strings.TrimSpace(phone); number != "" {
		return "QR Code do WhatsApp da Inovar Refrigeração: " + number
	}
	return "QR Code de alta resolução da Inovar Refrigeração"
}

func teamQRCodeWhatsAppPayload(number, message string) (string, error) {
	phone := normalizeBusinessPhone(number)
	if len(phone) < 10 || len(phone) > 15 {
		return "", fmt.Errorf("Informe um número válido do WhatsApp com DDD e, para outro país, o código do país.")
	}
	link := "https://wa.me/" + phone
	if text := strings.TrimSpace(message); text != "" {
		link += "?" + url.Values{"text": {text}}.Encode()
	}
	return link, nil
}

func teamQRCodeSVG(bitmap [][]bool) string {
	var path strings.Builder
	for y, row := range bitmap {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	size := len(bitmap)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="100%%" height="100%%" fill="#ffffff"/><path fill="#071326" d="%s"/></svg>`, size, size, size, size, path.String())
}

func teamQRCodePNG(bitmap [][]bool) ([]byte, error) {
	modules := len(bitmap)
	if modules == 0 {
		return nil, fmt.Errorf("empty QR bitmap")
	}
	scale := 2200 / modules
	if scale < 12 {
		scale = 12
	}
	if scale > 128 {
		scale = 128
	}
	size := modules * scale
	img := image.NewPaletted(image.Rect(0, 0, size, size), color.Palette{color.White, color.RGBA{R: 7, G: 19, B: 38, A: 255}})
	for y, row := range bitmap {
		for x, dark := range row {
			if !dark {
				continue
			}
			for py := y * scale; py < (y+1)*scale; py++ {
				start := img.PixOffset(x*scale, py)
				for px := 0; px < scale; px++ {
					img.Pix[start+px] = 1
				}
			}
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

// The company QR is WhatsApp-only by design (see the commit history:
// the contact-card option was removed in 5191cb3 and the tool was
// simplified to a WhatsApp number + PNG download in c75fe6b). The
// filename and label are therefore fixed, not mode-dependent.
func teamQRCodeFilename(extension string) string {
	return teamQRCodeWhatsAppFilename + "." + extension
}

func teamQRCodeModeLabel() string {
	return "Destino: conversa no WhatsApp comercial"
}

func normalizeBusinessPhone(value string) string {
	var digits strings.Builder
	for _, char := range value {
		if char >= '0' && char <= '9' {
			digits.WriteRune(char)
		}
	}
	phone := strings.TrimLeft(digits.String(), "0")
	if len(phone) == 10 || len(phone) == 11 {
		phone = "55" + phone
	}
	return phone
}
