package alertcron

import (
	"testing"
	"time"

	"inovarapp/core/domain"
)

// P2-10: as expirações da fila são instantes absolutos derivados do
// horário de Brasília; estes testes travam a conversão BRT→UTC usada
// pelo cron diário e pelo aviso de "1 hora antes".
func TestAppointmentExpiryConvertsBrasiliaToUTC(t *testing.T) {
	cases := []struct {
		name  string
		date  string
		clock string
		grace time.Duration
		want  string
	}{
		{"14:30 BRT + 2h de tolerância", "2026-12-10", "14:30", 2 * time.Hour, "2026-12-10T19:30:00Z"},
		{"sem hora usa 23:59 BRT + tolerância", "2026-12-10", "", 3 * time.Hour, "2026-12-11T05:59:00Z"},
		{"hora com segundos é truncada para HH:MM", "2026-12-10", "09:05:30", time.Hour, "2026-12-10T13:05:00Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := appointmentExpiry(tc.date, tc.clock, tc.grace)
			if got.Format(time.RFC3339) != tc.want {
				t.Fatalf("appointmentExpiry = %s, want %s", got.Format(time.RFC3339), tc.want)
			}
		})
	}
}

func TestAppointmentExpiryFallsBackTo24hOnInvalidDate(t *testing.T) {
	before := time.Now().UTC()
	got := appointmentExpiry("10/12/2026", "14:30", 2*time.Hour)
	after := time.Now().UTC()
	if got.Before(before.Add(23*time.Hour)) || got.After(after.Add(25*time.Hour)) {
		t.Fatalf("appointmentExpiry with invalid date = %s, want ~now+24h", got.Format(time.RFC3339))
	}
}

func TestMaintenanceReminderExpiryUsesBrasiliaMidnight(t *testing.T) {
	cases := []struct {
		name     string
		expected string
		bucket   int
		interval int
		want     string
	}{
		{"bucket 0 avança um intervalo a partir do vencimento", "2026-10-03", 0, 7, "2026-10-10T03:00:00Z"},
		{"bucket 1 avança dois intervalos", "2026-10-03", 1, 7, "2026-10-17T03:00:00Z"},
		{"intervalo de 30 dias", "2026-10-03", 0, 30, "2026-11-02T03:00:00Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := maintenanceReminderExpiry(tc.expected, tc.bucket, tc.interval)
			if got.Format(time.RFC3339) != tc.want {
				t.Fatalf("maintenanceReminderExpiry = %s, want %s", got.Format(time.RFC3339), tc.want)
			}
		})
	}
}

func TestMaintenanceReminderBucketCountsLateDaysInBrasilia(t *testing.T) {
	location := domain.SaoPauloLocation()
	cases := []struct {
		name     string
		expected string
		interval int
		today    time.Time
		want     int
	}{
		{"no dia do vencimento", "2026-10-03", 7, time.Date(2026, 10, 3, 9, 0, 0, 0, location), 0},
		{"antes do vencimento", "2026-10-03", 7, time.Date(2026, 10, 1, 9, 0, 0, 0, location), 0},
		{"7 dias de atraso, intervalo 7", "2026-10-03", 7, time.Date(2026, 10, 10, 9, 0, 0, 0, location), 1},
		{"13 dias de atraso, intervalo 7", "2026-10-03", 7, time.Date(2026, 10, 16, 9, 0, 0, 0, location), 1},
		{"14 dias de atraso, intervalo 7", "2026-10-03", 7, time.Date(2026, 10, 17, 9, 0, 0, 0, location), 2},
		{"data inválida", "03/10/2026", 7, time.Date(2026, 10, 17, 9, 0, 0, 0, location), 0},
		{"intervalo inválido", "2026-10-03", 0, time.Date(2026, 10, 17, 9, 0, 0, 0, location), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := maintenanceReminderBucket(tc.expected, tc.interval, tc.today); got != tc.want {
				t.Fatalf("maintenanceReminderBucket = %d, want %d", got, tc.want)
			}
		})
	}
}
