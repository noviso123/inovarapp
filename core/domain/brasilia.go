package domain

import (
	"math"
	"time"
)

// SaoPauloLocation returns the America/Sao_Paulo zone used as the single
// source of truth for Brasília wall-clock time across the app: the server
// handlers, the persistent cron worker and the WASM client.
//
// When the IANA database is unavailable — the WASM client runs in the
// browser without zoneinfo, and this repo does not embed time/tzdata — it
// falls back to a fixed UTC-03:00 zone. Brazil has had no daylight saving
// time since 2019, so the fixed offset equals America/Sao_Paulo; the
// fallback keeps client and server on the same civil date instead of
// silently falling back to the device's local zone (which is what the
// previous per-call-site fallbacks did).
func SaoPauloLocation() *time.Location {
	location, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*60*60)
	}
	return location
}

// NowInBrasilia converts any instant to Brasília wall-clock time.
func NowInBrasilia(now time.Time) time.Time {
	return now.In(SaoPauloLocation())
}

// CivilTodayBrasilia returns midnight (00:00) in Brasília on the civil date
// containing now.
func CivilTodayBrasilia(now time.Time) time.Time {
	local := NowInBrasilia(now)
	year, month, day := local.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, local.Location())
}

// ReminderWindowStartHour and ReminderWindowEndHour bound the daily send
// window for reminders, in Brasília wall-clock hours: 09:00 inclusive to
// 20:00 exclusive.
const (
	ReminderWindowStartHour = 9
	ReminderWindowEndHour   = 20
)

// WithinReminderWindow reports whether now falls inside the 09h–20h
// Brasília send window.
func WithinReminderWindow(now time.Time) bool {
	hour := NowInBrasilia(now).Hour()
	return hour >= ReminderWindowStartHour && hour < ReminderWindowEndHour
}

// OneHourReminderWindowMinMinutes and OneHourReminderWindowMaxMinutes bound
// the "1 hora antes" window: a reminder fires when the appointment is 45
// to 75 minutes away.
const (
	OneHourReminderWindowMinMinutes = 45
	OneHourReminderWindowMaxMinutes = 75
)

// MinutesUntilAppointment returns the whole minutes from now until
// scheduled, rounded to the nearest minute (floor(minutes + 0.5), the
// rounding the cron handler has always used). Negative when scheduled is
// in the past.
func MinutesUntilAppointment(scheduled, now time.Time) int {
	return int(math.Floor(scheduled.Sub(now).Minutes() + 0.5))
}

// WithinOneHourReminderWindow reports whether a minutes-to-appointment
// value falls in the 45–75 minute "1 hora antes" window.
func WithinOneHourReminderWindow(minutes int) bool {
	return minutes >= OneHourReminderWindowMinMinutes && minutes <= OneHourReminderWindowMaxMinutes
}
