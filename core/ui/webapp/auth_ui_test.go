package webapp

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/adapter/supabase"
)

func TestSignupFormRequiresWhatsAppAndMatchesLegacyPostalLookupUI(t *testing.T) {
	page := &serviceCatalogPage{authMode: "signup", signupPostalLoading: true}
	markup := app.HTMLString(page.authModal())
	for _, want := range []string{`type="tel"`, `required`, `inputmode="numeric"`, `class="auth-cep-spinner"`, `aria-label="Buscando CEP"`} {
		if !strings.Contains(markup, want) {
			t.Errorf("signup form missing %q: %s", want, markup)
		}
	}
	page.signupPostalLoading = false
	markup = app.HTMLString(page.authModal())
	if strings.Contains(markup, `class="auth-cep-spinner"`) {
		t.Fatalf("CEP spinner rendered while idle: %s", markup)
	}
}

func TestAuthRedirectErrorReadsQueryAndFragment(t *testing.T) {
	for _, raw := range []struct {
		url  string
		want string
	}{
		{"https://inovar.example/?error=access_denied&error_description=Login+cancelado", "Login cancelado"},
		{"https://inovar.example/#error=access_denied&error_description=Permiss%C3%A3o+negada", "Permissão negada"},
		{"https://inovar.example/?error=access_denied", "access_denied"},
	} {
		parsed, err := url.Parse(raw.url)
		if err != nil {
			t.Fatal(err)
		}
		if got := authRedirectError(parsed); got != raw.want {
			t.Errorf("authRedirectError(%q) = %q, want %q", raw.url, got, raw.want)
		}
	}
	if got := authRedirectError(nil); got != "" {
		t.Fatalf("nil URL error = %q", got)
	}
}

func TestStripCredentialQueryRemovesLoginDetailsAndPreservesOAuthState(t *testing.T) {
	pageURL, err := url.Parse("https://inovar.example/?email=user%40example.com&password=secret&googleCalendar=1&recovery=1")
	if err != nil {
		t.Fatal(err)
	}
	if !stripCredentialQuery(pageURL) {
		t.Fatal("stripCredentialQuery did not report removed credentials")
	}
	query := pageURL.Query()
	for _, key := range []string{"email", "password", "senha"} {
		if query.Has(key) {
			t.Errorf("credential query parameter %q remains", key)
		}
	}
	if query.Get("googleCalendar") != "1" || query.Get("recovery") != "1" {
		t.Fatalf("non-credential OAuth state was not preserved: %v", query)
	}
	if stripCredentialQuery(pageURL) {
		t.Fatal("second sanitization unexpectedly changed the URL")
	}
}

func TestMetadataTemporaryPasswordExpired(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	userWithExpiry := func(value string) *supabase.AuthUser {
		metadata := map[string]json.RawMessage{}
		if value != "" {
			metadata["temporary_password_expires_at"], _ = json.Marshal(value)
		}
		return &supabase.AuthUser{UserMetadata: metadata}
	}
	cases := []struct {
		name string
		user *supabase.AuthUser
		want bool
	}{
		{"nil user", nil, false},
		{"no metadata", &supabase.AuthUser{}, false},
		{"no expiry recorded", userWithExpiry(""), false},
		{"expiry in the future", userWithExpiry(now.Add(24 * time.Hour).Format(time.RFC3339)), false},
		{"expiry in the past", userWithExpiry(now.Add(-time.Hour).Format(time.RFC3339)), true},
		{"invalid expiry value", userWithExpiry("not-a-date"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := metadataTemporaryPasswordExpired(tc.user, now); got != tc.want {
				t.Errorf("metadataTemporaryPasswordExpired = %v, want %v", got, tc.want)
			}
		})
	}
}
