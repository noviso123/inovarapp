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

// BuildBudgetPDF renders the branded commercial estimate used by the legacy
// client, keeping all text as UTF-8 and calculating pagination in Go.
// clientSignature is the customer's drawn approval (F-02); when empty, the
// PDF prints "Aguardando assinatura do cliente" instead of a blank line.
func BuildBudgetPDF(budget domain.BudgetEstimate, profile domain.TechnicianProfile, clientSignature ClientSignature) ([]byte, error) {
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

	doc := gofpdf.New("P", "mm", "A4", "")
	doc.SetMargins(8, 8, 8)
	doc.SetAutoPageBreak(false, 8)
	doc.AddUTF8FontFromBytes("DejaVu", "", regular)
	doc.AddUTF8FontFromBytes("DejaVu", "B", bold)
	doc.AddPage()
	doc.RegisterImageOptionsReader("budget-header", gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, bytes.NewReader(header))
	doc.RegisterImageOptionsReader("budget-footer", gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, bytes.NewReader(footer))
	doc.RegisterImageOptionsReader("budget-signature", gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, bytes.NewReader(signature))
	if doc.Error() != nil {
		return nil, doc.Error()
	}

	navy, ink := []int{9, 30, 78}, []int{35, 39, 48}
	pageHeader := func() {
		doc.ImageOptions("budget-header", 0, 0, 210, 50.2, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
	}
	pageHeader()
	y := 61.0
	doc.SetTextColor(navy[0], navy[1], navy[2])
	doc.SetFont("DejaVu", "B", 16)
	doc.SetXY(10, y)
	doc.CellFormat(190, 7, "ORÇAMENTO DE MANUTENÇÃO", "", 0, "C", false, 0, "")
	y += 10
	doc.SetTextColor(ink[0], ink[1], ink[2])
	doc.SetFont("DejaVu", "", 8)
	labelLine(doc, "Data:", formatDate(budget.Date), 17, y, 92)
	number := budget.Number
	if number == "" {
		number = budget.ID
	}
	labelLine(doc, "Orçamento nº:", number, 124, y, 70)
	y += 8
	labelLine(doc, "Cliente:", budget.ClientName, 17, y, 92)
	labelLine(doc, "CNPJ:", profile.CNPJ, 124, y, 70)
	y += 8
	address := budget.ClientAddress
	if address == "" {
		address = "Não informado"
	}
	labelLine(doc, "Endereço:", address, 17, y, 177)
	y += 8
	if strings.TrimSpace(budget.ClientPhone) != "" {
		labelLine(doc, "Telefone:", budget.ClientPhone, 17, y, 92)
		if strings.TrimSpace(budget.ClientDocument) != "" {
			labelLine(doc, "Documento:", budget.ClientDocument, 124, y, 70)
		}
		y += 8
	} else if strings.TrimSpace(budget.ClientDocument) != "" {
		labelLine(doc, "Documento:", budget.ClientDocument, 17, y, 92)
		y += 8
	}
	if strings.TrimSpace(budget.EquipmentName) != "" {
		labelLine(doc, "Equipamento:", budget.EquipmentName, 17, y, 177)
		y += 8
	}
	if strings.TrimSpace(budget.ApplianceDescription) != "" && strings.TrimSpace(budget.ApplianceDescription) != strings.TrimSpace(budget.EquipmentName) {
		labelLine(doc, "Aparelho:", budget.ApplianceDescription, 17, y, 177)
		y += 8
	}

	doc.SetFillColor(navy[0], navy[1], navy[2])
	doc.RoundedRect(16, y, 178, 10, 1.5, "1234", "F")
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("DejaVu", "B", 8.5)
	doc.SetXY(22, y+2.5)
	doc.CellFormat(166, 5, "ITENS DO ORÇAMENTO", "", 0, "L", false, 0, "")
	y += 10
	drawTableHeader := func() {
		doc.SetFillColor(13, 35, 83)
		doc.Rect(18, y, 176, 9, "F")
		doc.SetTextColor(255, 255, 255)
		doc.SetFont("DejaVu", "B", 7)
		for _, col := range []struct {
			x, w         float64
			label, align string
		}{{22, 13, "ITEM", "L"}, {36, 82, "DESCRIÇÃO DO SERVIÇO", "L"}, {120, 17, "QTDE", "R"}, {138, 28, "VALOR UNITÁRIO", "R"}, {168, 24, "SUBTOTAL", "R"}} {
			doc.SetXY(col.x, y+2)
			doc.CellFormat(col.w, 5, col.label, "", 0, col.align, false, 0, "")
		}
		y += 9
	}
	drawTableHeader()
	doc.SetDrawColor(130, 135, 145)
	doc.SetFont("DejaVu", "", 7.2)
	// F-18: line totals are recomputed from quantity × unit price, never
	// copied from a stored total that may disagree with the inputs. The
	// totals box below uses these same recomputed lines.
	items := make([]domain.BudgetItem, len(budget.Items))
	for index, item := range budget.Items {
		items[index] = item
		items[index].TotalPrice = domain.BudgetLineTotal(item.Quantity, item.UnitPrice)
	}
	for index, item := range items {
		description := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(item.Description, "\r", " "), "\n", " "))
		if description == "" {
			description = "Serviço não informado"
		}
		lines := doc.SplitText(description, 78)
		height := maxFloat(14, float64(len(lines))*4+6)
		if y+height > 222 {
			doc.AddPage()
			pageHeader()
			y = 61
			drawTableHeader()
		}
		shade := 250
		if index%2 == 1 {
			shade = 242
		}
		doc.SetFillColor(shade, shade, shade)
		doc.Rect(18, y, 176, height, "FD")
		doc.SetTextColor(ink[0], ink[1], ink[2])
		doc.SetFont("DejaVu", "B", 7.2)
		doc.SetXY(22, y+4)
		doc.CellFormat(12, 5, fmt.Sprintf("%02d", index+1), "", 0, "L", false, 0, "")
		doc.SetFont("DejaVu", "", 7.2)
		doc.SetXY(36, y+3)
		doc.MultiCell(80, 4, strings.Join(lines, "\n"), "", "L", false)
		valueY := y + 4
		for _, col := range []struct {
			x, w  float64
			value string
		}{{119, 18, formatQuantity(item.Quantity)}, {137, 29, formatMoney(item.UnitPrice)}, {167, 25, formatMoney(item.TotalPrice)}} {
			doc.SetXY(col.x, valueY)
			doc.CellFormat(col.w, 5, col.value, "", 0, "R", false, 0, "")
		}
		y += height
	}
	if len(budget.Items) == 0 {
		doc.SetTextColor(ink[0], ink[1], ink[2])
		doc.SetFont("DejaVu", "", 8)
		doc.SetXY(22, y+4)
		doc.CellFormat(166, 6, "Nenhum item informado", "", 0, "L", false, 0, "")
		y += 14
	}
	// F-03/F-18: the totals shown are recomputed from the items, never copied
	// from a stored final value.
	totals := domain.CalculateBudgetTotals(items, budget.Discount)
	totalsLines := []struct {
		label string
		value string
		big   bool
	}{
		{"Subtotal:", formatMoney(totals.Subtotal), false},
	}
	if totals.Discount > 0 {
		totalsLines = append(totalsLines, struct {
			label string
			value string
			big   bool
		}{"Desconto:", "−" + formatMoney(totals.Discount), false})
	}
	totalsLines = append(totalsLines, struct {
		label string
		value string
		big   bool
	}{"VALOR TOTAL:", formatMoney(totals.FinalValue), true})
	totalsHeight := 6 + float64(len(totalsLines)-1)*5 + 7
	if y+totalsHeight+5 > 222 {
		doc.AddPage()
		pageHeader()
		y = 61
	}
	doc.SetFillColor(239, 243, 249)
	doc.RoundedRect(128, y, 66, totalsHeight, 1.5, "1234", "FD")
	rowY := y + 3
	for _, line := range totalsLines[:len(totalsLines)-1] {
		doc.SetTextColor(navy[0], navy[1], navy[2])
		doc.SetFont("DejaVu", "", 7.5)
		doc.SetXY(132, rowY)
		doc.CellFormat(29, 5, line.label, "", 0, "L", false, 0, "")
		doc.SetXY(160, rowY)
		doc.CellFormat(31, 5, line.value, "", 0, "R", false, 0, "")
		rowY += 5
	}
	last := totalsLines[len(totalsLines)-1]
	doc.SetTextColor(navy[0], navy[1], navy[2])
	doc.SetFont("DejaVu", "B", 8)
	doc.SetXY(132, rowY)
	doc.CellFormat(29, 5, last.label, "", 0, "L", false, 0, "")
	doc.SetFont("DejaVu", "B", 11)
	doc.SetXY(160, rowY-1)
	doc.CellFormat(31, 6, last.value, "", 0, "R", false, 0, "")
	y += totalsHeight + 5
	y = drawBudgetDetails(doc, budget, y)
	// F-14: the conditions box grows with its text (measured with SplitText)
	// and the technician box takes the same height, so a long warranty term
	// no longer overflows the box or collides with the signature below.
	conditionLines := budgetConditionsLines(doc, budget)
	conditionsHeight := budgetConditionsHeight(conditionLines)
	if y+conditionsHeight > 250 {
		doc.AddPage()
		pageHeader()
		y = 61
	}

	boxTop := y
	drawConditionsBox(doc, budget, boxTop, conditionLines, conditionsHeight)
	drawBudgetTechnicianSignature(doc, "budget-signature", boxTop, conditionsHeight, technicianDisplayName(profile))
	// F-02: the customer's approval signature below the conditions/technician
	// boxes. A signed budget gets the full box (image + date); an unsigned
	// one gets a compact wait block (notice + paper line + name) that still
	// fits on the page. Either goes to a fresh page when it no longer fits.
	hasClientImage := registerSignatureImage(doc, "budget-client-signature", clientSignature)
	clientHeight := clientSignatureWaitHeight
	if hasClientImage {
		clientHeight = clientSignatureBoxHeight
	}
	clientBoxTop := boxTop + conditionsHeight + 4
	if clientBoxTop+clientHeight > 248 {
		doc.AddPage()
		pageHeader()
		clientBoxTop = 61
	}
	drawBudgetClientSignature(doc, budget, clientSignature, clientBoxTop, hasClientImage)
	for page := 1; page <= doc.PageCount(); page++ {
		// gofpdf selects a page via SetPage; add the shared branded footer to all pages.
		doc.SetPage(page)
		doc.ImageOptions("budget-footer", 8, 254, 194, 35, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
	}
	if doc.Error() != nil {
		return nil, doc.Error()
	}
	var output bytes.Buffer
	if err := doc.Output(&output); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

const (
	// clientSignatureBoxHeight is the height of the customer signature box
	// drawn below them for a signed budget (F-02).
	clientSignatureBoxHeight = 34.0
	// clientSignatureWaitHeight is the height of the compact wait block
	// (notice + paper line + name) for an unsigned budget (F-02).
	clientSignatureWaitHeight = 14.0
	// maxBudgetConditionLines caps each condition at 6 lines (24 mm), so the
	// conditions box tops out at 124 mm and always fits on one page (F-14).
	maxBudgetConditionLines = 6
)

func drawBudgetClientSignature(doc *gofpdf.Fpdf, budget domain.BudgetEstimate, sig ClientSignature, y float64, hasImage bool) {
	navy, ink := []int{9, 30, 78}, []int{35, 39, 48}
	if !hasImage {
		// No signature on file: notice + paper line + client name.
		doc.SetTextColor(80, 90, 105)
		doc.SetFont("DejaVu", "", 6.5)
		doc.SetXY(22, y+1)
		doc.CellFormat(166, 4, "Aguardando assinatura do cliente", "", 0, "C", false, 0, "")
		doc.SetDrawColor(130, 135, 145)
		doc.Line(55, y+9, 155, y+9)
		doc.SetTextColor(ink[0], ink[1], ink[2])
		doc.SetFont("DejaVu", "", 7)
		doc.SetXY(22, y+11)
		doc.CellFormat(166, 4, truncateToWidth(doc, safe(budget.ClientName), 166), "", 0, "C", false, 0, "")
		return
	}
	doc.SetFillColor(255, 255, 255)
	doc.SetDrawColor(130, 135, 145)
	doc.RoundedRect(16, y, 178, clientSignatureBoxHeight, 1.5, "1234", "FD")
	doc.SetFillColor(navy[0], navy[1], navy[2])
	doc.RoundedRect(16, y, 178, 9, 1.5, "1234", "F")
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("DejaVu", "B", 7.8)
	doc.SetXY(22, y+2)
	doc.CellFormat(166, 5, "ASSINATURA DO CLIENTE", "", 0, "L", false, 0, "")
	doc.SetTextColor(ink[0], ink[1], ink[2])
	info := doc.GetImageInfo("budget-client-signature")
	width, height := signatureImageSize(info, 58, 14)
	doc.ImageOptions("budget-client-signature", 105-width/2, y+11+(14-height)/2, width, height, false, gofpdf.ImageOptions{ImageType: imageTypeFor(sig.ImageType), ReadDpi: true}, 0, "")
	doc.SetFont("DejaVu", "B", 7)
	doc.SetXY(22, y+26)
	doc.CellFormat(166, 4, truncateToWidth(doc, safe(budget.ClientName), 166), "", 0, "C", false, 0, "")
	if signed := formatSignedAt(sig.SignedAt); signed != "" {
		doc.SetFont("DejaVu", "", 6.5)
		doc.SetXY(22, y+30)
		doc.CellFormat(166, 4, "Assinado em "+signed, "", 0, "C", false, 0, "")
	}
}

// drawBudgetDetails prints the payment, execution time, notes and payment
// status lines (F-03) between the totals and the conditions boxes, measuring
// each line with SplitText and starting a fresh page when the block no longer
// fits. It returns the y after the block.
func drawBudgetDetails(doc *gofpdf.Fpdf, budget domain.BudgetEstimate, y float64) float64 {
	ink := []int{35, 39, 48}
	details := []string{
		"Pagamento: " + safe(budget.PaymentConditions),
		"Prazo de execução: " + safe(budget.ExecutionTime),
	}
	if strings.TrimSpace(budget.Notes) != "" {
		details = append(details, "Observações: "+strings.TrimSpace(budget.Notes))
	}
	if budget.Paid != nil {
		paid := "Pagamento recebido: Não"
		if *budget.Paid {
			paid = "Pagamento recebido: Sim"
			if budget.AmountReceived != nil {
				paid += " — " + formatMoney(*budget.AmountReceived)
			}
			if budget.PaidAt != nil && strings.TrimSpace(*budget.PaidAt) != "" {
				paid += " em " + formatDate(*budget.PaidAt)
			}
		}
		details = append(details, paid)
	}
	doc.SetFont("DejaVu", "", 7.5)
	heights := make([]float64, len(details))
	total := 0.0
	for index, line := range details {
		heights[index] = float64(len(doc.SplitText(line, 178))) * 4
		total += heights[index] + 2
	}
	if y+total > 222 {
		doc.AddPage()
		doc.ImageOptions("budget-header", 0, 0, 210, 50.2, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
		y = 61
	}
	doc.SetTextColor(ink[0], ink[1], ink[2])
	doc.SetFont("DejaVu", "", 7.5)
	for index, line := range details {
		doc.SetXY(16, y)
		doc.MultiCell(178, 4, line, "", "L", false)
		y += heights[index] + 2
	}
	return y
}

// budgetConditionsLines splits every condition at the 78 mm column width
// with the font it is drawn in (F-14).
func budgetConditionsLines(doc *gofpdf.Fpdf, budget domain.BudgetEstimate) [][]string {
	validity := budgetValidityDays(budget.Date, budget.ValidUntil)
	conditions := []string{
		fmt.Sprintf("• Este orçamento tem validade de %d dias, até %s.", validity, formatDate(budget.ValidUntil)),
		"• O valor refere-se apenas aos serviços descritos.",
		"• Materiais, peças e acessórios serão cobrados à parte.",
		"• Garantia parametrizada: " + safe(budget.WarrantyTerms) + ".",
	}
	doc.SetFont("DejaVu", "", 6.6)
	lines := make([][]string, len(conditions))
	for index, condition := range conditions {
		lines[index] = truncateLines(doc.SplitText(condition, 78), maxBudgetConditionLines)
	}
	return lines
}

// budgetConditionsHeight is the box height for the given condition lines:
// 12 mm for the header, 4 mm per text line plus a 4 mm gap between items,
// 4 mm of bottom padding — never less than the 52 mm the technician box
// needs for its image, line and names.
func budgetConditionsHeight(lines [][]string) float64 {
	total := 0.0
	for _, item := range lines {
		total += float64(len(item))*4 + 4
	}
	if len(lines) > 0 {
		total -= 4
	}
	return maxFloat(52, 12+total+4)
}

func drawConditionsBox(doc *gofpdf.Fpdf, budget domain.BudgetEstimate, y float64, lines [][]string, height float64) {
	navy, ink := []int{9, 30, 78}, []int{35, 39, 48}
	doc.SetFillColor(255, 255, 255)
	doc.SetDrawColor(130, 135, 145)
	doc.RoundedRect(16, y, 86, height, 1.5, "1234", "FD")
	doc.SetFillColor(navy[0], navy[1], navy[2])
	doc.RoundedRect(16, y, 86, 9, 1.5, "1234", "F")
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("DejaVu", "B", 7.8)
	doc.SetXY(22, y+2)
	doc.CellFormat(76, 5, "CONDIÇÕES", "", 0, "L", false, 0, "")
	doc.SetTextColor(ink[0], ink[1], ink[2])
	doc.SetFont("DejaVu", "", 6.6)
	itemY := y + 12
	for _, item := range lines {
		doc.SetXY(20, itemY)
		doc.MultiCell(78, 4, strings.Join(item, "\n"), "", "L", false)
		itemY += float64(len(item))*4 + 4
	}
}

func drawBudgetTechnicianSignature(doc *gofpdf.Fpdf, imageName string, y float64, height float64, name string) {
	navy, ink := []int{9, 30, 78}, []int{35, 39, 48}
	doc.SetFillColor(255, 255, 255)
	doc.SetDrawColor(130, 135, 145)
	doc.RoundedRect(108, y, 86, height, 1.5, "1234", "FD")
	doc.SetFillColor(navy[0], navy[1], navy[2])
	doc.RoundedRect(108, y, 86, 9, 1.5, "1234", "F")
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("DejaVu", "B", 7.8)
	doc.SetXY(114, y+2)
	doc.CellFormat(76, 5, "RESPONSÁVEL TÉCNICO", "", 0, "L", false, 0, "")
	info := doc.GetImageInfo(imageName)
	if info != nil && info.Width() > 0 && info.Height() > 0 {
		width, height := 58.0, 16.0
		ratio := info.Width() / info.Height()
		if heightFromWidth := width / ratio; heightFromWidth < height {
			height = heightFromWidth
		} else {
			width = height * ratio
		}
		doc.ImageOptions(imageName, 151-width/2, y+11+(16-height)/2, width, height, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
	}
	// The line and names anchor to the bottom of the box, so they stay in
	// place when the conditions box (and this one) grows (F-14).
	doc.SetDrawColor(130, 135, 145)
	doc.Line(120, y+height-15, 182, y+height-15)
	doc.SetTextColor(ink[0], ink[1], ink[2])
	doc.SetFont("DejaVu", "B", 7)
	doc.SetXY(114, y+height-13)
	doc.CellFormat(74, 4, truncateToWidth(doc, name, 74), "", 0, "C", false, 0, "")
	doc.SetFont("DejaVu", "", 6.5)
	doc.SetXY(114, y+height-8)
	doc.CellFormat(74, 4, "Técnico Responsável", "", 0, "C", false, 0, "")
}

func budgetValidityDays(issued, expiry string) int {
	start, startErr := time.Parse("2006-01-02", strings.TrimSpace(issued))
	end, endErr := time.Parse("2006-01-02", strings.TrimSpace(expiry))
	if startErr != nil || endErr != nil || end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Hours() / 24)
}

func maxFloat(left, right float64) float64 {
	if left > right {
		return left
	}
	return right
}

// formatQuantity prints a whole quantity as an integer and a fractional one
// without trailing zeros (F-28): "2", not "2.00"; "1.5", not "1.50".
func formatQuantity(value float64) string {
	if value == math.Trunc(value) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(value, 'f', 2, 64), "0"), ".")
}
