package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Credentials is ~/.byz/credentials.json: one token per profile name.
// A token is never looked up by host, so a dev token cannot be found for
// a prod request.
type Credentials struct {
	Profiles map[string]Credential `json:"profiles"`
}

// Credential is the operator token saved by byz login for one profile.
type Credential struct {
	AccessToken string    `json:"accessToken"`
	Email       string    `json:"email,omitempty"`
	ClientID    string    `json:"clientId,omitempty"`
	Issuer      string    `json:"issuer,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt"`
	SavedAt     time.Time `json:"savedAt"`
}

// LoadCredentials reads credentials.json. A missing file is empty.
func LoadCredentials() (*Credentials, error) {
	p, err := path("credentials.json")
	if err != nil {
		return nil, err
	}
	c := &Credentials{Profiles: map[string]Credential{}}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if c.Profiles == nil {
		c.Profiles = map[string]Credential{}
	}
	return c, nil
}

// Save writes credentials.json with mode 600 in a 700 directory.
func (c *Credentials) Save() error {
	p, err := path("credentials.json")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, out, 0o600); err != nil {
		return err
	}
	// WriteFile keeps the mode of a file that already exists.
	return os.Chmod(p, 0o600)
}
