package supabase

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Calendar feed subscriptions (P1-2).
//
// The feed used to accept a single global token (calendario_token) stored in
// config/tecnico.json, with no expiry and no rotation. Anyone holding that
// link could read the whole customer book. Subscriptions are now
// per-user tokens stored under calendario_tokens in the same file:
//
//	{
//	  "calendario_tokens": [
//	    {
//	      "id": "ct_<hex>",
//	      "user_id": "<supabase auth user id>",
//	      "rotulo": "Gabriel",
//	      "token": "<64 hex chars, crypto/rand 32 bytes>",
//	      "criado_em": "2026-12-08T14:00:00Z",
//	      "expira_em": "2027-06-06T14:00:00Z",
//	      "revogado": false,
//	      "revogado_em": "2026-12-09T10:00:00Z",
//	      "ultimo_uso_em": "2026-12-08T15:00:00Z"
//	    }
//	  ]
//	}
//
// Rules:
//   - One token per subscription (per team user). Revoking or rotating one
//     token never affects another user's token.
//   - Tokens expire CalendarFeedTokenValidityDays after creation. Expired,
//     revoked, or unknown tokens are rejected exactly like an invalid token.
//   - The legacy calendario_token string is deliberately NOT read here: links
//     built with the old single token stopped working when this shipped and
//     their owners must generate a new per-user link in Configurações. The
//     legacy key is deleted from the file the first time tokens are saved.
//   - Token values are never logged; only the token id and user id are logged
//     on feed access.
const (
	calendarFeedTokensKey         = "calendario_tokens"
	calendarFeedLegacyTokenKey    = "calendario_token"
	CalendarFeedTokenValidityDays = 180
)

// CalendarFeedToken is one per-user calendar-feed subscription.
type CalendarFeedToken struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	Label      string `json:"rotulo,omitempty"`
	Token      string `json:"token"`
	CreatedAt  string `json:"criado_em"`
	ExpiresAt  string `json:"expira_em"`
	Revoked    bool   `json:"revogado"`
	RevokedAt  string `json:"revogado_em,omitempty"`
	LastUsedAt string `json:"ultimo_uso_em,omitempty"`
}

// IsActive reports whether the token may still authenticate the feed at now:
// not revoked and not expired. A token with an unparsable expiry is treated
// as expired (fail closed).
func (t CalendarFeedToken) IsActive(now time.Time) bool {
	if t.Revoked || t.Token == "" {
		return false
	}
	expiresAt, err := time.Parse(time.RFC3339, t.ExpiresAt)
	if err != nil {
		return false
	}
	return now.Before(expiresAt)
}

// findValidCalendarFeedToken returns the token record matching the presented
// bearer value, only when that record is active at now. Comparison is
// constant-time per candidate and scans every candidate, so no information
// about which record matched (or failed) leaks through timing.
func findValidCalendarFeedToken(tokens []CalendarFeedToken, presented string, now time.Time) (CalendarFeedToken, bool) {
	if presented == "" {
		return CalendarFeedToken{}, false
	}
	var matched CalendarFeedToken
	found := false
	for _, candidate := range tokens {
		if len(presented) != len(candidate.Token) {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(presented), []byte(candidate.Token)) == 1 && candidate.IsActive(now) {
			matched = candidate
			found = true
		}
	}
	return matched, found
}

func newCalendarFeedToken(userID, label string, now time.Time) (CalendarFeedToken, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return CalendarFeedToken{}, fmt.Errorf("generate calendar feed token: %w", err)
	}
	var idBytes [8]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return CalendarFeedToken{}, fmt.Errorf("generate calendar feed token id: %w", err)
	}
	now = now.UTC().Truncate(time.Second)
	return CalendarFeedToken{
		ID:        "ct_" + hex.EncodeToString(idBytes[:]),
		UserID:    userID,
		Label:     strings.TrimSpace(label),
		Token:     hex.EncodeToString(secret[:]),
		CreatedAt: now.Format(time.RFC3339),
		ExpiresAt: now.Add(CalendarFeedTokenValidityDays * 24 * time.Hour).Format(time.RFC3339),
	}, nil
}

// ListCalendarFeedTokens returns the caller's own subscription tokens
// (active, expired, and revoked), newest first.
func (c *Client) ListCalendarFeedTokens(ctx context.Context, userID string) ([]CalendarFeedToken, error) {
	config, err := c.loadCalendarFeedConfig(ctx)
	if err != nil {
		return nil, err
	}
	tokens := calendarFeedTokensFromConfig(config)
	owned := make([]CalendarFeedToken, 0, len(tokens))
	for _, token := range tokens {
		if token.UserID == userID {
			owned = append(owned, token)
		}
	}
	for i, j := 0, len(owned)-1; i < j; i, j = i+1, j-1 {
		owned[i], owned[j] = owned[j], owned[i]
	}
	return owned, nil
}

// RotateCalendarFeedToken revokes every active token of the user and creates
// a fresh one. The previous link stops working immediately, which is the
// intended recovery when a link leaks. It also drops the legacy single
// global token from the stored config, if one is still there.
func (c *Client) RotateCalendarFeedToken(ctx context.Context, userID, label string, now time.Time) (CalendarFeedToken, error) {
	if strings.TrimSpace(userID) == "" {
		return CalendarFeedToken{}, errors.New("calendar feed rotation requires a user")
	}
	config, err := c.loadCalendarFeedConfig(ctx)
	if err != nil {
		return CalendarFeedToken{}, err
	}
	tokens := calendarFeedTokensFromConfig(config)
	revokedAt := now.UTC().Truncate(time.Second).Format(time.RFC3339)
	for i := range tokens {
		if tokens[i].UserID == userID && !tokens[i].Revoked {
			tokens[i].Revoked = true
			tokens[i].RevokedAt = revokedAt
		}
	}
	created, err := newCalendarFeedToken(userID, label, now)
	if err != nil {
		return CalendarFeedToken{}, err
	}
	tokens = append(tokens, created)
	if err := c.saveCalendarFeedTokens(ctx, config, tokens); err != nil {
		return CalendarFeedToken{}, err
	}
	return created, nil
}

// RevokeCalendarFeedToken revokes a single token by id. Admins may revoke any
// token (for example when a technician leaves); other users may only revoke
// their own. Revoking an already revoked or unknown token is a no-op error:
// callers get ErrCalendarFeedNotFound so they cannot probe other users'
// token ids.
func (c *Client) RevokeCalendarFeedToken(ctx context.Context, userID, tokenID string, isAdmin bool) error {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(tokenID) == "" {
		return ErrCalendarFeedNotFound
	}
	config, err := c.loadCalendarFeedConfig(ctx)
	if err != nil {
		return err
	}
	tokens := calendarFeedTokensFromConfig(config)
	found := false
	for i := range tokens {
		if tokens[i].ID != tokenID {
			continue
		}
		if !isAdmin && tokens[i].UserID != userID {
			return ErrCalendarFeedNotFound
		}
		if !tokens[i].Revoked {
			tokens[i].Revoked = true
			tokens[i].RevokedAt = time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
		}
		found = true
	}
	if !found {
		return ErrCalendarFeedNotFound
	}
	return c.saveCalendarFeedTokens(ctx, config, tokens)
}

func calendarFeedTokensFromConfig(config map[string]json.RawMessage) []CalendarFeedToken {
	raw, ok := config[calendarFeedTokensKey]
	if !ok {
		return nil
	}
	var tokens []CalendarFeedToken
	if json.Unmarshal(raw, &tokens) != nil {
		return nil
	}
	return tokens
}

// loadCalendarFeedConfig reads config/tecnico.json as a raw map. A missing
// file means "no subscriptions yet", not an error.
func (c *Client) loadCalendarFeedConfig(ctx context.Context) (map[string]json.RawMessage, error) {
	result, err := c.ServiceRequest(ctx, calendarFeedConfigPath, RequestOptions{Method: http.MethodGet})
	if err != nil {
		return nil, err
	}
	if result.StatusCode == http.StatusNotFound {
		return map[string]json.RawMessage{}, nil
	}
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("calendar feed config read failed with status %d", result.StatusCode)
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(result.Body, &config); err != nil || config == nil {
		return nil, errors.New("calendar feed config is invalid")
	}
	return config, nil
}

// saveCalendarFeedTokens persists the token list and drops the legacy single
// token key, so the old global link can never be reactivated by a later
// settings save.
func (c *Client) saveCalendarFeedTokens(ctx context.Context, config map[string]json.RawMessage, tokens []CalendarFeedToken) error {
	encoded, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	if config == nil {
		config = map[string]json.RawMessage{}
	}
	config[calendarFeedTokensKey] = encoded
	delete(config, calendarFeedLegacyTokenKey)
	result, err := c.ServiceRequest(ctx, calendarFeedConfigPath, RequestOptions{
		Method:  http.MethodPost,
		Headers: http.Header{"X-Upsert": []string{"true"}},
		Body:    config,
	})
	if err != nil {
		return err
	}
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		return errors.New("calendar feed config storage rejected the update")
	}
	return nil
}
