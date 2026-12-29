package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Syluxso/byz-cli/internal/api"
	"github.com/Syluxso/byz-cli/internal/config"
)

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "The installs byz knows, and which one is current",
	Args:  cobra.NoArgs,
	RunE:  refuseUnknown,
}

var profileListCmd = &cobra.Command{
	Use:   "list",
	Short: "List profiles and their URLs; * marks the current one",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Load()
		if err != nil {
			return err
		}
		all, err := f.All()
		if err != nil {
			return err
		}
		names, _ := f.Names()
		out := cmd.OutOrStdout()
		for _, n := range names {
			p := all[n]
			mark := " "
			if n == f.Current {
				mark = "*"
			}
			fmt.Fprintf(out, "%s %-6s iam %s  notifications %s  pay %s\n", mark, n, p.IAM, p.Notifications, p.Pay)
		}
		if f.Current == "" {
			fmt.Fprintln(out, "no current profile: commands need --profile or BYZ_PROFILE until byz profile use <name>")
		}
		return nil
	},
}

var profileUseCmd = &cobra.Command{
	Use:   "use <name>",
	Short: "Make a profile current, for commands run with no --profile and no BYZ_PROFILE",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Load()
		if err != nil {
			return err
		}
		all, err := f.All()
		if err != nil {
			return err
		}
		p, ok := all[args[0]]
		if !ok {
			names, _ := f.Names()
			return fmt.Errorf("no profile named %q; known: %s", args[0], strings.Join(names, ", "))
		}
		f.Current = p.Name
		if err := f.Save(); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "profile %s (current)  iam %s\n", p.Name, p.IAM)
		return nil
	},
}

var (
	loginEmail    string
	passwordStdin bool
)

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: "Sign in to the profile's IAM as an operator and save the token for that profile only",
	Long: `Signs in with your operator email and password through the profile's login
client (byz-admin unless the profile says otherwise). The token is saved in
~/.byz/credentials.json under the profile's name, mode 600, and is only ever
sent to that profile's install.

  byz --profile dev login --email you@example.com      (password prompted)
  printf '%s\n' "$PW" | byz --profile dev login --email you@example.com --password-stdin`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := target(cmd)
		if err != nil {
			return err
		}
		email := strings.TrimSpace(loginEmail)
		if email == "" {
			email = prompt(cmd, "email: ")
		}
		var pw string
		if passwordStdin {
			pw = prompt(cmd, "")
		} else {
			pw = promptSecret(cmd, "password: ")
		}
		if email == "" || pw == "" {
			return errors.New("email and password required")
		}
		tok, err := api.Login(context.Background(), p.IAM, email, pw, p.LoginClient)
		if err != nil {
			return err
		}
		if err := checkToken(p, tok.AccessToken); err != nil {
			return fmt.Errorf("IAM answered, but not saving the token: %w", err)
		}
		if err := checkOperatorClient(p, tok.AccessToken); err != nil {
			return fmt.Errorf("IAM answered, but not saving the token: %w", err)
		}
		claims, _ := api.Peek(tok.AccessToken)
		exp := claims.ExpiresAt()
		if exp.IsZero() && tok.ExpiresIn > 0 {
			exp = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
		}
		creds, err := config.LoadCredentials()
		if err != nil {
			return err
		}
		creds.Profiles[p.Name] = config.Credential{
			AccessToken: tok.AccessToken,
			Email:       email,
			ClientID:    p.LoginClient,
			Issuer:      claims.Issuer,
			ExpiresAt:   exp,
			SavedAt:     time.Now().UTC(),
		}
		if err := creds.Save(); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "logged in as %s through client %s, token until %s\n", email, p.LoginClient, exp.Local().Format("2006-01-02 15:04"))
		return nil
	},
}

var logoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Forget the profile's saved token",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := target(cmd)
		if err != nil {
			return err
		}
		creds, err := config.LoadCredentials()
		if err != nil {
			return err
		}
		if _, ok := creds.Profiles[p.Name]; !ok {
			fmt.Fprintln(cmd.OutOrStdout(), "no token saved for this profile")
			return nil
		}
		delete(creds.Profiles, p.Name)
		if err := creds.Save(); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "token forgotten")
		return nil
	},
}

var whoamiCmd = &cobra.Command{
	Use:   "whoami",
	Short: "Print the profile, its three URLs, and whether its token is still good",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := target(cmd)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "  iam            %s\n", p.IAM)
		fmt.Fprintf(out, "  notifications  %s\n", p.Notifications)
		fmt.Fprintf(out, "  pay            %s\n", p.Pay)
		fmt.Fprintf(out, "  login client   %s\n", p.LoginClient)
		creds, err := config.LoadCredentials()
		if err != nil {
			return err
		}
		cr, ok := creds.Profiles[p.Name]
		if !ok || cr.AccessToken == "" {
			fmt.Fprintf(out, "token          none; run: byz --profile %s login\n", p.Name)
			return nil
		}
		if err := checkToken(p, cr.AccessToken); err != nil {
			fmt.Fprintf(out, "token          not usable: %v\n", err)
			return nil
		}
		if err := checkOperatorClient(p, cr.AccessToken); err != nil {
			fmt.Fprintf(out, "token          not usable: %v\n", err)
			return nil
		}
		c, _ := api.Peek(cr.AccessToken)
		who := orDash(cr.Email)
		if err := api.New(p.IAM, cr.AccessToken).Ping(context.Background()); err != nil {
			fmt.Fprintf(out, "token          %s, rejected by IAM: %v\n", who, err)
			return nil
		}
		fmt.Fprintf(out, "token          good: %s, org %s, until %s\n", who, orDash(c.OrganizationID), c.ExpiresAt().Local().Format("2006-01-02 15:04"))
		return nil
	},
}

func init() {
	loginCmd.Flags().StringVar(&loginEmail, "email", "", "operator email (prompted if empty)")
	loginCmd.Flags().BoolVar(&passwordStdin, "password-stdin", false, "read the password as one line from stdin")
	profileCmd.AddCommand(profileListCmd, profileUseCmd)
	root.AddCommand(profileCmd, loginCmd, logoutCmd, whoamiCmd)
}
