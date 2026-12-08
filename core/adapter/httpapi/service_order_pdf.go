package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"inovarapp/core/adapter/pdf"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/whatsapp"
	"inovarapp/core/adapter/whatsappqueue"
	"inovarapp/core/domain"
)

type ServiceOrderPDFHandler struct {
	Supabase         *supabase.Client
	WhatsApp         whatsapp.Sender
	WhatsAppDefaults whatsapp.Config
}

type serviceOrderPDFRequest struct {
	ServiceID    string `json:"service_id"`
	SendWhatsApp bool   `json:"send_whatsapp"`
}

var (
	serviceOrderPaymentPattern = regexp.MustCompile(`Pagamento: (PIX|Cartão Crédito|Cartão Débito|Dinheiro|A Faturar)\.`)
	unsafeFileNamePattern      = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
)

// serviceOrderSignedURLTTLSeconds is the lifetime of a service-order PDF link
// sent by WhatsApp: 30 days, a receipt/warranty document the customer keeps
// (F-23). The budget link keeps 7 days — see budgetSignedURLTTLSeconds.
const serviceOrderSignedURLTTLSeconds = 30 * 24 * 60 * 60

// safeFileNamePart transliterates accented letters (João → Joao) and replaces
// anything outside [a-zA-Z0-9_-] with "_", so the ASCII filename stays
// readable instead of "Jo_o_da_Silva" (F-22).
func safeFileNamePart(value string) string {
	return unsafeFileNamePattern.ReplaceAllString(transliterateFileName(value), "_")
}

// transliterateFileName strips diacritics via NFD decomposition.
func transliterateFileName(value string) string {
	var out strings.Builder
	for _, r := range norm.NFD.String(value) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// fileNamePartUTF8 keeps the original letters (accents included) but replaces
// header-unsafe characters with "_"; used for the filename* value (F-22).
func fileNamePartUTF8(value string) string {
	var out strings.Builder
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			out.WriteRune(r)
		} else {
			out.WriteByte('_')
		}
	}
	return out.String()
}

// rfc5987Value percent-encodes a UTF-8 filename per RFC 5987: attr-chars pass
// through, everything else becomes %XX.
func rfc5987Value(value string) string {
	var out strings.Builder
	for _, c := range []byte(value) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.IndexByte("!#$&+-.^_`|~", c) >= 0 {
			out.WriteByte(c)
		} else {
			fmt.Fprintf(&out, "%%%02X", c)
		}
	}
	return out.String()
}

// setPDFDownloadHeaders sets the download headers for a generated PDF: an
// ASCII filename fallback plus the RFC 5987 UTF-8 filename*, and the exact
// Content-Length (F-22).
func setPDFDownloadHeaders(w http.ResponseWriter, fileName, fileNameUTF8 string, contentLength int) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", fileName, rfc5987Value(fileNameUTF8)))
	w.Header().Set("Content-Length", strconv.Itoa(contentLength))
	w.Header().Set("Cache-Control", "no-store")
}

func (h ServiceOrderPDFHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	if !isTeamRole(caller.Role) && caller.Role != domain.RoleCustomer {
		writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe Inovar pode gerar a ordem de serviço"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var request serviceOrderPDFRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || strings.TrimSpace(request.ServiceID) == "" {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe uma ordem de serviço válida"})
		return
	}
	// F-27: services.id is a UUID — reject anything else with the same 400
	// the budget handler returns for a malformed budget id.
	if _, err := uuid.Parse(strings.TrimSpace(request.ServiceID)); err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe uma ordem de serviço válida"})
		return
	}
	data, phone, profile, err := h.loadServiceOrder(r.Context(), caller, request.ServiceID)
	if err != nil {
		// F-27: the client gets a generic error; the detail goes to the
		// server log, never to the response.
		log.Printf("service order pdf: load service %s: %v", request.ServiceID, err)
		// F-07: a customer who cannot see the service gets "not found", not a
		// backend error that leaks that the id exists.
		if caller.Role == domain.RoleCustomer {
			writeResourceJSON(w, http.StatusNotFound, map[string]string{"error": "Ordem de serviço não encontrada"})
			return
		}
		writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível carregar os dados da ordem de serviço"})
		return
	}
	// F-07: a customer may download their own service order. RLS already
	// filters the read above; this rejects a row that is visible but not
	// theirs. WhatsApp sending stays team-only: a customer request ignores
	// the flag instead of queueing a message to themselves.
	sendWhatsApp := request.SendWhatsApp && isTeamRole(caller.Role)
	if caller.Role == domain.RoleCustomer {
		customerID, err := callerCustomerIDFor(r.Context(), h.Supabase, caller)
		if err != nil || customerID == "" || customerID != data.Client.ID {
			writeResourceJSON(w, http.StatusNotFound, map[string]string{"error": "Ordem de serviço não encontrada"})
			return
		}
	}
	signature := h.resolveServiceOrderSignature(r.Context(), caller, data.Record.ID)
	output, err := pdf.BuildServiceOrderPDF(data.Client, data.Appliance, data.Record, profile, signature)
	if err != nil {
		log.Printf("service order pdf: build service %s: %v", request.ServiceID, err)
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Não foi possível gerar o PDF da ordem de serviço"})
		return
	}
	fileBase := safeFileNamePart(data.Client.Name)
	if fileBase == "" {
		fileBase = "Cliente"
	}
	fileBaseUTF8 := fileNamePartUTF8(data.Client.Name)
	if fileBaseUTF8 == "" {
		fileBaseUTF8 = "Cliente"
	}
	fileName := fmt.Sprintf("OS_INOVAR_%s_%s.pdf", fileBase, safeFileNamePart(data.Record.ID))
	fileNameUTF8 := fmt.Sprintf("OS_INOVAR_%s_%s.pdf", fileBaseUTF8, fileNamePartUTF8(data.Record.ID))
	if sendWhatsApp {
		fileID := uuid.NewString()
		objectPath := "os-orcamentos/" + time.Now().UTC().Format("2006-01-02") + "/" + fileID + ".pdf"
		if err := h.Supabase.UploadPrivateObject(r.Context(), objectPath, "application/pdf", output); err != nil {
			log.Printf("service order pdf: upload service %s: %v", request.ServiceID, err)
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível salvar o PDF da ordem de serviço"})
			return
		}
		// F-23: the service-order link is a receipt/warranty document the
		// customer keeps (30 days); the budget link is a short-lived proposal
		// link (7 days) — see budgetSignedURLTTLSeconds. Deliberate.
		signedURL, err := h.Supabase.CreatePrivateSignedURL(r.Context(), objectPath, serviceOrderSignedURLTTLSeconds)
		if err != nil {
			log.Printf("service order pdf: signed URL service %s: %v", request.ServiceID, err)
			writeResourceJSON(w, http.StatusBadGateway, map[string]string{"error": "Não foi possível criar o link privado do PDF"})
			return
		}
		w.Header().Set("X-Service-Order-URL", signedURL)
		w.Header().Set("X-Service-Order-WhatsApp", "not-configured")
		message := serviceOrderWhatsAppMessage(data, profile)
		if strings.TrimSpace(phone) != "" {
			queueErr := whatsappqueue.Enqueue(r.Context(), h.Supabase, whatsappqueue.EnqueueInput{
				IdempotencyKey: "os-comprovante:" + data.Record.ID + ":" + uuid.NewString(),
				EventType:      "ordem_servico_concluida", RecipientPhone: phone, MessageText: message,
				DocumentStoragePath: objectPath, DocumentName: fileName,
				SourceEntityType: "servico", SourceEntityID: data.Record.ID,
			})
			if queueErr != nil {
				w.Header().Set("X-Service-Order-WhatsApp", "queue-error")
			} else {
				w.Header().Set("X-Service-Order-WhatsApp", "queued")
			}
		}
	}
	w.Header().Set("X-Service-Order-File", fileName)
	setPDFDownloadHeaders(w, fileName, fileNameUTF8, len(output))
	if sendWhatsApp {
		w.Header().Set("X-Service-Order-PDF-Generated", "true")
	}
	_, _ = w.Write(output)
}

func (h ServiceOrderPDFHandler) loadServiceOrder(ctx context.Context, caller supabase.Caller, serviceID string) (pdf.ServiceOrderData, string, domain.TechnicianProfile, error) {
	query := url.Values{}
	query.Set("id", "eq."+serviceID)
	query.Set("select", "*,customers:cliente_id(*),air_conditioners:aparelho_id(*)")
	result, err := h.Supabase.UserRequest(ctx, caller.Token, "/rest/v1/services?"+query.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil || result.StatusCode != http.StatusOK {
		return pdf.ServiceOrderData{}, "", domain.TechnicianProfile{}, fmt.Errorf("read service order: status=%d err=%v", result.StatusCode, err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(result.Body, &rows); err != nil || len(rows) != 1 {
		return pdf.ServiceOrderData{}, "", domain.TechnicianProfile{}, fmt.Errorf("service order is not visible: %w", err)
	}
	row := rows[0]
	clientRow, ok := nestedRelation(row["customers"])
	if !ok {
		return pdf.ServiceOrderData{}, "", domain.TechnicianProfile{}, fmt.Errorf("customer is not linked")
	}
	applianceRow, ok := nestedRelation(row["air_conditioners"])
	if !ok {
		return pdf.ServiceOrderData{}, "", domain.TechnicianProfile{}, fmt.Errorf("appliance is not linked")
	}
	profile := h.loadDocumentProfile(ctx)
	client := serviceOrderClient(clientRow)
	appliance := serviceOrderAppliance(applianceRow)
	encoded, err := json.Marshal(row)
	if err != nil {
		return pdf.ServiceOrderData{}, "", domain.TechnicianProfile{}, err
	}
	var service supabase.SupabaseServiceRow
	if err := json.Unmarshal(encoded, &service); err != nil {
		return pdf.ServiceOrderData{}, "", domain.TechnicianProfile{}, err
	}
	record := supabase.MapSupabaseServiceToLocal(service, profile, time.Now())
	if matches := serviceOrderPaymentPattern.FindStringSubmatch(service.Notes); len(matches) > 1 {
		record.PaymentMethod = domain.PaymentMethod(matches[1])
	}
	return pdf.ServiceOrderData{Client: client, Appliance: appliance, Record: record, Profile: profile}, client.Phone, profile, nil
}

func (h ServiceOrderPDFHandler) loadDocumentProfile(ctx context.Context) domain.TechnicianProfile {
	profile := domain.TechnicianProfile{}
	config, err := (SettingsHandler{Supabase: h.Supabase}).loadSettings(ctx)
	if err != nil {
		config = defaultTechnicianSettings()
	}
	profileRaw, _ := json.Marshal(config)
	_ = json.Unmarshal(profileRaw, &profile)
	if profile.Name == "" {
		profile.Name = "Gabriel"
	}
	return profile
}

// resolveServiceOrderSignature finds the signed budget linked to this service
// (budgets.service_id) and returns its customer signature for the OS PDF.
// Best-effort: any failure leaves the PDF with "Aguardando assinatura do
// cliente" instead of failing the document.
func (h ServiceOrderPDFHandler) resolveServiceOrderSignature(ctx context.Context, caller supabase.Caller, serviceID string) pdf.ClientSignature {
	query := url.Values{"service_id": {"eq." + serviceID}, "select": {"*"}}
	result, err := h.Supabase.UserRequest(ctx, caller.Token, "/rest/v1/budgets?"+query.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil || result.StatusCode != http.StatusOK {
		return pdf.ClientSignature{}
	}
	var rows []supabase.SupabaseBudget
	if err := json.Unmarshal(result.Body, &rows); err != nil {
		return pdf.ClientSignature{}
	}
	resolver := BudgetPDFHandler{Supabase: h.Supabase}
	for _, row := range rows {
		budget := supabase.MapSupabaseBudgetToLocal(row)
		if signature := resolver.resolveBudgetSignature(ctx, budget); len(signature.Image) > 0 || strings.TrimSpace(signature.SignedAt) != "" {
			return signature
		}
	}
	return pdf.ClientSignature{}
}

func serviceOrderWhatsAppMessage(data pdf.ServiceOrderData, profile domain.TechnicianProfile) string {
	firstName := data.Client.Name
	if fields := strings.Fields(firstName); len(fields) > 0 {
		firstName = fields[0]
	}
	osID := strings.ToUpper(strings.TrimSpace(data.Record.ID))
	if len(osID) > 6 {
		osID = osID[:6]
	}
	date := data.Record.Date
	if parsed, err := time.Parse("2006-01-02", date); err == nil {
		date = parsed.Format("02/01/2006")
	}
	warranty := ""
	if data.Record.WarrantyDays != 0 {
		warranty = fmt.Sprintf("%d dias", data.Record.WarrantyDays)
	}
	business := strings.TrimSpace(profile.BusinessName)
	if business == "" {
		business = "Inovar Refrigeração"
	}
	return domain.ApplyWhatsAppPlaceholders(domain.ResolveWhatsAppTemplate(profile.WhatsAppMessages, "os_concluida"), map[string]string{
		"cliente": firstName, "os": "OS#" + osID, "servico": serviceOrderTypeLabel(data.Record.ServiceType),
		"data": date, "garantia": warranty, "empresa": business, "app": domain.AppPublicURL,
	})
}

func serviceOrderTypeLabel(serviceType domain.ServiceType) string {
	switch serviceType {
	case domain.ServiceCleaning:
		return "Limpeza de Ar"
	case domain.ServiceCorrective:
		return "Manutenção Corretiva"
	case domain.ServiceInstallation:
		return "Instalação"
	case domain.ServiceRefrigerant:
		return "Carga de Gás"
	default:
		return string(serviceType)
	}
}

func nestedRelation(value any) (map[string]any, bool) {
	if record, ok := value.(map[string]any); ok {
		return record, true
	}
	if records, ok := value.([]any); ok && len(records) > 0 {
		record, ok := records[0].(map[string]any)
		return record, ok
	}
	return nil, false
}

func serviceOrderClient(row map[string]any) domain.Client {
	client := domain.Client{ID: stringField(row, "id"), Name: stringField(row, "nome"), Phone: stringField(row, "whatsapp"), CreatedAt: stringField(row, "created_at")}
	client.Document = stringPointer(row, "cpf_cnpj")
	client.Address = stringPointer(row, "endereco")
	client.Neighborhood = stringPointer(row, "bairro")
	client.City = stringPointer(row, "cidade")
	return client
}

func serviceOrderAppliance(row map[string]any) domain.Appliance {
	return domain.Appliance{
		ID: stringField(row, "id"), Brand: stringField(row, "marca"), Model: stringPointer(row, "modelo"),
		Type: domain.ApplianceType(stringField(row, "tipo")), CapacityBTU: numberString(row["btus"]), Room: stringField(row, "ambiente"),
	}
}

func stringField(row map[string]any, key string) string {
	value, _ := row[key].(string)
	return strings.TrimSpace(value)
}

func stringPointer(row map[string]any, key string) *string {
	value := stringField(row, key)
	if value == "" {
		return nil
	}
	return &value
}

func numberString(value any) string {
	switch number := value.(type) {
	case float64:
		return strconv.FormatInt(int64(number), 10)
	case string:
		return strings.TrimSpace(number)
	default:
		return ""
	}
}

func lastServiceOrderChars(value string, count int) string {
	if len(value) <= count {
		return value
	}
	return value[len(value)-count:]
}
