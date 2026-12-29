// Package config is the byz profile file and the token file.
//
// A profile names one Byzantine install: its IAM, notifications and pay
// URLs together. ~/.byz/config.yaml holds the current profile and any
// profiles beyond the built-in dev and prod. ~/.byz/credentials.json holds
// one token per profile, mode 600.
//
// BYZ_HOME moves both files (tests use it). There is no default profile:
// with no --profile, no BYZ_PROFILE and no current profile, Select fails.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultLoginClient is the IAM client operators sign in through: the
// public client of the byz-admin console.
const DefaultLoginClient = "byz-admin"

// Profile is one install.
type Profile struct {
	Name          string `yaml:"-"`
	IAM           string `yaml:"iam"`
	Notifications string `yaml:"notifications"`
	Pay           string `yaml:"pay"`
	// LoginClient is the IAM clientId byz login sends. Default byz-admin.
	LoginClient string `yaml:"loginClient,omitempty"`
	// Issuer is the iss a token for this profile must carry. Default IAM.
	Issuer string `yaml:"issuer,omitempty"`
}

// Builtin are the two installs every byz knows. config.yaml may override
// a field of either, or add more profiles.
func Builtin() map[string]Profile {
	return map[string]Profile{
		"dev": {
			IAM:           "https://iam.dev.byzantineapp.dev",
			Notifications: "https://notifications.dev.byzantineapp.dev",
			Pay:           "https://api.dev.byzantineapp.dev/pay",
		},
		"prod": {
			IAM:           "https://iam.byzantineapp.dev",
			Notifications: "https://notifications.byzantineapp.dev",
			Pay:           "https://api.byzantineapp.dev/pay",
		},
	}
}

// File is ~/.byz/config.yaml.
type File struct {
	Current  string             `yaml:"current,omitempty"`
	Profiles map[string]Profile `yaml:"profiles,omitempty"`
}

// Dir is BYZ_HOME, else ~/.byz.
func Dir() (string, error) {
	if d := strings.TrimSpace(os.Getenv("BYZ_HOME")); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".byz"), nil
}

func path(name string) (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, name), nil
}

// Load reads config.yaml. A missing file is an empty one.
func Load() (*File, error) {
	p, err := path("config.yaml")
	if err != nil {
		return nil, err
	}
	f := &File{}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(data, f); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return f, nil
}

// Save writes config.yaml.
func (f *File) Save() error {
	p, err := path("config.yaml")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	out, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	return os.WriteFile(p, out, 0o600)
}

// All is the built-in profiles with config.yaml laid over them, with
// defaults filled in and every URL checked.
func (f *File) All() (map[string]Profile, error) {
	all := Builtin()
	for name, p := range f.Profiles {
		base := all[name]
		if p.IAM != "" {
			base.IAM = p.IAM
		}
		if p.Notifications != "" {
			base.Notifications = p.Notifications
		}
		if p.Pay != "" {
			base.Pay = p.Pay
		}
		if p.LoginClient != "" {
			base.LoginClient = p.LoginClient
		}
		if p.Issuer != "" {
			base.Issuer = p.Issuer
		}
		all[name] = base
	}
	for name, p := range all {
		p.Name = name
		p.IAM = trim(p.IAM)
		p.Notifications = trim(p.Notifications)
		p.Pay = trim(p.Pay)
		p.Issuer = trim(p.Issuer)
		if p.LoginClient == "" {
			p.LoginClient = DefaultLoginClient
		}
		if p.Issuer == "" {
			p.Issuer = p.IAM
		}
		if err := p.check(); err != nil {
			return nil, err
		}
		all[name] = p
	}
	return all, nil
}

// Names is the sorted profile names.
func (f *File) Names() ([]string, error) {
	all, err := f.All()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

func (p Profile) check() error {
	for field, v := range map[string]string{
		"iam": p.IAM, "notifications": p.Notifications, "pay": p.Pay, "issuer": p.Issuer,
	} {
		if v == "" {
			return fmt.Errorf("profile %s has no %s URL", p.Name, field)
		}
		if err := checkURL(p.Name, field, v); err != nil {
			return err
		}
	}
	iam, _ := url.Parse(p.IAM)
	iss, _ := url.Parse(p.Issuer)
	if !sameOrigin(iam, iss) {
		return fmt.Errorf("profile %s: issuer %q is not the IAM host %q; a token is only sent to the host that issued it", p.Name, p.Issuer, p.IAM)
	}
	return nil
}

// checkURL allows https everywhere. http is only for localhost and
// 127.0.0.1, which is how a local IAM and the test install are reached.
func checkURL(name, field, v string) error {
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || !allowedScheme(u) {
		return fmt.Errorf("profile %s: %s URL %q must be https (http only for localhost)", name, field, v)
	}
	return nil
}

func allowedScheme(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	default:
		return false
	}
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func trim(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }

// Source says where the selected profile came from.
type Source string

const (
	FromFlag    Source = "--profile"
	FromEnv     Source = "BYZ_PROFILE"
	FromCurrent Source = "current"
)

// ErrNoProfile is returned when nothing names a profile. There is no
// fallback to prod or to anything else.
var ErrNoProfile = errors.New("no profile selected: pass --profile dev|prod, set BYZ_PROFILE, or run byz profile use <name>")

// Select picks the profile: flag, then BYZ_PROFILE, then current.
func (f *File) Select(flag string) (Profile, Source, error) {
	name, src := strings.TrimSpace(flag), FromFlag
	if name == "" {
		name, src = strings.TrimSpace(os.Getenv("BYZ_PROFILE")), FromEnv
	}
	if name == "" {
		name, src = strings.TrimSpace(f.Current), FromCurrent
	}
	if name == "" {
		return Profile{}, "", ErrNoProfile
	}
	all, err := f.All()
	if err != nil {
		return Profile{}, "", err
	}
	p, ok := all[name]
	if !ok {
		names, _ := f.Names()
		return Profile{}, "", fmt.Errorf("no profile named %q (%s); known: %s", name, src, strings.Join(names, ", "))
	}
	return p, src, nil
}
