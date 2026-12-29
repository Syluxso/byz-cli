// Package cli wires the cobra commands. A command that talks to an install
// first calls target, which picks the profile and prints it before any HTTP
// call, then operator, which hands over that profile's own token only.
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Syluxso/byz-cli/internal/api"
	"github.com/Syluxso/byz-cli/internal/config"
)

// Version is set by the build (-ldflags "-X .../cli.Version=v0.1.0").
var Version = "0.1.0-dev"

var profileFlag string

var root = &cobra.Command{
	Use:   "byz",
	Short: "Operator commands for a Byzantine install: orgs, clients, email senders, pay keys",
	Long: `byz runs admin actions against one Byzantine install at a time.

The install is a profile (dev or prod, or one you add in ~/.byz/config.yaml).
It is chosen by --profile, then BYZ_PROFILE, then the current profile set by
byz profile use. With none of those, byz stops before making any call.

Every command that reaches an install prints the profile and its IAM host
on its first line.`,
	Version:       Version,
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		in = bufio.NewReader(cmd.InOrStdin())
	},
}

func init() {
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVarP(&profileFlag, "profile", "p", "", "install to act on: dev, prod, or a profile in ~/.byz/config.yaml (default: $BYZ_PROFILE, else the current profile)")
	root.SetVersionTemplate("byz {{.Version}}\n")
}

// Execute runs the root command and prints any error on stderr.
func Execute() error {
	if err := root.Execute(); err != nil {
		fmt.Fprintln(root.ErrOrStderr(), "error:", err)
		return err
	}
	return nil
}

// target selects the profile and prints the first line. Nothing has been
// sent anywhere when it returns an error.
func target(cmd *cobra.Command) (config.Profile, error) {
	f, err := config.Load()
	if err != nil {
		return config.Profile{}, err
	}
	p, src, err := f.Select(profileFlag)
	if err != nil {
		return config.Profile{}, err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "profile %s (%s)  iam %s\n", p.Name, src, p.IAM)
	return p, nil
}

// errNotLoggedIn names the profile so the fix is one copy-paste.
func errNotLoggedIn(p config.Profile) error {
	return fmt.Errorf("not logged in on profile %s; run: byz --profile %s login", p.Name, p.Name)
}

// operator returns the token byz login saved for this profile. It is only
// ever looked up by the profile's name. It is refused unless its iss is the
// profile's issuer, it has an expiry still in the future, and its client_id
// is the profile's login client (byz-admin). A refusal sends nothing.
// Pay's service token does not come through here: that client_id is the
// org's confidential client, and checkToken is the gate for it.
func operator(p config.Profile) (string, error) {
	creds, err := config.LoadCredentials()
	if err != nil {
		return "", err
	}
	cr, ok := creds.Profiles[p.Name]
	if !ok || cr.AccessToken == "" {
		return "", errNotLoggedIn(p)
	}
	if err := checkToken(p, cr.AccessToken); err != nil {
		return "", err
	}
	if err := checkOperatorClient(p, cr.AccessToken); err != nil {
		return "", err
	}
	return cr.AccessToken, nil
}

// checkToken is the issuer and expiry gate for any token byz will send,
// including a pay service token. A token with no exp is refused.
func checkToken(p config.Profile, token string) error {
	c, err := api.Peek(token)
	if err != nil {
		return fmt.Errorf("saved token for profile %s: %w; run: byz --profile %s login", p.Name, err, p.Name)
	}
	if c.Issuer != p.Issuer {
		return fmt.Errorf("token iss %q is not profile %s's issuer %q; refusing to send it", c.Issuer, p.Name, p.Issuer)
	}
	if c.Expires == 0 {
		return fmt.Errorf("token for profile %s has no exp; refusing to send it", p.Name)
	}
	if exp := c.ExpiresAt(); time.Now().After(exp) {
		return fmt.Errorf("token for profile %s expired at %s; run: byz --profile %s login", p.Name, exp.Local().Format(time.RFC3339), p.Name)
	}
	return nil
}

// checkOperatorClient is the allowlist for operator commands: the token
// must have been issued to the profile's login client.
func checkOperatorClient(p config.Profile, token string) error {
	c, err := api.Peek(token)
	if err != nil {
		return err
	}
	if c.ClientID != p.LoginClient {
		return fmt.Errorf("token client_id %q is not profile %s's login client %q; refusing to send it", c.ClientID, p.Name, p.LoginClient)
	}
	return nil
}

// in is shared by every prompt in one run so piped lines are not lost to
// the first prompt's read buffer.
var in = bufio.NewReader(os.Stdin)

func prompt(cmd *cobra.Command, label string) string {
	fmt.Fprint(cmd.ErrOrStderr(), label)
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

// promptSecret reads without echo when stdin is the terminal, and as a
// plain line when it is piped.
func promptSecret(cmd *cobra.Command, label string) string {
	if f, ok := cmd.InOrStdin().(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(cmd.ErrOrStderr(), label)
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(cmd.ErrOrStderr())
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	return prompt(cmd, label)
}

// readSecret takes a secret from a file, or from stdin when fromStdin is
// set. Exactly one must be given. Secrets never come from a flag value, so
// they stay out of shell history and process lists.
func readSecret(cmd *cobra.Command, what, file string, fromStdin bool) (string, error) {
	switch {
	case file != "" && fromStdin:
		return "", fmt.Errorf("give the %s by file or by stdin, not both", what)
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", what, err)
		}
		return nonEmpty(what, string(b))
	case fromStdin:
		b, err := io.ReadAll(in)
		if err != nil {
			return "", fmt.Errorf("read %s from stdin: %w", what, err)
		}
		return nonEmpty(what, string(b))
	}
	return "", fmt.Errorf("the %s is required, from a file or from stdin", what)
}

func nonEmpty(what, s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New(what + " is empty")
	}
	return s, nil
}

// refuseUnknown is the RunE for a command that only groups subcommands.
// Cobra otherwise prints help and exits 0 when the name is not a subcommand,
// which would make "byz org delete" look successful.
func refuseUnknown(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())
	}
	return cmd.Help()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
