// Package pdf renders the printable artifacts of the app: the commercial
// budget (BuildBudgetPDF) and the service order / warranty receipt
// (BuildServiceOrderPDF, GenerateServiceOrder).
//
// Decision (F-26): the PDF is the printable artifact. There is no separate
// HTML print view and no window.print path. One artifact, generated
// server-side, is what the customer signs, what the team sends on WhatsApp,
// and what the customer prints — so the printed page can never disagree with
// the document that was approved.
//
// Consequences of that decision:
//
//   - The builders own pagination. Content is measured with SplitText before
//     it is drawn (service box, checklist items, conditions, notes and
//     attachments); a section that no longer fits moves to a fresh page, and
//     anything beyond its caps is truncated with "…" instead of overflowing
//     into the footer or the next section. Nothing is allowed to rely on a
//     browser to paginate.
//   - Branding is embedded: the header, footer and technician signature are
//     images in assets/, drawn on every page. A page without them is a bug,
//     not a theme.
//   - Values are recomputed, never copied: budget line totals come from
//     quantity × unit price (domain.BudgetLineTotal) and totals from
//     domain.CalculateBudgetTotals; the OS labor line is clamped at zero.
//     A stored total that disagrees with its inputs is never printed.
//   - A missing client signature is printed as "Aguardando assinatura do
//     cliente", never as a blank line that could be mistaken for approval.
//     A service order for a service that is not completed is printed as
//     "PRÉVIA" and its warranty counts from a completion that has not
//     happened yet.
//   - Filenames are produced by the HTTP handlers, not here: the builders
//     only render bytes.
//
// Tests live in service_order_test.go and extract the generated text
// (extract_test.go) instead of grepping compressed PDF bytes.
package pdf
