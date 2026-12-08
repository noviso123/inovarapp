package pdf

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/phpdave11/gofpdf"
	"inovarapp/core/domain"
)

type ServiceOrderData struct {
	Client    domain.Client
	Appliance domain.Appliance
	Record    domain.MaintenanceRecord
	Profile   domain.TechnicianProfile
}

func GenerateServiceOrder(data ServiceOrderData, clientSignature ClientSignature) ([]byte, error) {
	return BuildServiceOrderPDF(data.Client, data.Appliance, data.Record, data.Profile, clientSignature)
}

// BuildServiceOrderPDF reproduces the one-page A4 service receipt and warranty
// document used by the existing app, including its official brand artwork.
// clientSignature is the customer's drawn approval from a signed budget
// (F-02); when empty, the PDF prints "Aguardando assinatura do cliente".
func BuildServiceOrderPDF(client domain.Client, appliance domain.Appliance, record domain.MaintenanceRecord, profile domain.TechnicianProfile, clientSignature ClientSignature) ([]byte, error) {
	header, err := serviceOrderAssets.ReadFile("assets/INOVAR_HEADER_PDF.png")
	if err != nil {
		return nil, err
	}
	footer, err := serviceOrderAssets.ReadFile("assets/INOVAR_FOOTER_PDF.png")
	if err != nil {
		return nil, err
	}
	signature, err := serviceOrderAssets.ReadFile("assets/INOVAR_SIGNATURE_GABRIEL_PDF.png")
	if err != nil {
		return nil, err
	}
	regular, err := serviceOrderAssets.ReadFile("assets/DejaVuSansCondensed.ttf")
	if err != nil {
		return nil, err
	}
	bold, err := serviceOrderAssets.ReadFile("assets/DejaVuSansCondensed-Bold.ttf")
	if err != nil {
		return nil, err
	}

	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(8, 8, 8)
	pdf.SetAutoPageBreak(false, 8)
	pdf.AddUTF8FontFromBytes("DejaVu", "", regular)
	pdf.AddUTF8FontFromBytes("DejaVu", "B", bold)
	pdf.AddPage()
	pdf.RegisterImageOptionsReader("inovar-header", gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, bytes.NewReader(header))
	pdf.RegisterImageOptionsReader("inovar-footer", gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, bytes.NewReader(footer))
	if pdf.Error() != nil {
		return nil, pdf.Error()
	}

	navy, ink, line := []int{9, 30, 78}, []int{35, 39, 48}, []int{130, 135, 145}
	y := 61.0
	pdf.SetTextColor(navy[0], navy[1], navy[2])
	pdf.SetFont("DejaVu", "B", 16)
	pdf.SetXY(10, y)
	pdf.CellFormat(190, 7, "ORDEM DE SERVIÇO E GARANTIA", "", 0, "C", false, 0, "")
	y += 8
	// F-09: only a completed service is a real service order. Anything else
	// is a preview: the banner says so and the warranty counts from the
	// completion that has not happened yet.
	isPreview := record.Status != domain.MaintenanceCompleted
	if isPreview {
		pdf.SetTextColor(180, 60, 30)
		pdf.SetFont("DejaVu", "B", 9)
		pdf.SetXY(10, y)
		pdf.CellFormat(190, 5, "PRÉVIA — SERVIÇO NÃO CONCLUÍDO", "", 0, "C", false, 0, "")
		y += 6
	}
	pdf.SetTextColor(ink[0], ink[1], ink[2])
	pdf.SetFont("DejaVu", "", 8.2)
	labelLine(pdf, "Data de conclusão:", formatDate(firstNonEmpty(record.CompletionDate, record.Date)), 17, y, 76)
	// F-15: the OS number is a UUID fragment, not a sequence — label it as a
	// reference so nobody reads it as a sequential number.
	labelLine(pdf, "OS ref.:", strings.ToUpper(lastChars(safe(record.ID), 8)), 130, y, 64)
	y += 8
	labelLine(pdf, "Cliente:", safe(client.Name), 17, y, 84)
	labelLine(pdf, "CNPJ:", safe(profile.CNPJ), 124, y, 70)
	y += 8
	// F-04: phone and document share a row; it is skipped when both are missing.
	if phone := strings.TrimSpace(client.Phone); phone != "" || strings.TrimSpace(ptrString(client.Document)) != "" {
		if phone != "" {
			labelLine(pdf, "Telefone:", phone, 17, y, 84)
		}
		if document := strings.TrimSpace(ptrString(client.Document)); document != "" {
			labelLine(pdf, "Documento:", document, 124, y, 70)
		}
		y += 8
	}
	address := joinNonEmpty(ptrString(client.Address), ptrString(client.Neighborhood), ptrString(client.City))
	if address == "" {
		address = "Não informado"
	}
	labelLine(pdf, "Endereço:", address, 17, y, 177)
	y += 6
	equipment := joinNonEmpty(appliance.Brand, ptrString(appliance.Model))
	if equipment == "" {
		equipment = "Não informado"
	}
	labelLine(pdf, "Equipamento:", fmt.Sprintf("%s — %s BTUs (%s)", equipment, safe(appliance.CapacityBTU), safe(appliance.Room)), 17, y, 177)
	y += 10

	// F-13: measure the service box with SplitText before drawing it, so a
	// long description or checklist grows the box (and the page) instead of
	// overlapping the next section. The caps keep the box inside one page;
	// anything beyond them is truncated with "…".
	pdf.SetFont("DejaVu", "B", 8.5)
	serviceLines := truncateLines(pdf.SplitText(strings.ToUpper(safe(string(record.ServiceType))), 116), maxServiceDescriptionLines)
	descHeight := float64(len(serviceLines)) * 4.2
	leftItems, rightItems := serviceChecklistLines(pdf, record)
	checklistStart := math.Max(18, 6+descHeight+4)
	checklistColumnHeight := func(items [][]string) float64 {
		height := 0.0
		for _, item := range items {
			height += float64(len(item))*4 + 4
		}
		if len(items) > 0 {
			height -= 4
		}
		return height
	}
	contentEnd := math.Max(6+descHeight, checklistStart+math.Max(checklistColumnHeight(leftItems), checklistColumnHeight(rightItems)))
	serviceBoxHeight := math.Max(50, contentEnd+4)
	y = ensureServiceOrderSpace(pdf, y, 10+serviceBoxHeight)
	sectionBar(pdf, "SERVIÇO REALIZADO", y, navy)
	y += 10
	pdf.SetDrawColor(line[0], line[1], line[2])
	pdf.SetFillColor(255, 255, 255)
	pdf.RoundedRect(16, y, 178, serviceBoxHeight, 1.5, "1234", "FD")
	pdf.SetTextColor(ink[0], ink[1], ink[2])
	pdf.SetFont("DejaVu", "B", 8.5)
	pdf.SetXY(22, y+6)
	pdf.MultiCell(116, 4.2, strings.Join(serviceLines, "\n"), "", "L", false)
	pdf.SetFont("DejaVu", "", 7.5)
	pdf.SetXY(145, y+6)
	pdf.CellFormat(43, 4, "Data: "+formatDate(firstNonEmpty(record.CompletionDate, record.Date)), "", 0, "R", false, 0, "")
	leftY, rightY := y+checklistStart, y+checklistStart
	pdf.SetFont("DejaVu", "", 7)
	for _, item := range leftItems {
		pdf.SetXY(22, leftY)
		pdf.MultiCell(84, 4, strings.Join(item, "\n"), "", "L", false)
		leftY += float64(len(item))*4 + 4
	}
	for _, item := range rightItems {
		pdf.SetXY(110, rightY)
		pdf.MultiCell(78, 4, strings.Join(item, "\n"), "", "L", false)
		rightY += float64(len(item))*4 + 4
	}
	y += serviceBoxHeight + 8

	// F-04: notes and attachments extend the values box; their height is
	// measured with SplitText before the box is drawn.
	notesLines := []string{}
	if notes := strings.TrimSpace(ptrString(record.Notes)); notes != "" {
		notesLines = truncateLines(pdf.SplitText("Observações: "+notes, 166), maxServiceOrderNotesLines)
	}
	attachmentLines := []string{}
	if names := serviceOrderAttachmentNames(record.Attachments); len(names) > 0 {
		attachmentLines = truncateLines(pdf.SplitText("Anexos/fotos: "+strings.Join(names, ", "), 166), maxServiceOrderAttachmentLines)
	}
	valuesExtra := 0.0
	if len(notesLines) > 0 {
		valuesExtra += float64(len(notesLines))*4 + 2
	}
	if len(attachmentLines) > 0 {
		valuesExtra += float64(len(attachmentLines))*4 + 2
	}
	valuesHeight := 38 + valuesExtra
	// F-13: the values box moves to a fresh page instead of colliding with
	// the footer when the service box already used the page.
	y = ensureServiceOrderSpace(pdf, y, valuesHeight)
	pdf.SetFillColor(239, 243, 249)
	pdf.SetDrawColor(line[0], line[1], line[2])
	pdf.RoundedRect(16, y, 178, valuesHeight, 1.5, "1234", "FD")
	pdf.SetTextColor(navy[0], navy[1], navy[2])
	pdf.SetFont("DejaVu", "B", 8.5)
	pdf.SetXY(22, y+5)
	pdf.CellFormat(166, 4, "VALORES E GARANTIA", "", 0, "L", false, 0, "")
	pdf.SetTextColor(ink[0], ink[1], ink[2])
	pdf.SetFont("DejaVu", "", 7.5)
	labor := record.Price
	if record.LaborPrice != nil {
		labor = *record.LaborPrice
	} else if record.PartsPrice != nil {
		labor = record.Price - *record.PartsPrice
	}
	// F-18: labor is never negative — parts costing more than the total must
	// not print a negative labor line — and is rounded to cents.
	labor = domain.RoundToCents(math.Max(0, labor))
	parts := 0.0
	if record.PartsPrice != nil {
		parts = *record.PartsPrice
	}
	pdf.SetXY(22, y+13)
	pdf.CellFormat(80, 4, "Mão de obra: "+formatMoney(labor), "", 0, "L", false, 0, "")
	materials := serviceOrderMaterials(parts, record.PartsUsed)
	pdf.SetXY(105, y+13)
	pdf.MultiCell(83, 4, materials, "", "L", false)
	pdf.SetFont("DejaVu", "B", 7.5)
	pdf.SetXY(22, y+22)
	pdf.CellFormat(166, 4, fmt.Sprintf("Valor total: %s — %s", formatMoney(record.Price), safe(string(record.PaymentMethod))), "", 0, "L", false, 0, "")
	pdf.SetFont("DejaVu", "", 7.5)
	pdf.SetXY(105, y+22)
	// F-28: PIX and warranty defaults live in settings, not here. An empty
	// key prints "Não informado" and a missing type is omitted, instead of
	// inventing a key or a "(Não informado)".
	pdf.CellFormat(83, 4, formatTechnicianPIX(profile), "", 0, "L", false, 0, "")
	warrantyDays := record.WarrantyDays
	if warrantyDays == 0 {
		warrantyDays = profile.DefaultWarrantyDays
	}
	warrantyDate := warrantyExpiry(firstNonEmpty(record.CompletionDate, record.Date), warrantyDays)
	var warrantyText string
	switch {
	case warrantyDays == 0:
		warrantyText = "Garantia: não informada"
	case isPreview:
		warrantyText = fmt.Sprintf("Garantia: %d dias — a contar da conclusão do serviço", warrantyDays)
	case warrantyDate == "":
		// F-20: no completion date, no invented expiry — say so.
		warrantyText = fmt.Sprintf("Garantia: %d dias — data de conclusão não informada", warrantyDays)
	default:
		warrantyText = fmt.Sprintf("Garantia: %d dias — válida até %s", warrantyDays, warrantyDate)
	}
	pdf.SetTextColor(16, 120, 80)
	pdf.SetXY(22, y+31)
	pdf.CellFormat(83, 4, warrantyText, "", 0, "L", false, 0, "")
	if record.ReturnDate != "" {
		pdf.SetTextColor(80, 90, 105)
		pdf.SetFont("DejaVu", "", 7)
		pdf.SetXY(105, y+31)
		pdf.CellFormat(83, 4, "Próxima revisão: "+formatDate(record.ReturnDate), "", 0, "L", false, 0, "")
	}
	// F-04: notes and attachments below the warranty row, inside the box.
	extraY := y + 39
	pdf.SetTextColor(ink[0], ink[1], ink[2])
	pdf.SetFont("DejaVu", "", 7.5)
	if len(notesLines) > 0 {
		pdf.SetXY(22, extraY)
		pdf.MultiCell(166, 4, strings.Join(notesLines, "\n"), "", "L", false)
		extraY += float64(len(notesLines))*4 + 2
	}
	if len(attachmentLines) > 0 {
		pdf.SetXY(22, extraY)
		pdf.MultiCell(166, 4, strings.Join(attachmentLines, "\n"), "", "L", false)
	}
	y += 46 + valuesExtra

	// The signature block needs ~27 mm below y; move it to a fresh page
	// rather than colliding with the footer.
	if y+27 > 250 {
		pdf.AddPage()
		y = 61
	}
	addTechnicianSignature(pdf, signature, y)
	addClientSignature(pdf, clientSignature, y)
	pdf.SetDrawColor(line[0], line[1], line[2])
	pdf.Line(25, y+12, 85, y+12)
	pdf.Line(125, y+12, 185, y+12)
	pdf.SetTextColor(ink[0], ink[1], ink[2])
	pdf.SetFont("DejaVu", "", 7)
	pdf.SetXY(25, y+13)
	pdf.CellFormat(60, 4, "Assinatura do técnico", "", 0, "C", false, 0, "")
	pdf.SetXY(125, y+13)
	pdf.CellFormat(60, 4, "Assinatura do cliente", "", 0, "C", false, 0, "")
	pdf.SetFont("DejaVu", "", 6.5)
	pdf.SetXY(25, y+18)
	pdf.CellFormat(60, 4, truncateToWidth(pdf, technicianDisplayName(profile), 60), "", 0, "C", false, 0, "")
	pdf.SetXY(125, y+18)
	pdf.CellFormat(60, 4, truncateToWidth(pdf, safe(client.Name), 60), "", 0, "C", false, 0, "")
	// F-02: signed date, or the explicit wait notice, under the client name.
	// The cell is widened past the 60 mm column so the full sentence fits.
	pdf.SetFont("DejaVu", "", 6.5)
	if len(clientSignature.Image) > 0 {
		if signed := formatSignedAt(clientSignature.SignedAt); signed != "" {
			pdf.SetXY(105, y+23)
			pdf.CellFormat(90, 4, "Assinado em "+signed, "", 0, "C", false, 0, "")
		}
	} else {
		pdf.SetTextColor(80, 90, 105)
		pdf.SetXY(105, y+23)
		pdf.CellFormat(90, 4, "Aguardando assinatura do cliente", "", 0, "C", false, 0, "")
		pdf.SetTextColor(ink[0], ink[1], ink[2])
	}
	// Brand artwork on every page: the masthead is drawn after the body so
	// it stays visible, and the footer anchors the bottom of each page.
	for page := 1; page <= pdf.PageCount(); page++ {
		pdf.SetPage(page)
		pdf.ImageOptions("inovar-header", 0, 0, 210, 50.2, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
		pdf.ImageOptions("inovar-footer", 8, 254, 194, 35, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
	}
	if pdf.Error() != nil {
		return nil, pdf.Error()
	}
	var result bytes.Buffer
	if err := pdf.Output(&result); err != nil {
		return nil, err
	}
	return result.Bytes(), nil
}

// F-13: caps that keep the service and values boxes inside one A4 page.
// The service description is at most 18 lines (75.6 mm) and each checklist
// item at most 4 lines, so the service box tops out at ~166 mm; notes at
// most 20 lines and attachments at most 8, so the values box tops out at
// 154 mm. Anything longer is truncated with "…" instead of overflowing.
const (
	maxServiceDescriptionLines     = 18
	maxChecklistItemLines          = 4
	maxServiceOrderNotesLines      = 20
	maxServiceOrderAttachmentLines = 8
)

// ensureServiceOrderSpace starts a fresh page when the next section does not
// fit below y. Content must end by 250 mm; the footer artwork starts at 254.
func ensureServiceOrderSpace(pdf *gofpdf.Fpdf, y, needed float64) float64 {
	if y+needed > 250 {
		pdf.AddPage()
		return 61
	}
	return y
}

// truncateLines caps a SplitText result, marking the cut with "…" on the last
// kept line so the truncation is visible instead of silent.
func truncateLines(lines []string, maxLines int) []string {
	if len(lines) <= maxLines {
		return lines
	}
	kept := append([]string(nil), lines[:maxLines]...)
	kept[maxLines-1] = strings.TrimRight(kept[maxLines-1], " ") + " …"
	return kept
}

// serviceChecklistLines splits every checklist item at its column width with
// the font it is drawn in, so the box height accounts for wrapped values.
func serviceChecklistLines(pdf *gofpdf.Fpdf, record domain.MaintenanceRecord) ([][]string, [][]string) {
	left, right := serviceChecklist(record)
	pdf.SetFont("DejaVu", "", 7)
	split := func(items []string, width float64) [][]string {
		out := make([][]string, len(items))
		for index, item := range items {
			out[index] = truncateLines(pdf.SplitText(item, width), maxChecklistItemLines)
		}
		return out
	}
	return split(left, 84), split(right, 78)
}

func serviceOrderMaterials(parts float64, partsUsed string) string {
	if parts <= 0 {
		// F-18: parts used at zero cost are still named — "Inclusos" alone
		// discarded what was actually installed.
		if strings.TrimSpace(partsUsed) != "" {
			return "Materiais/insumos: " + safe(partsUsed) + " (inclusos)"
		}
		return "Materiais/insumos: Inclusos"
	}
	line := "Peças/materiais: " + formatMoney(parts)
	if partsUsed != "" {
		line += " (" + safe(partsUsed) + ")"
	}
	return line
}

func serviceOrderAttachmentNames(attachments []domain.Attachment) []string {
	names := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		name := strings.TrimSpace(attachment.Name)
		if name == "" {
			name = strings.TrimSpace(attachment.Path)
		}
		if name == "" {
			name = strings.TrimSpace(attachment.URL)
		}
		if slash := strings.LastIndexAny(name, "/\\"); slash >= 0 {
			name = name[slash+1:]
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// formatTechnicianPIX renders the PIX line: the key with its type when both
// are set, the key alone when the type is missing, and "Não informado" when
// there is no key at all (F-28). The defaults live in settings, not here.
func formatTechnicianPIX(profile domain.TechnicianProfile) string {
	key := strings.TrimSpace(profile.PIXKey)
	if key == "" {
		return "PIX: Não informado"
	}
	text := "PIX: " + key
	if pixType := strings.TrimSpace(string(profile.PIXType)); pixType != "" {
		text += " (" + strings.ToUpper(pixType) + ")"
	}
	return text
}

// technicianDisplayName returns the configured technician name, falling back
// to the first name the HTTP handlers use when settings carry none (F-16).
func technicianDisplayName(profile domain.TechnicianProfile) string {
	if name := strings.TrimSpace(profile.Name); name != "" {
		return name
	}
	return "Gabriel"
}

func sectionBar(pdf *gofpdf.Fpdf, label string, y float64, color []int) {
	pdf.SetFillColor(color[0], color[1], color[2])
	pdf.RoundedRect(16, y, 178, 10, 1.5, "1234", "F")
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("DejaVu", "B", 8.7)
	pdf.SetXY(22, y+2.5)
	pdf.CellFormat(166, 5, label, "", 0, "L", false, 0, "")
}

func labelLine(pdf *gofpdf.Fpdf, label, value string, x, y, width float64) {
	pdf.SetFont("DejaVu", "", 8.2)
	labelWidth := pdf.GetStringWidth(label) + 2
	pdf.Text(x, y, label)
	pdf.SetDrawColor(130, 135, 145)
	pdf.Line(x+labelWidth, y+1, x+width, y+1)
	available := width - labelWidth - 3
	if available <= 0 {
		return
	}
	// F-17: a single-line cell never wraps, so a long value would run past
	// its column (or off the page). Truncate it to the measured width
	// instead, marking the cut with "…".
	pdf.SetXY(x+labelWidth+2, y-3)
	pdf.CellFormat(available, 5, truncateToWidth(pdf, safe(value), available), "", 0, "L", false, 0, "")
}

// truncateToWidth shortens text until it (plus "…") fits in width, measured
// with the font currently set on pdf.
func truncateToWidth(pdf *gofpdf.Fpdf, text string, width float64) string {
	if pdf.GetStringWidth(text) <= width {
		return text
	}
	const ellipsis = "…"
	for len(text) > 0 {
		runes := []rune(strings.TrimRight(text, " "))
		if len(runes) == 0 {
			return ellipsis
		}
		text = string(runes[:len(runes)-1])
		if pdf.GetStringWidth(text+ellipsis) <= width {
			return text + ellipsis
		}
	}
	return ellipsis
}

func serviceChecklist(record domain.MaintenanceRecord) ([]string, []string) {
	checklist := record.Checklist
	if checklist == nil {
		checklist = &domain.ChecklistData{}
	}
	mark := func(value *bool) string {
		// F-01: a missing check must never render as done. Only an explicit
		// true marks the item; nil (not answered) and false both render blank.
		if value != nil && *value {
			return "X"
		}
		return " "
	}
	switch record.ServiceType {
	case domain.ServiceInstallation:
		return []string{
			fmt.Sprintf("[%s] Fixação e nivelamento", mark(checklist.BracketLeveled)),
			fmt.Sprintf("[%s] Vácuo: %s", conditionalMark(checklist.VacuumMicrons != ""), safe(checklist.VacuumMicrons)),
			fmt.Sprintf("[%s] Teste de estanqueidade", mark(checklist.NitrogenTest)),
			fmt.Sprintf("[%s] Válvulas liberadas", mark(checklist.ValvesReleased)),
		}, []string{"Salto térmico: " + safe(checklist.ThermalDeltaT), "Corrente: " + safe(checklist.CurrentAmps), "Dreno testado", "Tubulação isolada"}
	case domain.ServiceCorrective:
		return []string{"Diagnóstico: " + safe(checklist.TechnicalDiagnosis), "Peças: " + safe(firstNonEmpty(record.PartsUsed, checklist.PartsReplaced)), "Componente: " + safe(checklist.CapacitorTested), "Teste elétrico realizado"}, []string{"Corrente: " + safe(checklist.CurrentAmps), "Pressão: " + safe(checklist.GasPressurePSI), "Salto térmico: " + safe(checklist.ThermalDeltaT), "Teste operacional realizado"}
	case domain.ServiceRefrigerant:
		return []string{"Fluido adicionado: " + safe(checklist.GasAddedGrams), "Teste de vazamento realizado", "Vácuo prévio realizado", "Carga por balança"}, []string{"Pressão: " + safe(checklist.GasPressurePSI), "Salto térmico: " + safe(checklist.ThermalDeltaT), "Corrente: " + safe(checklist.CurrentAmps), "Sistema testado"}
	default:
		return []string{
				fmt.Sprintf("[%s] Filtros lavados", mark(checklist.FiltersWashed)),
				fmt.Sprintf("[%s] Serpentina limpa", mark(checklist.CoilSanitized)),
				fmt.Sprintf("[%s] Turbina limpa", mark(checklist.TurbineCleaned)),
				fmt.Sprintf("[%s] Condensadora lavada", mark(checklist.CondenserWashed)),
			}, []string{
				fmt.Sprintf("[%s] Dreno desobstruído", mark(checklist.DrainUnclogged)),
				fmt.Sprintf("[%s] Bactericida aplicado", mark(checklist.BactericideApplied)),
				"Salto térmico: " + safe(checklist.ThermalDeltaT),
				"Pressão/corrente: " + safe(checklist.GasPressurePSI) + " / " + safe(checklist.CurrentAmps),
			}
	}
}

func addTechnicianSignature(pdf *gofpdf.Fpdf, signature []byte, y float64) {
	pdf.RegisterImageOptionsReader("inovar-signature", gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, bytes.NewReader(signature))
	if pdf.Error() != nil {
		return
	}
	info := pdf.GetImageInfo("inovar-signature")
	if info == nil || info.Width() == 0 || info.Height() == 0 {
		return
	}
	// F-21: the image is capped at 14 mm tall and drawn inside the y-3..y+11
	// slot, so it always ends above the signature line at y+12.
	width, height := signatureImageSize(info, 62, 14)
	pdf.ImageOptions("inovar-signature", 55-width/2, technicianSignatureTop(y, height), width, height, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
}

// technicianSignatureTop is the top y of the technician signature image for
// a drawn height: the image slot is y-3..y+11, so a 14 mm image ends exactly
// at y+11 and a shorter one is centered in the slot.
func technicianSignatureTop(y, height float64) float64 {
	return y - 3 + (14-height)/2
}

func addClientSignature(pdf *gofpdf.Fpdf, sig ClientSignature, y float64) {
	if !registerSignatureImage(pdf, "os-client-signature", sig) {
		return
	}
	info := pdf.GetImageInfo("os-client-signature")
	if info == nil || info.Width() == 0 || info.Height() == 0 {
		return
	}
	// The image must end above the signature line at y+12.
	width, height := signatureImageSize(info, 58, 14)
	pdf.ImageOptions("os-client-signature", 155-width/2, y+11-height, width, height, false, gofpdf.ImageOptions{ImageType: imageTypeFor(sig.ImageType), ReadDpi: true}, 0, "")
}

func conditionalMark(condition bool) string {
	if condition {
		return "X"
	}
	return " "
}

func formatMoney(value float64) string {
	// F-18: one rounding rule for money everywhere — domain.RoundToCents.
	value = domain.RoundToCents(value)
	formatted := strconv.FormatFloat(value, 'f', 2, 64)
	parts := strings.SplitN(formatted, ".", 2)
	whole := parts[0]
	for index := len(whole) - 3; index > 0; index -= 3 {
		whole = whole[:index] + "." + whole[index:]
	}
	return "R$ " + whole + "," + parts[1]
}

// warrantyExpiry returns the warranty end date for a completion date, or ""
// when the date is missing or invalid. It never falls back to today — an
// invented expiry would print a false warranty on the order (F-20).
func warrantyExpiry(date string, days int) string {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(date))
	if err != nil {
		return ""
	}
	return parsed.AddDate(0, 0, days).Format("02/01/2006")
}

func formatDate(value string) string {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value[:min(len(value), 10)]))
	if err != nil {
		return "Não informado"
	}
	return parsed.Format("02/01/2006")
}

func ptrString(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func joinNonEmpty(values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, ", ")
}

func safe(value string) string {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r", " "), "\n", " ")
	if strings.TrimSpace(value) == "" {
		return "Não informado"
	}
	return strings.TrimSpace(value)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func lastChars(value string, count int) string {
	if len(value) <= count {
		return value
	}
	return value[len(value)-count:]
}
