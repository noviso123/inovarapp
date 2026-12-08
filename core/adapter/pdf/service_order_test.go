package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"inovarapp/core/domain"
)

// testSignaturePNG builds a small valid PNG with a drawn stroke, as the
// capture canvas produces, for builders that embed a client signature.
func testSignaturePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 120, 40))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	for i := 0; i < 120; i++ {
		img.SetNRGBA(i, 20+i%10, color.NRGBA{A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// countPDFImages counts embedded image objects in a generated PDF.
func countPDFImages(t *testing.T, output []byte) int {
	t.Helper()
	return bytes.Count(output, []byte("/Subtype /Image"))
}

// F-03: the budget PDF must print subtotal/discount/total, payment, execution
// time, notes, document, appliance description and payment status — all
// fields the builder used to drop.
func TestBuildBudgetPDFIncludesMissingFields(t *testing.T) {
	paid := true
	amount := 350.0
	paidAt := "2026-10-04"
	output, err := BuildBudgetPDF(domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva", ClientPhone: "(27) 99999-0000",
		ClientAddress: "Rua João de Barro, Vitória — ES", ClientDocument: "123.456.789-00",
		EquipmentName: "LG Dual Inverter 12.000 BTUs", ApplianceDescription: "Split 12000 BTUs inverter",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items: []domain.BudgetItem{
			{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService},
			{ID: "i2", Description: "Troca do capacitor", Quantity: 2, UnitPrice: 45.5, TotalPrice: 91, Category: domain.BudgetItemPart},
		},
		TotalValue: 361, Discount: 11, FinalValue: 350, WarrantyTerms: "90 dias para mão de obra",
		PaymentConditions: "50% na aprovação, 50% na conclusão", ExecutionTime: "3 dias úteis",
		Notes: "Cliente pediu retorno na segunda-feira",
		Paid:  &paid, AmountReceived: &amount, PaidAt: &paidAt,
	}, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	for _, want := range []string{
		"Subtotal:", "R$ 361,00", "Desconto:", "R$ 11,00", "R$ 350,00",
		"Documento:", "123.456.789-00", "Aparelho:", "Split 12000 BTUs inverter",
		"Pagamento: 50% na aprovação, 50% na conclusão",
		"Prazo de execução: 3 dias úteis",
		"Observações: Cliente pediu retorno na segunda-feira",
		"Pagamento recebido: Sim — R$ 350,00 em 04/10/2026",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted budget text missing %q:\n%s", want, text)
		}
	}
}

// F-10: the generated PDF must carry the budget's values as readable text,
// asserted by extraction (not by grepping compressed PDF bytes).
func TestBuildBudgetPDFExtractedTextMatchesValues(t *testing.T) {
	output, err := BuildBudgetPDF(domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		ClientAddress: "Rua João de Barro, Vitória — ES",
		Date:          "2026-10-03", ValidUntil: "2026-10-18",
		Items: []domain.BudgetItem{
			{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService},
			{ID: "i2", Description: "Troca do capacitor", Quantity: 2, UnitPrice: 45.5, TotalPrice: 91, Category: domain.BudgetItemPart},
		},
		TotalValue: 361, Discount: 11, FinalValue: 350, WarrantyTerms: "90 dias para mão de obra",
	}, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	for _, want := range []string{
		"João da Silva", "2026-0042", "Limpeza de serpentina", "Troca do capacitor",
		"R$ 270,00", "R$ 91,00", "R$ 350,00",
		"Aguardando assinatura do cliente",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted budget text missing %q:\n%s", want, text)
		}
	}
}

// F-10: a minimal budget still fits on one page.
func TestBuildBudgetPDFMinimalBudgetFitsOnePage(t *testing.T) {
	output, err := BuildBudgetPDF(domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items: []domain.BudgetItem{
			{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService},
		},
		TotalValue: 270, FinalValue: 270, WarrantyTerms: "90 dias para mão de obra",
	}, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if pages := pdfPageCount(t, output); pages != 1 {
		t.Errorf("minimal budget must fit one page, got %d", pages)
	}
	if text := extractPDFText(t, output); !strings.Contains(text, "Aguardando assinatura do cliente") {
		t.Errorf("minimal budget must show the wait notice:\n%s", text)
	}
}

// F-10: extraction sees every page of a multi-page budget.
func TestBuildBudgetPDFExtractedTextSpansPages(t *testing.T) {
	items := make([]domain.BudgetItem, 0, 36)
	for index := 0; index < 36; index++ {
		items = append(items, domain.BudgetItem{
			ID: "item", Description: "Higienização técnica do evaporador e serpentina — etapa número um",
			Quantity: 1, UnitPrice: 185.5, TotalPrice: 185.5, Category: domain.BudgetItemService,
		})
	}
	output, err := BuildBudgetPDF(domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18", Items: items,
		TotalValue: 6678, FinalValue: 6678,
	}, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if pages := pdfPageCount(t, output); pages < 2 {
		t.Fatalf("36-item budget must paginate, got %d pages", pages)
	}
	text := extractPDFText(t, output)
	if !strings.Contains(text, "Higienização técnica") || !strings.Contains(text, "R$ 6.678,00") {
		t.Errorf("multi-page extraction missing item/total:\n%s", text)
	}
}

// F-11: an OS with long services, a long checklist and long notes must still
// generate a valid PDF carrying the content. (Pagination of the overflow is
// F-13; this test locks the content in place first.)
func TestBuildServiceOrderPDFWithLongContent(t *testing.T) {
	longService := strings.Repeat("Higienização profunda do evaporador, serpentina e turbina com produto bactericida ", 4)
	longNotes := strings.Repeat("Cliente relatou ruído intermitente na unidade interna e queda de rendimento no modo frio. ", 5)
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceType(longService), Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted, Notes: &longNotes,
			PartsUsed:  "Bandeja coletora, filtro antibacteriano, capacitor de partida e sensor de temperatura ambiente",
			PartsPrice: func() *float64 { value := 35.5; return &value }(),
			Checklist: &domain.ChecklistData{
				ThermalDeltaT:  "12 °C medido na saída de ar após 30 minutos de operação contínua",
				GasPressurePSI: "118 PSI com variação de 2 PSI durante o teste de estanqueidade",
				CurrentAmps:    "3.4 A em operação plena no modo frio",
			},
			Attachments: []domain.Attachment{
				{Name: "foto-evaporadora-antes-da-limpeza.jpg"},
				{Name: "foto-evaporadora-depois-da-limpeza.jpg"},
				{Name: "foto-condensadora-com-serpentina-exposta.jpg"},
			},
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(output, []byte("%PDF-")) {
		t.Fatalf("expected PDF signature, got %q", output[:minInt(len(output), 8)])
	}
	text := extractPDFText(t, output)
	// F-13: the long service box no longer fits on the first page, so the
	// values box and signatures move to page 2 instead of overlapping.
	if pages := pdfPageCount(t, output); pages != 2 {
		t.Errorf("long OS must paginate to 2 pages, got %d", pages)
	}
	for _, want := range []string{
		// The service description is printed uppercased.
		"HIGIENIZAÇÃO PROFUNDA DO EVAPORADOR, SERPENTINA E TURBINA",
		"12 °C medido na saída de ar após 30 minutos",
		"118 PSI com variação de 2 PSI",
		"Cliente relatou ruído intermitente",
		"Bandeja coletora",
		"filtro antibacteriano",
		"foto-evaporadora-antes-da-limpeza.jpg",
		"foto-condensadora-com-serpentina-exposta.jpg",
		"Garantia: 90 dias",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("long OS text missing %q:\n%s", want, text)
		}
	}
}

// F-09: a service order for a service that is not completed is a preview:
// the banner says so and the warranty counts from a completion that has not
// happened yet. A completed order carries neither.
func TestBuildServiceOrderPDFMarksPreviewForUnfinishedService(t *testing.T) {
	base := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "Ana Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "LG", CapacityBTU: "12000", Room: "Sala"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-05", ServiceType: domain.ServiceCleaning,
			Price: 250, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceScheduled,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(base, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	for _, want := range []string{"PRÉVIA — SERVIÇO NÃO CONCLUÍDO", "Garantia: 90 dias — a contar da conclusão do serviço"} {
		if !strings.Contains(text, want) {
			t.Errorf("preview OS text missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "válida até") {
		t.Errorf("preview OS must not promise a warranty end date:\n%s", text)
	}
	base.Record.Status = domain.MaintenanceCompleted
	base.Record.CompletionDate = "2026-10-05"
	output, err = GenerateServiceOrder(base, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if text := extractPDFText(t, output); strings.Contains(text, "PRÉVIA") || !strings.Contains(text, "válida até 03/01/2027") {
		t.Errorf("completed OS must not be a preview and must show the warranty end:\n%s", text)
	}
}

// F-04: the OS must show the client's phone/document, notes and attachments
// instead of silently dropping them.
func TestBuildServiceOrderPDFIncludesClientContactNotesAndAttachments(t *testing.T) {
	phone := "(27) 99999-1234"
	document := "123.456.789-00"
	notes := "Cliente pediu retorno em 6 meses. Verificar o dreno."
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva", Phone: phone, Document: &document},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted, Notes: &notes,
			Attachments: []domain.Attachment{{Name: "foto-evaporadora.jpg"}, {Name: "foto-condensadora.jpg"}},
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	for _, want := range []string{
		// F-15: the OS number is a UUID fragment, labelled as a reference.
		"OS ref.:", "12345678",
		"(27) 99999-1234", "123.456.789-00",
		"Observações: Cliente pediu retorno em 6 meses. Verificar o dreno.",
		"Anexos/fotos: foto-evaporadora.jpg, foto-condensadora.jpg",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted OS text missing %q:\n%s", want, text)
		}
	}
}

// F-04: a standard OS with phone/document (no notes) still fits one page.
func TestBuildServiceOrderPDFWithPhoneFitsOnePage(t *testing.T) {
	document := "123.456.789-00"
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva", Phone: "(27) 99999-1234", Document: &document},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if pages := pdfPageCount(t, output); pages != 1 {
		t.Errorf("standard OS with phone must fit one page, got %d", pages)
	}
}

func TestBuildBudgetPDFEmbedsClientSignatureImage(t *testing.T) {
	budget := domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items:      []domain.BudgetItem{{ID: "i1", Description: "Limpeza", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService}},
		TotalValue: 270, FinalValue: 270,
	}
	profile := domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}
	unsigned, err := BuildBudgetPDF(budget, profile, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	signedAt := "2026-10-03T15:13:14.000Z"
	signed, err := BuildBudgetPDF(budget, profile, ClientSignature{Image: testSignaturePNG(t), ImageType: "image/png", SignedAt: signedAt})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := countPDFImages(t, unsigned), countPDFImages(t, signed); got+1 != want {
		t.Fatalf("embedded images: unsigned=%d signed=%d, want exactly one more with a signature", got, want)
	}
}

// F-28: whole quantities print as integers and fractional ones without
// trailing zeros; an empty PIX prints "Não informado" and zero warranty days
// print "não informada" instead of inventing the settings defaults.
func TestFormatQuantityPrintsWholeAsInt(t *testing.T) {
	for value, want := range map[float64]string{2: "2", 1.5: "1.5", 1.25: "1.25", 0.1: "0.1", 10: "10"} {
		if got := formatQuantity(value); got != want {
			t.Errorf("formatQuantity(%v)=%q, want %q", value, got, want)
		}
	}
}

func TestBuildBudgetPDFPrintsFractionalQuantity(t *testing.T) {
	budget := domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items:      []domain.BudgetItem{{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1.5, UnitPrice: 180, TotalPrice: 270, Category: domain.BudgetItemService}},
		TotalValue: 270, FinalValue: 270, WarrantyTerms: "90 dias para mão de obra",
	}
	output, err := BuildBudgetPDF(budget, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	if !strings.Contains(text, "1.5") {
		t.Errorf("fractional quantity must print as 1.5:\n%s", text)
	}
	if strings.Contains(text, "1.50") {
		t.Errorf("quantity must not carry trailing zeros:\n%s", text)
	}
}

func TestBuildServiceOrderPDFWithoutPIXOrWarranty(t *testing.T) {
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 0,
			Status: domain.MaintenanceCompleted,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel"},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	for _, want := range []string{"PIX: Não informado", "Garantia: não informada"} {
		if !strings.Contains(text, want) {
			t.Errorf("OS text missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "gabrielnascimento458@gmail.com") {
		t.Errorf("the builder must not invent a PIX key:\n%s", text)
	}
	if got := formatTechnicianPIX(domain.TechnicianProfile{PIXKey: "pix@example.com"}); got != "PIX: pix@example.com" {
		t.Errorf("PIX without a type must omit the parentheses: %q", got)
	}
}

// F-21: the technician signature image must end above the signature line
// (y+12): its bottom (top + height) never passes y+11, whatever its height
// up to the 14 mm cap.
func TestTechnicianSignatureTopStaysAboveSignatureLine(t *testing.T) {
	for _, height := range []float64{0, 6, 14} {
		top := technicianSignatureTop(200, height)
		if bottom := top + height; bottom > 211 {
			t.Errorf("height %.1f: image bottom %.1f passes y+11", height, bottom)
		}
		if top < 197 {
			t.Errorf("height %.1f: image top %.1f starts above the y-3 slot", height, top)
		}
	}
	if got := technicianSignatureTop(200, 14); got != 197 {
		t.Errorf("full-height image must start at y-3, got %.1f", got)
	}
}

// F-20: an OS without a completion date must not invent a warranty expiry
// from today — it says the date was not informed.
func TestBuildServiceOrderPDFWithoutDateHasNoInventedWarranty(t *testing.T) {
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID:          "service-12345678",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	if !strings.Contains(text, "Garantia: 90 dias — data de conclusão não informada") {
		t.Errorf("missing date must be stated, not invented:\n%s", text)
	}
	if strings.Contains(text, "válida até") {
		t.Errorf("no invented warranty end date may appear:\n%s", text)
	}
}

// F-18: the budget recomputes line totals from quantity × unit price — a
// stored total that disagrees with the inputs is never printed — and the OS
// never prints negative labor when parts cost more than the total.
func TestBuildBudgetPDFRecomputesLineTotals(t *testing.T) {
	budget := domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items:      []domain.BudgetItem{{ID: "i1", Description: "Limpeza de serpentina", Quantity: 2, UnitPrice: 100.005, TotalPrice: 999, Category: domain.BudgetItemService}},
		TotalValue: 999, FinalValue: 999, WarrantyTerms: "90 dias para mão de obra",
	}
	output, err := BuildBudgetPDF(budget, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	if !strings.Contains(text, "R$ 200,01") {
		t.Errorf("recomputed line total must be R$ 200,01:\n%s", text)
	}
	if strings.Contains(text, "R$ 999,00") {
		t.Errorf("stored total R$ 999,00 must never be printed:\n%s", text)
	}
}

func TestBuildServiceOrderPDFNeverPrintsNegativeLabor(t *testing.T) {
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 100, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted, PartsPrice: func() *float64 { value := 150.0; return &value }(),
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	if !strings.Contains(text, "Mão de obra: R$ 0,00") {
		t.Errorf("labor must clamp to R$ 0,00 when parts exceed the total:\n%s", text)
	}
	if strings.Contains(text, "R$ -50,00") || strings.Contains(text, "R$ -") {
		t.Errorf("no negative money value may appear:\n%s", text)
	}
}

// F-17: a long client name or address is truncated to its column instead of
// running past it into the next column.
func TestBuildServiceOrderPDFTruncatesLongLabelValues(t *testing.T) {
	longName := "Antônio Carlos de Albuquerque e Silva Santos Oliveira Pereira de Souza"
	longAddress := strings.Repeat("Rua das Palmeiras Floridas, número 1234, bairro Jardim das Acácias, ", 3)
	address := longAddress
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: longName, Address: &address},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	if !strings.Contains(text, "Antônio Carlos de Albuquerque") {
		t.Errorf("truncated name must keep its beginning:\n%s", text)
	}
	if strings.Contains(text, "Pereira de Souza") {
		t.Errorf("long name must be truncated, tail must not appear:\n%s", text)
	}
	if !strings.Contains(text, "Rua das Palmeiras Floridas") {
		t.Errorf("truncated address must keep its beginning:\n%s", text)
	}
}

// F-16: the technician name on the budget and the OS comes from the
// configured profile, not from a literal. Empty profile falls back to the
// same first name the HTTP handlers use.
func TestPDFsUseProfileTechnicianName(t *testing.T) {
	budget := domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items:      []domain.BudgetItem{{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService}},
		TotalValue: 270, FinalValue: 270, WarrantyTerms: "90 dias para mão de obra",
	}
	profile := domain.TechnicianProfile{Name: "Ana Souza", CNPJ: "00.000.000/0001-00"}
	output, err := BuildBudgetPDF(budget, profile, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if text := extractPDFText(t, output); !strings.Contains(text, "Ana Souza") || strings.Contains(text, "Gabriel") {
		t.Errorf("budget must show the profile technician name:\n%s", text)
	}
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted,
		},
		Profile: profile,
	}
	output, err = GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if text := extractPDFText(t, output); !strings.Contains(text, "Ana Souza") || strings.Contains(text, "Gabriel") {
		t.Errorf("OS must show the profile technician name:\n%s", text)
	}
	// Empty profile name falls back to the first name the handlers use.
	output, err = BuildBudgetPDF(budget, domain.TechnicianProfile{}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if text := extractPDFText(t, output); !strings.Contains(text, "Gabriel") {
		t.Errorf("budget with an empty profile name must fall back:\n%s", text)
	}
}

// F-14: a long warranty term grows the conditions box instead of overflowing
// it, and the technician box keeps its layout at the same height.
func TestBuildBudgetPDFGrowsConditionsBoxForLongWarranty(t *testing.T) {
	budget := domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items:      []domain.BudgetItem{{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService}},
		TotalValue: 270, FinalValue: 270,
		WarrantyTerms: "90 dias para mão de obra e 12 meses para peças originais, com cobertura total de deslocamento e atendimento prioritário em até 48 horas úteis após o chamado",
	}
	output, err := BuildBudgetPDF(budget, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, output)
	for _, want := range []string{
		"CONDIÇÕES", "Garantia parametrizada:", "90 dias para mão de obra",
		// F-16: no profile name here, so the technician box shows the fallback.
		"RESPONSÁVEL TÉCNICO", "Gabriel", "Técnico Responsável",
		"Aguardando assinatura do cliente",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("long-warranty budget text missing %q:\n%s", want, text)
		}
	}
}

// F-12: after F-02, a signed budget and a signed service order must show the
// signature date in the extracted text; an unsigned one must show the wait
// notice and never a signed date.
func TestBuildBudgetPDFShowsClientSignatureDate(t *testing.T) {
	budget := domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva",
		Date: "2026-10-03", ValidUntil: "2026-10-18",
		Items:      []domain.BudgetItem{{ID: "i1", Description: "Limpeza de serpentina", Quantity: 1, UnitPrice: 270, TotalPrice: 270, Category: domain.BudgetItemService}},
		TotalValue: 270, FinalValue: 270, WarrantyTerms: "90 dias para mão de obra",
	}
	profile := domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}
	signed, err := BuildBudgetPDF(budget, profile, ClientSignature{Image: testSignaturePNG(t), ImageType: "image/png", SignedAt: "2026-10-03T15:13:14.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, signed)
	for _, want := range []string{"ASSINATURA DO CLIENTE", "Assinado em 03/10/2026 às 15:13"} {
		if !strings.Contains(text, want) {
			t.Errorf("signed budget text missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Aguardando assinatura") {
		t.Errorf("signed budget must not show the wait notice:\n%s", text)
	}
	unsigned, err := BuildBudgetPDF(budget, profile, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if text := extractPDFText(t, unsigned); strings.Contains(text, "Assinado em") {
		t.Errorf("unsigned budget must not show a signed date:\n%s", text)
	}
}

func TestBuildServiceOrderPDFShowsClientSignatureDate(t *testing.T) {
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	signed, err := GenerateServiceOrder(data, ClientSignature{Image: testSignaturePNG(t), ImageType: "image/png", SignedAt: "2026-10-03T15:13:14.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	text := extractPDFText(t, signed)
	if !strings.Contains(text, "Assinado em 03/10/2026 às 15:13") {
		t.Errorf("signed OS text missing the signed date:\n%s", text)
	}
	if strings.Contains(text, "Aguardando assinatura") {
		t.Errorf("signed OS must not show the wait notice:\n%s", text)
	}
	unsigned, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if text := extractPDFText(t, unsigned); !strings.Contains(text, "Aguardando assinatura do cliente") || strings.Contains(text, "Assinado em") {
		t.Errorf("unsigned OS must show the wait notice and no signed date:\n%s", text)
	}
}

// F-02: the derived service order embeds the client signature the same way.
func TestBuildServiceOrderPDFEmbedsClientSignatureImage(t *testing.T) {
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva"},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status: domain.MaintenanceCompleted,
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}
	unsigned, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := GenerateServiceOrder(data, ClientSignature{Image: testSignaturePNG(t), ImageType: "image/png", SignedAt: "2026-10-03T15:13:14.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := countPDFImages(t, unsigned), countPDFImages(t, signed); got+1 != want {
		t.Fatalf("embedded images: unsigned=%d signed=%d, want exactly one more with a signature", got, want)
	}
}

func TestGenerateServiceOrderPreservesUTF8AndBrandedPDF(t *testing.T) {
	model := "Inverter 12.000 BTU"
	address := "Rua João de Barro, Vitória"
	falseValue := false
	labor, parts := 210.0, 35.5
	data := ServiceOrderData{
		Client:    domain.Client{ID: "client-1", Name: "João Silva", Address: &address},
		Appliance: domain.Appliance{ID: "appliance-1", Brand: "Consul", Model: &model, CapacityBTU: "12000", Room: "Quarto"},
		Record: domain.MaintenanceRecord{
			ID: "service-12345678", Date: "2026-10-03", CompletionDate: "2026-10-03", ReturnDate: "2027-04-03",
			ServiceType: domain.ServiceCleaning, Price: 245.5, LaborPrice: &labor, PartsPrice: &parts,
			PartsUsed: "Bandeja e filtro", PaymentMethod: domain.PaymentPIX, WarrantyDays: 90,
			Status:    domain.MaintenanceCompleted,
			Checklist: &domain.ChecklistData{FiltersWashed: &falseValue, ThermalDeltaT: "9 °C"},
		},
		Profile: domain.TechnicianProfile{Name: "Gabriel", PIXKey: "pix@example.com", PIXType: domain.PIXEmail},
	}

	output, err := GenerateServiceOrder(data, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(output, []byte("%PDF-")) {
		t.Fatalf("expected PDF signature, got %q", output[:minInt(len(output), 8)])
	}
	if len(output) < 300_000 {
		t.Fatalf("PDF too small to include the embedded brand art and font: %d bytes", len(output))
	}
	if !strings.Contains(string(output), "/FontFile2") || !strings.Contains(string(output), "/Subtype /Image") {
		t.Fatal("generated PDF is missing the embedded Unicode font or brand images")
	}
	if previewPath := os.Getenv("INOVAR_PDF_PREVIEW"); previewPath != "" {
		if err := os.WriteFile(previewPath, output, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFormatMoneyUsesBrazilianThousandsAndDecimals(t *testing.T) {
	if got := formatMoney(12345.6); got != "R$ 12.345,60" {
		t.Fatalf("formatMoney()=%q", got)
	}
}

func TestServiceOrderMaterialsPrintsDescriptiveParts(t *testing.T) {
	if got := serviceOrderMaterials(35.5, "Filtro antibacteriano"); got != "Peças/materiais: R$ 35,50 (Filtro antibacteriano)" {
		t.Fatalf("materials line=%q", got)
	}
	if got := serviceOrderMaterials(0, "Filtro antibacteriano"); got != "Materiais/insumos: Filtro antibacteriano (inclusos)" {
		t.Fatalf("zero cost materials line=%q", got)
	}
	if got := serviceOrderMaterials(0, ""); got != "Materiais/insumos: Inclusos" {
		t.Fatalf("no parts materials line=%q", got)
	}
}

func TestServiceChecklistPreservesLegacyMeasurementsAndFalseChecks(t *testing.T) {
	no := false
	for _, test := range []struct {
		name        string
		serviceType domain.ServiceType
		checklist   domain.ChecklistData
		partsUsed   string
		want        []string
	}{
		{
			name: "cleaning", serviceType: domain.ServiceCleaning,
			checklist: domain.ChecklistData{FiltersWashed: &no, DrainUnclogged: &no, ThermalDeltaT: "8 °C", GasPressurePSI: "118", CurrentAmps: "3.4"},
			want:      []string{"[ ] Filtros lavados", "[ ] Dreno desobstruído", "Salto térmico: 8 °C", "Pressão/corrente: 118 / 3.4"},
		},
		{
			name: "installation", serviceType: domain.ServiceInstallation,
			checklist: domain.ChecklistData{BracketLeveled: &no, VacuumMicrons: "420", NitrogenTest: &no, ValvesReleased: &no},
			want:      []string{"[ ] Fixação e nivelamento", "[X] Vácuo: 420", "[ ] Teste de estanqueidade", "[ ] Válvulas liberadas"},
		},
		{
			name: "corrective", serviceType: domain.ServiceCorrective,
			checklist: domain.ChecklistData{TechnicalDiagnosis: "Sensor aberto", CapacitorTested: "35 µF", PartsReplaced: "Sensor", CurrentAmps: "2.1"}, partsUsed: "Sensor",
			want: []string{"Diagnóstico: Sensor aberto", "Peças: Sensor", "Componente: 35 µF", "Corrente: 2.1"},
		},
		{
			name: "refrigerant", serviceType: domain.ServiceRefrigerant,
			checklist: domain.ChecklistData{GasAddedGrams: "550 g", GasPressurePSI: "120", CurrentAmps: "4.2"},
			want:      []string{"Fluido adicionado: 550 g", "Teste de vazamento realizado", "Pressão: 120", "Corrente: 4.2"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			left, right := serviceChecklist(domain.MaintenanceRecord{ServiceType: test.serviceType, PartsUsed: test.partsUsed, Checklist: &test.checklist})
			all := strings.Join(append(left, right...), "\n")
			for _, want := range test.want {
				if !strings.Contains(all, want) {
					t.Errorf("PDF checklist missing %q in:\n%s", want, all)
				}
			}
		})
	}
}

func TestBuildBudgetPDFIncludesBrandUtf8AndLongItemList(t *testing.T) {
	items := make([]domain.BudgetItem, 0, 36)
	for index := 0; index < 36; index++ {
		items = append(items, domain.BudgetItem{
			ID: "item", Description: "Higienização técnica do evaporador e serpentina — etapa número um",
			Quantity: 1, UnitPrice: 185.5, TotalPrice: 185.5, Category: domain.BudgetItemService,
		})
	}
	output, err := BuildBudgetPDF(domain.BudgetEstimate{
		ID: "budget-123", Number: "2026-0042", ClientName: "João da Silva", ClientPhone: "(27) 99999-0000",
		ClientAddress: "Rua João de Barro, Vitória — ES", EquipmentName: "LG Dual Inverter 12.000 BTUs",
		Date: "2026-10-03", ValidUntil: "2026-10-18", Items: items,
		TotalValue: 6678, Discount: 10, FinalValue: 6668, WarrantyTerms: "90 dias para mão de obra",
	}, domain.TechnicianProfile{CNPJ: "00.000.000/0001-00"}, ClientSignature{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(output, []byte("%PDF-")) {
		t.Fatalf("expected PDF signature, got %q", output[:minInt(len(output), 8)])
	}
	if len(output) < 300_000 || !bytes.Contains(output, []byte("/FontFile2")) || !bytes.Contains(output, []byte("/Subtype /Image")) {
		t.Fatalf("PDF missing embedded Unicode font or brand imagery: %d bytes", len(output))
	}
	if previewPath := os.Getenv("INOVAR_BUDGET_PDF_PREVIEW"); previewPath != "" {
		if err := os.MkdirAll(filepath.Dir(previewPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(previewPath, output, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBudgetValidityDaysUsesCivilDates(t *testing.T) {
	if days := budgetValidityDays("2026-03-01", "2026-03-31"); days != 30 {
		t.Fatalf("validity=%d want 30", days)
	}
	if days := budgetValidityDays("invalid", "2026-03-31"); days != 0 {
		t.Fatalf("invalid dates validity=%d want 0", days)
	}
}

// F-01: a nil checklist (nothing answered) must render every item unchecked.
// Only an explicit true may print [X]; nil and false both print [ ].
func TestServiceChecklistNilRendersUnchecked(t *testing.T) {
	for _, serviceType := range []domain.ServiceType{domain.ServiceCleaning, domain.ServiceInstallation} {
		left, right := serviceChecklist(domain.MaintenanceRecord{ServiceType: serviceType, Checklist: nil})
		all := strings.Join(append(left, right...), "\n")
		if strings.Contains(all, "[X]") {
			t.Errorf("nil checklist for %s rendered a checked item:\n%s", serviceType, all)
		}
		if !strings.Contains(all, "[ ]") {
			t.Errorf("nil checklist for %s rendered no unchecked item:\n%s", serviceType, all)
		}
	}
	yes := true
	left, _ := serviceChecklist(domain.MaintenanceRecord{
		ServiceType: domain.ServiceCleaning,
		Checklist:   &domain.ChecklistData{FiltersWashed: &yes},
	})
	if !strings.Contains(strings.Join(left, "\n"), "[X] Filtros lavados") {
		t.Errorf("explicit true must still render [X]: %v", left)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
