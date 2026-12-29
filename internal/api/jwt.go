package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Claims is the part of an IAM token byz reads. byz does not verify the
// signature: the service does that. byz reads iss and exp only to refuse
// sending a token to an install that did not issue it.
type Claims struct {
	Issuer         string `json:"iss"`
	Subject        string `json:"sub"`
	Expires        int64  `json:"exp"`
	OrganizationID string `json:"organization_id"`
	TenantID       string `json:"tenant_id"`
	ClientID       string `json:"client_id"`
	GrantType      string `json:"grant_type"`
	Email          string `json:"email"`
}

// ExpiresAt is exp as a time; zero when the token has none.
func (c Claims) ExpiresAt() time.Time {
	if c.Expires == 0 {
		return time.Time{}
	}
	return time.Unix(c.Expires, 0)
}

// Peek decodes a JWT payload without checking the signature.
func Peek(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("token is not a JWT")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return Claims{}, errors.New("token payload is not base64url")
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return Claims{}, errors.New("token payload is not JSON")
	}
	return c, nil
}
