//go:build !js

package webapp

import (
	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// requestServiceOrderPDF downloads the service order PDF over HTTP and saves
// it to the user's Downloads folder on native (non-web) builds, where the
// browser anchor-download path does not exist (F-25). The WhatsApp queue
// status and the signed URL come from the response headers, exactly like the
// web bridge.
func requestServiceOrderPDF(ctx app.Context, endpoint, token, serviceID string, sendWhatsApp bool) serviceOrderPDFResult {
	_ = ctx
	body, header, status, err := postPDFDownload(endpoint, token, map[string]any{"service_id": serviceID, "send_whatsapp": sendWhatsApp})
	if err != nil {
		return serviceOrderPDFResult{status: status, err: err}
	}
	fileName := header.Get("X-Service-Order-File")
	if fileName == "" {
		fileName = "ordem-de-servico.pdf"
	}
	if _, err := savePDFToDownloads(fileName, body); err != nil {
		return serviceOrderPDFResult{status: status, err: err}
	}
	return serviceOrderPDFResult{status: status, whatsapp: header.Get("X-Service-Order-WhatsApp"), url: header.Get("X-Service-Order-URL")}
}
