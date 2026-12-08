package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"inovarapp/core/adapter/pdf"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/domain"
)

type BudgetPDFHandler struct{ Supabase *supabase.Client }

type budgetPDFRequest struct {
	BudgetID string `json:"budget_id"`
}

func (h BudgetPDFHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		writeResourceJSON(w, http.StatusForbidden, map[string]string{"error": "Somente a equipe Inovar pode gerar o PDF do orçamento"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var request budgetPDFRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe um orçamento válido"})
		return
	}
	if _, err := uuid.Parse(strings.TrimSpace(request.BudgetID)); err != nil {
		writeResourceJSON(w, http.StatusBadRequest, map[string]string{"error": "Informe um orçamento válido"})
		return
	}
	budget, err := h.loadBudgetForPDF(r.Context(), caller, request.BudgetID)
	if err != nil {
		// F-27: the client gets a generic "not found"; the detail goes to
		// the server log, never to the response.
		log.Printf("budget pdf: load budget %s: %v", request.BudgetID, err)
		writeResourceJSON(w, http.StatusNotFound, map[string]string{"error": "Orçamento não encontrado"})
		return
	}
	// F-07: a customer may download their own budget. RLS already filters
	// the read above; this rejects a row that is visible but not theirs.
	if caller.Role == domain.RoleCustomer {
		customerID, err := callerCustomerIDFor(r.Context(), h.Supabase, caller)
		if err != nil || customerID == "" || customerID != budget.ClientID {
			writeResourceJSON(w, http.StatusNotFound, map[string]string{"error": "Orçamento não encontrado"})
			return
		}
	}
	profile := h.loadBudgetPDFProfile(r.Context())
	output, err := pdf.BuildBudgetPDF(budget, profile, h.resolveBudgetSignature(r.Context(), budget))
	if err != nil {
		log.Printf("budget pdf: build budget %s: %v", request.BudgetID, err)
		writeResourceJSON(w, http.StatusInternalServerError, map[string]string{"error": "Não foi possível gerar o PDF do orçamento"})
		return
	}
	name := safeFileNamePart(budget.ClientName)
	if name == "" {
		name = "Cliente"
	}
	nameUTF8 := fileNamePartUTF8(budget.ClientName)
	if nameUTF8 == "" {
		nameUTF8 = "Cliente"
	}
	identifier := safeFileNamePart(budget.Number)
	identifierUTF8 := fileNamePartUTF8(budget.Number)
	if identifier == "" {
		identifier = safeFileNamePart(budget.ID)
	}
	if identifierUTF8 == "" {
		identifierUTF8 = fileNamePartUTF8(budget.ID)
	}
	fileName := fmt.Sprintf("ORCAMENTO_INOVAR_%s_%s.pdf", name, identifier)
	fileNameUTF8 := fmt.Sprintf("ORCAMENTO_INOVAR_%s_%s.pdf", nameUTF8, identifierUTF8)
	setPDFDownloadHeaders(w, fileName, fileNameUTF8, len(output))
	_, _ = w.Write(output)
}

func (h BudgetPDFHandler) loadBudgetForPDF(ctx context.Context, caller supabase.Caller, id string) (domain.BudgetEstimate, error) {
	query := url.Values{"id": {"eq." + id}, "select": {"*"}}
	result, err := h.Supabase.UserRequest(ctx, caller.Token, "/rest/v1/budgets?"+query.Encode(), supabase.RequestOptions{Method: http.MethodGet})
	if err != nil || result.StatusCode != http.StatusOK {
		return domain.BudgetEstimate{}, fmt.Errorf("read budget: status=%d err=%v", result.StatusCode, err)
	}
	var rows []supabase.SupabaseBudget
	if err := json.Unmarshal(result.Body, &rows); err != nil || len(rows) != 1 {
		return domain.BudgetEstimate{}, fmt.Errorf("budget is not visible")
	}
	return supabase.MapSupabaseBudgetToLocal(rows[0]), nil
}

func (h BudgetPDFHandler) loadBudgetPDFProfile(ctx context.Context) domain.TechnicianProfile {
	profile := domain.TechnicianProfile{}
	config, err := (SettingsHandler{Supabase: h.Supabase}).loadSettings(ctx)
	if err != nil {
		config = defaultTechnicianSettings()
	}
	encoded, _ := json.Marshal(config)
	_ = json.Unmarshal(encoded, &profile)
	if profile.Name == "" {
		profile.Name = "Gabriel"
	}
	return profile
}

// resolveBudgetSignature loads the customer's drawn approval for the PDF.
// Legacy budgets keep the signature embedded in the metadata; new approvals
// store one PNG/JPEG object in private Storage and keep only its path. A
// corrupt or unreadable signature degrades to "Aguardando assinatura do
// cliente" instead of failing the document.
func (h BudgetPDFHandler) resolveBudgetSignature(ctx context.Context, budget domain.BudgetEstimate) pdf.ClientSignature {
	signature := pdf.ClientSignature{}
	if budget.SignedAt != nil {
		signature.SignedAt = strings.TrimSpace(*budget.SignedAt)
	}
	if budget.Signature != nil && strings.TrimSpace(*budget.Signature) != "" {
		if image, contentType, err := domain.DecodeBudgetSignature(*budget.Signature); err == nil {
			signature.Image, signature.ImageType = image, contentType
			return signature
		}
	}
	if budget.SignaturePath != nil && strings.TrimSpace(*budget.SignaturePath) != "" {
		path := strings.TrimSpace(*budget.SignaturePath)
		result, err := h.Supabase.ServiceRequest(ctx, "/storage/v1/object/documentos-inovar/"+path, supabase.RequestOptions{Method: http.MethodGet})
		if err == nil && result.StatusCode == http.StatusOK && len(result.Body) > 0 {
			contentType := "image/png"
			if strings.HasSuffix(strings.ToLower(path), ".jpg") || strings.HasSuffix(strings.ToLower(path), ".jpeg") {
				contentType = "image/jpeg"
			}
			if err := domain.ValidateBudgetSignatureBytes(result.Body, contentType); err == nil {
				signature.Image, signature.ImageType = result.Body, contentType
			}
		}
	}
	return signature
}
