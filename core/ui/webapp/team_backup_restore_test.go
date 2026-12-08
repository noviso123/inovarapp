package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// A-17: the backup restore confirmation is the app's own accessible dialog,
// not the native window.confirm().
func TestTeamBackupRestoreDialog(t *testing.T) {
	p := &serviceCatalogPage{teamBackupPending: `{"clientes":[]}`}
	markup := app.HTMLString(p.teamBackupRestoreDialog())
	for _, want := range []string{
		`id="team-backup-restore-dialog"`,
		`role="dialog"`,
		`aria-modal`,
		`aria-labelledby="team-backup-restore-dialog-title"`,
		`id="team-backup-restore-dialog-title"`,
		"Restaurar backup",
		"Os registros com o mesmo ID serão atualizados; os demais serão adicionados. Nenhum registro será excluído.",
		"Cancelar",
		"Sim, restaurar",
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("backup restore dialog missing %q", want)
		}
	}
}

func TestBackupRestoreBridgesUnavailableOutsideBrowser(t *testing.T) {
	if _, err := selectTeamBackupFile(); err == nil {
		t.Error("selectTeamBackupFile should fail outside the browser")
	}
	if _, err := uploadTeamBackupContent("https://example.invalid/api/backup", "token", "{}"); err == nil {
		t.Error("uploadTeamBackupContent should fail outside the browser")
	}
}
