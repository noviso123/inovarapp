package pdf

import "embed"

// serviceOrderAssets is the branded artwork and fonts embedded in the PDF
// builders: the letterhead, the footer and the technician signature image,
// plus the DejaVu Sans Condensed fonts that carry the UTF-8 text (F-27).
//
//go:embed assets/INOVAR_HEADER_PDF.png assets/INOVAR_FOOTER_PDF.png assets/INOVAR_SIGNATURE_GABRIEL_PDF.png assets/DejaVuSansCondensed.ttf assets/DejaVuSansCondensed-Bold.ttf
var serviceOrderAssets embed.FS
