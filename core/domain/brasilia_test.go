package domain

import (
	"testing"
	"time"
)

func TestSaoPauloLocationIsUTCMinusThree(t *testing.T) {
	location := SaoPauloLocation()
	if location == nil {
		t.Fatal("SaoPauloLocation returned nil")
	}
	// 2026-01-15 12:00 UTC must be 09:00 in Brasília, with or without
	// tzdata (no DST in Brazil since 2019).
	instant := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	local := instant.In(location)
	if local.Hour() != 9 || local.Minute() != 0 {
		t.Fatalf("12:00 UTC in Sao Paulo = %02d:%02d, want 09:00", local.Hour(), local.Minute())
	}
	if _, offset := local.Zone(); offset != -3*60*60 {
		t.Fatalf("Sao Paulo offset = %d seconds, want -10800", offset)
	}
}

func TestCivilTodayBrasiliaCrossesMidnightAt0300UTC(t *testing.T) {
	cases := []struct {
		name string
		now  time.Time
		want string
	}{
		{"01:30 UTC is still the previous day in Brasilia", time.Date(2026, 10, 4, 1, 30, 0, 0, time.UTC), "2026-10-03"},
		{"02:59 UTC is still the previous day in Brasilia", time.Date(2026, 10, 4, 2, 59, 59, 0, time.UTC), "2026-10-03"},
		{"03:00 UTC is midnight in Brasilia", time.Date(2026, 10, 4, 3, 0, 0, 0, time.UTC), "2026-10-04"},
		{"midday UTC is the same day in Brasilia", time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC), "2026-10-04"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CivilTodayBrasilia(tc.now)
			if got.Format("2006-01-02") != tc.want {
				t.Fatalf("civil today = %s, want %s", got.Format("2006-01-02"), tc.want)
			}
			if got.Hour() != 0 || got.Minute() != 0 || got.Second() != 0 {
				t.Fatalf("civil today is not midnight: %s", got.Format(time.RFC3339))
			}
			if _, offset := got.Zone(); offset != -3*60*60 {
				t.Fatalf("civil today offset = %d, want -10800", offset)
			}
		})
	}
}

func TestWithinReminderWindowEdges(t *testing.T) {
	cases := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"08:59 BRT is outside", time.Date(2026, 10, 4, 11, 59, 0, 0, time.UTC), false},
		{"09:00 BRT opens the window", time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC), true},
		{"midday BRT is inside", time.Date(2026, 10, 4, 15, 0, 0, 0, time.UTC), true},
		{"19:59 BRT is inside", time.Date(2026, 10, 4, 22, 59, 0, 0, time.UTC), true},
		{"20:00 BRT closes the window", time.Date(2026, 10, 4, 23, 0, 0, 0, time.UTC), false},
		{"02:00 BRT (overnight UTC next day) is outside", time.Date(2026, 10, 5, 5, 0, 0, 0, time.UTC), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := WithinReminderWindow(tc.now); got != tc.want {
				t.Fatalf("WithinReminderWindow(%s) = %v, want %v", tc.now.Format(time.RFC3339), got, tc.want)
			}
		})
	}
}

func TestMinutesUntilAppointmentRounding(t *testing.T) {
	location := SaoPauloLocation()
	now := time.Date(2026, 10, 4, 9, 0, 0, 0, location)
	cases := []struct {
		name      string
		scheduled time.Time
		want      int
	}{
		{"exactly 60 minutes away", now.Add(60 * time.Minute), 60},
		{"44m30s rounds up to 45", now.Add(44*time.Minute + 30*time.Second), 45},
		{"44m29s rounds down to 44", now.Add(44*time.Minute + 29*time.Second), 44},
		{"75m30s rounds up to 76", now.Add(75*time.Minute + 30*time.Second), 76},
		{"10 minutes in the past", now.Add(-10 * time.Minute), -10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MinutesUntilAppointment(tc.scheduled, now); got != tc.want {
				t.Fatalf("MinutesUntilAppointment = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestWithinOneHourReminderWindowEdges(t *testing.T) {
	cases := []struct {
		minutes int
		want    bool
	}{
		{-5, false},
		{0, false},
		{44, false},
		{45, true},
		{60, true},
		{75, true},
		{76, false},
		{120, false},
	}
	for _, tc := range cases {
		if got := WithinOneHourReminderWindow(tc.minutes); got != tc.want {
			t.Errorf("WithinOneHourReminderWindow(%d) = %v, want %v", tc.minutes, got, tc.want)
		}
	}
}
