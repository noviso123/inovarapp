package webapp

import (
	"os"
	"regexp"
	"testing"
)

// O-29: guarda contra TODOs reais em team_contact_center.go e
// team_month_calendar.go.
//
// O contador da reconciliação (5 e 4 ocorrências de "TODO") era um falso
// positivo: um grep simples casa a palavra portuguesa "TODOS" — valor do
// filtro "todos" ("TODOS", rótulo "Todos") — que não é um marcador de
// tarefa pendente e não pode ser renomeado sem mudar o comportamento do
// filtro. Não há nenhum TODO/FIXME real nesses arquivos. Este teste trava
// isso com fronteira de palavra: ele falha se um TODO ou FIXME de verdade
// aparecer, e ignora "TODOS".
var todoMarkerPattern = regexp.MustCompile(`\b(TODO|FIXME)\b`)

func TestTeamFilesHaveNoRealTodoMarkers(t *testing.T) {
	for _, file := range []string{"team_contact_center.go", "team_month_calendar.go"} {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if match := todoMarkerPattern.Find(content); match != nil {
			t.Errorf("%s contém marcador real %q", file, match)
		}
	}
}
