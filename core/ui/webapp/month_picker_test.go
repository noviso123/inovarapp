package webapp

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// P1-7: testes de regressão dos controles de mês corrigidos em 08/10/2026
// (d13c256, 8df928d, b2f0eeb, db55681/a7a7212, c361aa3/1339590).
// O padrão de pares/trincas de commits com a mesma mensagem naqueles dias
// mostrava tentativa-e-erro sem trava: estes testes travam o comportamento
// final — seletor compacto (select) em vez do controle nativo iOS grande
// (input[type=month]), contido dentro dos cards, com as regras de CSS
// mirando o seletor real. Um commit único por correção (sem pares de mesma
// mensagem a 2 segundos) é o padrão adotado a partir daqui.

// monthPickerMarkup renders the compact picker and returns its raw HTML.
func monthPickerMarkup(t *testing.T, page *serviceCatalogPage, value string) string {
	t.Helper()
	destination := value
	return app.HTMLString(page.compactMonthPicker(value, &destination))
}

// compacted removes all whitespace, so style/label assertions do not depend
// on go-app's exact serialization spacing.
func compacted(markup string) string {
	return strings.Join(strings.Fields(markup), "")
}

// optionTag returns the <option ...> tag holding the given value, or "".
// It scans option tags only: the <select> tag itself carries the same
// value attribute and must not match.
func optionTag(markup, value string) string {
	needle := `value="` + value + `"`
	rest := markup
	for {
		start := strings.Index(rest, "<option")
		if start < 0 {
			return ""
		}
		rest = rest[start:]
		end := strings.Index(rest, ">")
		if end < 0 {
			return ""
		}
		tag := rest[:end+1]
		if strings.Contains(tag, needle) {
			return tag
		}
		rest = rest[end+1:]
	}
}

func optionSelected(markup, value string) bool {
	tag := optionTag(markup, value)
	return tag != "" && strings.Contains(tag, " selected") && !strings.Contains(tag, `selected="false"`)
}

func expectedMonthOptions(t *testing.T, value string) (first, last, count int) {
	t.Helper()
	year := time.Now().Year()
	first, last = year-10, year+5
	if selected, err := time.Parse("2006-01", value); err == nil {
		if selected.Year() < first {
			first = selected.Year()
		}
		if selected.Year() > last {
			last = selected.Year()
		}
	}
	return first, last, (last - first + 1) * 12
}

func TestCompactMonthPickerIsSelectNotNativeMonthInput(t *testing.T) {
	markup := compacted(monthPickerMarkup(t, &serviceCatalogPage{}, "2026-08"))
	if !strings.Contains(markup, "<select") {
		t.Errorf("month picker should render a <select>, got: %s", markup)
	}
	if !strings.Contains(markup, `class="team-month-picker"`) {
		t.Errorf("month picker should carry class team-month-picker, got: %s", markup)
	}
	if strings.Contains(markup, `type="month"`) {
		t.Errorf("month picker must not use the oversized iOS native input[type=month], got: %s", markup)
	}
	// Containment inside mobile cards: the select must size to its parent.
	for _, style := range []string{"box-sizing:border-box", "width:100%", "max-width:100%", "min-width:0"} {
		if !strings.Contains(markup, style) {
			t.Errorf("month picker missing containment style %q: %s", style, markup)
		}
	}
	// Touch-friendly fixed height, same as the other form controls.
	for _, style := range []string{"height:46px", "font-size:16px"} {
		if !strings.Contains(markup, style) {
			t.Errorf("month picker missing style %q: %s", style, markup)
		}
	}
}

func TestCompactMonthPickerCoversCurrentMonthAndLabels(t *testing.T) {
	now := time.Now()
	value := now.Format("2006-01")
	markup := monthPickerMarkup(t, &serviceCatalogPage{}, value)
	if !optionSelected(markup, value) {
		t.Errorf("month picker should mark the current value %q selected", value)
	}
	compact := compacted(markup)
	names := []string{"Jan", "Fev", "Mar", "Abr", "Mai", "Jun", "Jul", "Ago", "Set", "Out", "Nov", "Dez"}
	for _, name := range names {
		label := fmt.Sprintf("%s/%d", name, now.Year())
		if !strings.Contains(compact, label) {
			t.Errorf("month picker missing label %q", label)
		}
	}
}

func TestCompactMonthPickerOptionCountAndOrder(t *testing.T) {
	value := time.Now().Format("2006-01")
	first, last, count := expectedMonthOptions(t, value)
	markup := monthPickerMarkup(t, &serviceCatalogPage{}, value)
	compact := compacted(markup)
	if got := strings.Count(compact, "<option"); got != count {
		t.Errorf("month picker should offer %d options (%d-%d), got %d", count, first, last, got)
	}
	// A-26: chronological order — oldest month first, newest last, so
	// keyboard and screen-reader users meet the months in time order.
	oldest := fmt.Sprintf(`value="%04d-01"`, first)
	newest := fmt.Sprintf(`value="%04d-12"`, last)
	oldestAt := strings.Index(compact, oldest)
	newestAt := strings.Index(compact, newest)
	if oldestAt < 0 {
		t.Errorf("month picker missing oldest option %s", oldest)
	}
	if newestAt < 0 {
		t.Errorf("month picker missing newest option %s", newest)
	}
	if oldestAt >= 0 && newestAt >= 0 && oldestAt > newestAt {
		t.Errorf("month picker should list oldest (%s) before newest (%s)", oldest, newest)
	}
	if !strings.Contains(compact, fmt.Sprintf("Jan/%d", first)) {
		t.Errorf("month picker first label should be Jan / %d", first)
	}
	if !strings.Contains(compact, fmt.Sprintf("Dez/%d", last)) {
		t.Errorf("month picker last label should be Dez / %d", last)
	}
}

func TestCompactMonthPickerExtendsRangeForOutOfRangeValue(t *testing.T) {
	// Values outside the default year-10..year+5 window must stay
	// selectable instead of rendering a select with nothing selected.
	for _, value := range []string{"2000-05", "2040-01"} {
		markup := monthPickerMarkup(t, &serviceCatalogPage{}, value)
		if !optionSelected(markup, value) {
			t.Errorf("out-of-range value %q should be present and selected", value)
		}
		_, _, count := expectedMonthOptions(t, value)
		if got := strings.Count(compacted(markup), "<option"); got != count {
			t.Errorf("out-of-range value %q should offer %d options, got %d", value, count, got)
		}
	}
}

func TestCompactMonthPickerInvalidValueKeepsDefaultRange(t *testing.T) {
	for _, value := range []string{"", "not-a-month", "2026-13", "2026-00"} {
		markup := monthPickerMarkup(t, &serviceCatalogPage{}, value)
		_, _, count := expectedMonthOptions(t, value)
		if got := strings.Count(compacted(markup), "<option"); got != count {
			t.Errorf("invalid value %q should keep the default %d options, got %d", value, count, got)
		}
		// go-app renders unselected options as selected="false"; no
		// option may carry a bare selected attribute.
		compact := compacted(markup)
		if strings.Contains(compact, "selectedvalue=") || strings.Contains(compact, "selected>") {
			t.Errorf("invalid value %q must not select any option", value)
		}
	}
}

func TestFinancePanelUsesCompactMonthPicker(t *testing.T) {
	page := &serviceCatalogPage{}
	markup := app.HTMLString(page.teamFinancePanel())
	if !strings.Contains(markup, `class="team-month-picker"`) {
		t.Errorf("finance panel should use the compact month picker, got: %s", markup)
	}
	if strings.Contains(markup, `type="month"`) {
		t.Errorf("finance panel must not use the native input[type=month]: %s", markup)
	}
	if !strings.Contains(markup, `class="team-finance__heading-controls"`) {
		t.Errorf("finance panel should keep the heading controls container: %s", markup)
	}
	if page.teamFinanceMonth != time.Now().Format("2006-01") {
		t.Errorf("finance panel should default the month to the current month, got %q", page.teamFinanceMonth)
	}
}

func TestBudgetsPanelUsesCompactMonthPicker(t *testing.T) {
	page := &serviceCatalogPage{}
	markup := app.HTMLString(page.detailedTeamBudgetsPanel())
	if !strings.Contains(markup, `class="team-month-picker"`) {
		t.Errorf("budgets panel should use the compact month picker, got: %s", markup)
	}
	if strings.Contains(markup, `type="month"`) {
		t.Errorf("budgets panel must not use the native input[type=month]: %s", markup)
	}
	if !strings.Contains(markup, `team-budget-finance`) {
		t.Errorf("budgets panel should keep the finance grid container: %s", markup)
	}
	if page.teamBudgetMonth != time.Now().Format("2006-01") {
		t.Errorf("budgets panel should default the month to the current month, got %q", page.teamBudgetMonth)
	}
}

// A fonte do stylesheet é static/web/inovar.css; web/inovar.css é a saída
// do build (O-13: minificada com esbuild) e por isso pode divergir da
// fonte — mas só como minificação: mesmo conteúdo, menor, sem regras
// mortas. As regras do month picker precisam mirar o select que existe
// de fato — input[type="month"] não existe mais em lugar nenhum do repo,
// então regras para ele estão mortas.
func TestMonthPickerCSSRulesTargetTheRealSelect(t *testing.T) {
	paths := []string{"static/web/inovar.css", "../../../web/inovar.css"}
	contents := make([]string, len(paths))
	for i, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("cannot read %s: %v", path, err)
		}
		contents[i] = string(raw)
	}
	if contents[0] != contents[1] {
		// Divergência legítima só como minificação do build (O-13):
		// a cópia de web/ precisa ser menor, começar com ":root{" e
		// manter as mesmas regras do month picker.
		if !strings.HasPrefix(strings.TrimSpace(contents[1]), ":root{") {
			t.Errorf("web/inovar.css diverged from the source but is not the minified build output (want :root{ prefix)")
		}
		if len(contents[1]) >= len(contents[0]) {
			t.Errorf("web/inovar.css diverged but is not smaller than the source (%d vs %d bytes)", len(contents[1]), len(contents[0]))
		}
	}
	for i, css := range contents {
		if !strings.Contains(css, "select.team-month-picker") {
			t.Errorf("%s has no rule for select.team-month-picker", paths[i])
		}
		if strings.Contains(css, `input[type="month"] {`) {
			t.Errorf("%s still has a dead input[type=\"month\"] rule; no month input exists anymore", paths[i])
		}
		if strings.Contains(css, "::-webkit-date-and-time-value") {
			t.Errorf("%s still has a dead ::-webkit-date-and-time-value rule for date inputs that no longer exist", paths[i])
		}
		// The select must get the same visual treatment as the sibling
		// inputs (border, radius, background, text color). Whitespace is
		// stripped from the CSS first, so fragments use no spaces.
		compact := strings.Join(strings.Fields(css), "")
		for _, fragment := range []string{"border:1pxsolid#cbd5e1", "border-radius:10px", "background:#fff", "color:#172033"} {
			if !strings.Contains(compact, fragment) {
				t.Errorf("%s: team-month-picker rule missing %q", paths[i], fragment)
			}
		}
	}
}
