package supabase

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// calendarTokensTestServer simulates the Storage object config/tecnico.json:
// GET returns the stored JSON, POST with X-Upsert persists it and records the
// saved body for assertions.
func calendarTokensTestServer(t *testing.T, stored string, saved *map[string]json.RawMessage) *httptest.Server {
	t.Helper()
	current := stored
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != calendarFeedConfigPath {
			t.Errorf("unexpected Supabase path: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet {
			if current == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, current)
			return
		}
		if r.Method == http.MethodPost {
			if r.Header.Get("X-Upsert") != "true" {
				t.Errorf("storage update without X-Upsert: %#v", r.Header)
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if saved != nil {
				*saved = body
			}
			encoded, _ := json.Marshal(body)
			current = string(encoded)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
}

func calendarTokensFromSaved(t *testing.T, saved map[string]json.RawMessage) []CalendarFeedToken {
	t.Helper()
	var tokens []CalendarFeedToken
	if err := json.Unmarshal(saved[calendarFeedTokensKey], &tokens); err != nil {
		t.Fatalf("saved tokens are invalid: %v (%s)", err, saved[calendarFeedTokensKey])
	}
	return tokens
}

func TestRotateCalendarFeedTokenCreatesExpiringTokenAndRevokesPrevious(t *testing.T) {
	var saved map[string]json.RawMessage
	server := calendarTokensTestServer(t, `{"businessName":"Inovar","calendario_token":"legacy-global","calendario_tokens":[]}`, &saved)
	defer server.Close()
	client := testClient(t, server.URL, "public-anon", "service-secret")
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)

	first, err := client.RotateCalendarFeedToken(ctx, "user-a", "Ana", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Token) != 64 || first.Token == strings.Repeat("a", 64) {
		t.Fatalf("token is not a fresh 64-hex value: %q", first.Token)
	}
	if first.UserID != "user-a" || first.Revoked {
		t.Fatalf("created token has wrong owner/state: %+v", first)
	}
	if first.ExpiresAt != "2027-06-06T14:00:00Z" {
		t.Fatalf("expiry = %q, want 180 days after creation", first.ExpiresAt)
	}
	if _, exists := saved[calendarFeedLegacyTokenKey]; exists {
		t.Fatalf("legacy single token was not removed on save: %s", marshalSettingsTest(saved))
	}
	if _, ok := findValidCalendarFeedToken(calendarTokensFromSaved(t, saved), first.Token, now); !ok {
		t.Fatal("freshly rotated token does not validate")
	}

	second, err := client.RotateCalendarFeedToken(ctx, "user-a", "Ana", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if second.Token == first.Token {
		t.Fatal("rotation reused the previous token value")
	}
	tokens := calendarTokensFromSaved(t, saved)
	if _, ok := findValidCalendarFeedToken(tokens, first.Token, now.Add(time.Hour)); ok {
		t.Fatal("previous token still validates after rotation")
	}
	if _, ok := findValidCalendarFeedToken(tokens, second.Token, now.Add(time.Hour)); !ok {
		t.Fatal("new token does not validate after rotation")
	}
}

func TestCalendarFeedTokensDoNotCrossUsers(t *testing.T) {
	var saved map[string]json.RawMessage
	server := calendarTokensTestServer(t, `{"calendario_tokens":[]}`, &saved)
	defer server.Close()
	client := testClient(t, server.URL, "public-anon", "service-secret")
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)

	tokenA, err := client.RotateCalendarFeedToken(ctx, "user-a", "Ana", now)
	if err != nil {
		t.Fatal(err)
	}
	tokenB, err := client.RotateCalendarFeedToken(ctx, "user-b", "Beto", now)
	if err != nil {
		t.Fatal(err)
	}
	// Rotating user B must not revoke user A's token.
	if _, ok := findValidCalendarFeedToken(calendarTokensFromSaved(t, saved), tokenA.Token, now); !ok {
		t.Fatal("rotating another user revoked this user's token")
	}
	if _, ok := findValidCalendarFeedToken(calendarTokensFromSaved(t, saved), tokenB.Token, now); !ok {
		t.Fatal("second user token does not validate")
	}

	listedA, err := client.ListCalendarFeedTokens(ctx, "user-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(listedA) != 1 || listedA[0].ID != tokenA.ID {
		t.Fatalf("user A list = %+v", listedA)
	}
	listedB, err := client.ListCalendarFeedTokens(ctx, "user-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(listedB) != 1 || listedB[0].ID != tokenB.ID {
		t.Fatalf("user B list = %+v", listedB)
	}
}

func TestRevokeCalendarFeedToken(t *testing.T) {
	var saved map[string]json.RawMessage
	server := calendarTokensTestServer(t, `{"calendario_tokens":[]}`, &saved)
	defer server.Close()
	client := testClient(t, server.URL, "public-anon", "service-secret")
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)

	created, err := client.RotateCalendarFeedToken(ctx, "user-a", "Ana", now)
	if err != nil {
		t.Fatal(err)
	}
	// Another non-admin user cannot revoke it.
	if err := client.RevokeCalendarFeedToken(ctx, "user-b", created.ID, false); err != ErrCalendarFeedNotFound {
		t.Fatalf("foreign revoke error = %v", err)
	}
	if _, ok := findValidCalendarFeedToken(calendarTokensFromSaved(t, saved), created.Token, now); !ok {
		t.Fatal("foreign revoke invalidated the token")
	}
	// The owner revokes it: the token stops validating immediately.
	if err := client.RevokeCalendarFeedToken(ctx, "user-a", created.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := findValidCalendarFeedToken(calendarTokensFromSaved(t, saved), created.Token, now); ok {
		t.Fatal("revoked token still validates")
	}
	// Unknown ids are indistinguishable from foreign ones.
	if err := client.RevokeCalendarFeedToken(ctx, "user-a", "ct_missing", false); err != ErrCalendarFeedNotFound {
		t.Fatalf("unknown revoke error = %v", err)
	}
}

func TestFindValidCalendarFeedTokenRejectsExpiredAndMalformed(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	tokens := []CalendarFeedToken{
		{ID: "ct-ok", UserID: "user-a", Token: calendarFeedTokenA, ExpiresAt: "2027-06-06T14:00:00Z"},
		{ID: "ct-expired", UserID: "user-a", Token: calendarFeedTokenExpired, ExpiresAt: "2020-06-01T00:00:00Z"},
		{ID: "ct-bad-expiry", UserID: "user-a", Token: calendarFeedTokenB, ExpiresAt: "not-a-date"},
	}
	if _, ok := findValidCalendarFeedToken(tokens, calendarFeedTokenA, now); !ok {
		t.Fatal("active token was rejected")
	}
	if _, ok := findValidCalendarFeedToken(tokens, calendarFeedTokenExpired, now); ok {
		t.Fatal("expired token validated")
	}
	if _, ok := findValidCalendarFeedToken(tokens, calendarFeedTokenB, now); ok {
		t.Fatal("token with unparsable expiry validated")
	}
	if _, ok := findValidCalendarFeedToken(tokens, "", now); ok {
		t.Fatal("empty token validated")
	}
}

func marshalSettingsTest(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
