package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Syluxso/byz-cli/internal/api"
	"github.com/Syluxso/byz-cli/internal/config"
)

// iamAs is target plus operator: the profile, printed, and an IAM client
// carrying that profile's token.
func iamAs(cmd *cobra.Command) (config.Profile, *api.Client, error) {
	p, err := target(cmd)
	if err != nil {
		return p, nil, err
	}
	tok, err := operator(p)
	if err != nil {
		return p, nil, err
	}
	return p, api.New(p.IAM, tok), nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// resolveOrg takes an org id or slug and returns the org on this install.
func resolveOrg(ctx context.Context, iam *api.Client, ref string) (*api.Org, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("--org is required (org id or slug)")
	}
	orgs, err := iam.ListOrgs(ctx)
	if err != nil {
		return nil, err
	}
	for i, o := range orgs {
		if strings.EqualFold(o.ID, ref) || (!uuidRe.MatchString(ref) && o.Slug == ref) {
			return &orgs[i], nil
		}
	}
	return nil, fmt.Errorf("no org %q on this install", ref)
}

// ── org ──────────────────────────────────────────────────────────────────────

var orgCmd = &cobra.Command{Use: "org", Short: "IAM organizations: one per product", Args: cobra.NoArgs, RunE: refuseUnknown}

var orgListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the install's orgs",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		orgs, err := iam.ListOrgs(context.Background())
		if err != nil {
			return err
		}
		for _, o := range orgs {
			fmt.Fprintf(cmd.OutOrStdout(), "%s  %-24s %s%s\n", o.ID, o.Slug, o.Name, inactive(o.Active))
		}
		return nil
	},
}

var orgShowCmd = &cobra.Command{
	Use:   "show <id|slug>",
	Short: "Show one org",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		o, err := resolveOrg(context.Background(), iam, args[0])
		if err != nil {
			return err
		}
		printOrg(cmd, o)
		return nil
	},
}

var orgName, orgSlug string

var orgCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create an org",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(orgName) == "" {
			return errors.New("--name is required")
		}
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		o, err := iam.CreateOrg(context.Background(), strings.TrimSpace(orgName), strings.TrimSpace(orgSlug))
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "created org")
		printOrg(cmd, o)
		return nil
	},
}

func printOrg(cmd *cobra.Command, o *api.Org) {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "  id      %s\n  slug    %s\n  name    %s\n  active  %t\n", o.ID, o.Slug, o.Name, o.Active)
}

func inactive(active bool) string {
	if active {
		return ""
	}
	return "  (inactive)"
}

// ── client ───────────────────────────────────────────────────────────────────

var clientCmd = &cobra.Command{Use: "client", Short: "IAM clients of an org: public (browser) or confidential (API process)", Args: cobra.NoArgs, RunE: refuseUnknown}

var clientOrg string

var clientListCmd = &cobra.Command{
	Use:   "list",
	Short: "List an org's clients",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, clientOrg)
		if err != nil {
			return err
		}
		list, err := iam.ListClients(ctx, o.ID)
		if err != nil {
			return err
		}
		for _, c := range list {
			fmt.Fprintf(cmd.OutOrStdout(), "%-28s %-12s %s%s\n", c.ClientID, strings.ToLower(c.ClientType), c.Name, inactive(c.Active))
		}
		return nil
	},
}

var clientShowCmd = &cobra.Command{
	Use:   "show <client-id>",
	Short: "Show one client (never its secret: IAM gives that out once, at create)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, clientOrg)
		if err != nil {
			return err
		}
		c, err := findClient(ctx, iam, o.ID, args[0])
		if err != nil {
			return err
		}
		printClient(cmd, c)
		return nil
	},
}

var (
	clientID, clientName, clientType, clientTenant, clientBaseURL, clientSecretFile string
	clientForce                                                                     bool
)

var clientCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a client; a confidential client's secret goes only to --secret-file",
	Long: `Creates an IAM client in the org. IAM returns a confidential client's secret
once. byz writes it to --secret-file (mode 600, a new file) and never prints it.

  byz --profile dev client create --org swell --client-id swell-api --name "Swell API" --secret-file ./swell-api.secret
  byz --profile dev client create --org swell --client-id swell-app --name "Swell app" --type public --app-base-url https://app.swellswim.com`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		typ := strings.ToLower(strings.TrimSpace(clientType))
		switch {
		case strings.TrimSpace(clientID) == "" || strings.TrimSpace(clientName) == "":
			return errors.New("--client-id and --name are required")
		case typ != "confidential" && typ != "public":
			return errors.New("--type must be confidential or public")
		case typ == "confidential" && clientSecretFile == "":
			return errors.New("a confidential client needs --secret-file: IAM shows its secret once and byz does not print it")
		case typ == "public" && clientSecretFile != "":
			return errors.New("a public client has no secret; leave out --secret-file")
		}
		// Claim a file beside --secret-file before IAM mints the secret, so a
		// bad path cannot lose a secret that is never shown again. It is
		// renamed over --secret-file only once the secret is in it, so a
		// failed create leaves an existing file alone.
		var secret *os.File
		tmpPath := ""
		if typ == "confidential" {
			f, tmp, err := claimSecretFile(clientSecretFile, clientForce)
			if err != nil {
				return err
			}
			secret, tmpPath = f, tmp
		}
		cleanup := func() {
			if secret != nil {
				secret.Close()
				os.Remove(tmpPath)
			}
		}
		_, iam, err := iamAs(cmd)
		if err != nil {
			cleanup()
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, clientOrg)
		if err != nil {
			cleanup()
			return err
		}
		c, err := iam.CreateClient(ctx, o.ID, api.NewClient{
			ClientID:   strings.TrimSpace(clientID),
			Name:       strings.TrimSpace(clientName),
			Type:       typ,
			TenantID:   strings.TrimSpace(clientTenant),
			AppBaseURL: strings.TrimSpace(clientBaseURL),
		})
		if err != nil {
			cleanup()
			return err
		}
		wroteSecret := false
		if secret != nil {
			if c.ClientSecret == "" {
				cleanup()
				return errors.New("IAM created the client but returned no secret; nothing written")
			}
			if err := commitSecretFile(secret, tmpPath, clientSecretFile, c.ClientSecret, c.ClientID, "created"); err != nil {
				secret = nil
				return err
			}
			secret = nil
			wroteSecret = true
		}
		c.ClientSecret = ""
		fmt.Fprintf(cmd.OutOrStdout(), "created client in org %s\n", o.Slug)
		printClient(cmd, c)
		if wroteSecret {
			fmt.Fprintf(cmd.OutOrStdout(), "  secret      written to %s\n", clientSecretFile)
		}
		return nil
	},
}

var clientUpdateCmd = &cobra.Command{
	Use:   "update <client-id>",
	Short: "Change a client's app base URL (the only field IAM's update takes)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("app-base-url") {
			return errors.New("--app-base-url is required")
		}
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, clientOrg)
		if err != nil {
			return err
		}
		c, err := findClient(ctx, iam, o.ID, args[0])
		if err != nil {
			return err
		}
		c, err = iam.UpdateClient(ctx, o.ID, c.ID, strings.TrimSpace(clientBaseURL))
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "updated client")
		printClient(cmd, c)
		return nil
	},
}

var clientRotateCmd = &cobra.Command{
	Use:   "rotate-secret <client-id>",
	Short: "Rotate a confidential client's secret into a new --secret-file",
	Long: `Asks IAM to mint a new secret for a confidential client and writes it to
--secret-file (mode 600, a new file). The secret is never printed. The old
secret stops working once IAM answers.

  byz --profile dev client rotate-secret --org swell swell-api --secret-file ./swell-api.secret.new`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if clientSecretFile == "" {
			return errors.New("--secret-file is required: IAM shows the new secret once and byz does not print it")
		}
		secret, tmpPath, err := claimSecretFile(clientSecretFile, clientForce)
		if err != nil {
			return err
		}
		cleanup := func() {
			secret.Close()
			os.Remove(tmpPath)
		}
		_, iam, err := iamAs(cmd)
		if err != nil {
			cleanup()
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, clientOrg)
		if err != nil {
			cleanup()
			return err
		}
		c, err := findClient(ctx, iam, o.ID, args[0])
		if err != nil {
			cleanup()
			return err
		}
		c, err = iam.RotateClientSecret(ctx, o.ID, c.ID)
		if err != nil {
			cleanup()
			return err
		}
		if c.ClientSecret == "" {
			cleanup()
			return errors.New("IAM rotated the secret but returned none; nothing written")
		}
		if err := commitSecretFile(secret, tmpPath, clientSecretFile, c.ClientSecret, c.ClientID, "rotated"); err != nil {
			return err
		}
		c.ClientSecret = ""
		fmt.Fprintf(cmd.OutOrStdout(), "rotated secret for client %s in org %s\n", c.ClientID, o.Slug)
		printClient(cmd, c)
		fmt.Fprintf(cmd.OutOrStdout(), "  secret      written to %s\n", clientSecretFile)
		return nil
	},
}

// claimSecretFile reserves a new mode-600 file beside path. An existing
// path is left alone unless force is set. The caller writes the secret and
// then renames, so a failed API call never replaces a file that is already there.
func claimSecretFile(path string, force bool) (*os.File, string, error) {
	if _, err := os.Lstat(path); err == nil && !force {
		return nil, "", fmt.Errorf("%s exists; pick a new path or pass --force", path)
	}
	tmp := path + ".byz-tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("cannot claim a file for the secret: %w", err)
	}
	return f, tmp, nil
}

func commitSecretFile(f *os.File, tmp, path, secret, clientID, verb string) error {
	_, werr := f.WriteString(secret + "\n")
	cerr := f.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp)
		return fmt.Errorf("client %s %s, but writing the secret failed (%v %v); it is lost, rotate it", clientID, verb, werr, cerr)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("client %s %s; its secret is in %s because moving it to %s failed: %w", clientID, verb, tmp, path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("client %s %s; secret is in %s but chmod 600 failed: %w", clientID, verb, path, err)
	}
	return nil
}

func findClient(ctx context.Context, iam *api.Client, orgID, ref string) (*api.IAMClient, error) {
	list, err := iam.ListClients(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i, c := range list {
		if c.ClientID == ref || strings.EqualFold(c.ID, ref) {
			list[i].ClientSecret = ""
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("no client %q in this org", ref)
}

func printClient(cmd *cobra.Command, c *api.IAMClient) {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "  clientId    %s\n  id          %s\n  org         %s\n  name        %s\n  type        %s\n  grants      %s\n  tenant      %s\n  appBaseUrl  %s\n  active      %t\n",
		c.ClientID, c.ID, c.OrganizationID, c.Name, strings.ToLower(c.ClientType), orDash(c.GrantTypes), orDash(c.TenantID), orDash(c.AppBaseURL), c.Active)
}

func init() {
	orgCreateCmd.Flags().StringVar(&orgName, "name", "", "org name (required)")
	orgCreateCmd.Flags().StringVar(&orgSlug, "slug", "", "org slug (IAM derives one from the name when empty)")
	orgCmd.AddCommand(orgListCmd, orgShowCmd, orgCreateCmd)

	for _, c := range []*cobra.Command{clientListCmd, clientShowCmd, clientCreateCmd, clientUpdateCmd, clientRotateCmd} {
		c.Flags().StringVar(&clientOrg, "org", "", "org id or slug (required)")
	}
	clientCreateCmd.Flags().StringVar(&clientID, "client-id", "", "the clientId apps send (required)")
	clientCreateCmd.Flags().StringVar(&clientName, "name", "", "display name (required)")
	clientCreateCmd.Flags().StringVar(&clientType, "type", "confidential", "confidential or public")
	clientCreateCmd.Flags().StringVar(&clientTenant, "tenant", "", "pin the client to one tenant id")
	for _, c := range []*cobra.Command{clientCreateCmd, clientRotateCmd} {
		c.Flags().StringVar(&clientSecretFile, "secret-file", "", "new file to write the secret to, mode 600")
		c.Flags().BoolVar(&clientForce, "force", false, "overwrite --secret-file if it exists")
	}
	for _, c := range []*cobra.Command{clientCreateCmd, clientUpdateCmd} {
		c.Flags().StringVar(&clientBaseURL, "app-base-url", "", "the site password-reset links open")
	}
	clientCmd.AddCommand(clientListCmd, clientShowCmd, clientCreateCmd, clientUpdateCmd, clientRotateCmd)
	root.AddCommand(orgCmd, clientCmd)
}
