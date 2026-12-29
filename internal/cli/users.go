package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Syluxso/byz-cli/internal/api"
)

// ── tenant ───────────────────────────────────────────────────────────────────

var tenantCmd = &cobra.Command{Use: "tenant", Short: "IAM tenants of an org: the customers inside a product"}

var tenantOrg string

var tenantListCmd = &cobra.Command{
	Use:   "list",
	Short: "List an org's tenants",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, tenantOrg)
		if err != nil {
			return err
		}
		list, err := iam.ListTenants(ctx, o.ID)
		if err != nil {
			return err
		}
		for _, t := range list {
			fmt.Fprintf(cmd.OutOrStdout(), "%s  %-24s %s%s\n", t.ID, t.Slug, t.Name, inactive(t.Active))
		}
		return nil
	},
}

// resolveTenant takes a tenant id or slug and returns an active tenant of the org.
func resolveTenant(ctx context.Context, iam *api.Client, orgID, ref string) (*api.Tenant, error) {
	list, err := iam.ListTenants(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i, t := range list {
		if strings.EqualFold(t.ID, ref) || (!uuidRe.MatchString(ref) && t.Slug == ref) {
			if !t.Active {
				return nil, fmt.Errorf("tenant %q is inactive", ref)
			}
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("no tenant %q in this org", ref)
}

// ── user ─────────────────────────────────────────────────────────────────────

var userCmd = &cobra.Command{Use: "user", Short: "IAM users of an org"}

var (
	userOrg, userTenant, userEmail, userName, userPasswordFile string
	userPasswordStdin                                          bool
)

var userCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a user in an org, or in one of its tenants; the password comes from a prompt, a file or stdin",
	Long: `Creates an IAM user in the org, optionally placed in a tenant (id or slug).
The password is prompted for, or read from --password-file or stdin. It is
never a flag value and never printed.

  byz --profile dev user create --org swell --email ada@example.com --name "Ada"
  byz --profile dev user create --org swell --tenant smith-family --email ada@example.com --password-file ./pw`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		email := strings.TrimSpace(userEmail)
		if email == "" || !strings.Contains(email, "@") {
			return errors.New("--email is required")
		}
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		var pw string
		if userPasswordFile == "" && !userPasswordStdin {
			pw = promptSecret(cmd, "password for "+email+": ")
			if pw == "" {
				return errors.New("password is empty")
			}
		} else if pw, err = readSecret(cmd, "password", userPasswordFile, userPasswordStdin); err != nil {
			return err
		}
		if len(pw) < 8 {
			return errors.New("password must be at least 8 characters")
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, userOrg)
		if err != nil {
			return err
		}
		in := api.NewUser{Email: email, Password: pw, Name: strings.TrimSpace(userName)}
		tenantLabel := "-"
		if ref := strings.TrimSpace(userTenant); ref != "" {
			t, err := resolveTenant(ctx, iam, o.ID, ref)
			if err != nil {
				return err
			}
			in.TenantID = t.ID
			tenantLabel = t.Slug
		}
		u, err := iam.CreateUser(ctx, o.ID, in)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "created user in org %s\n", o.Slug)
		fmt.Fprintf(cmd.OutOrStdout(), "  id      %s\n  email   %s\n  name    %s\n  tenant  %s (%s)\n  active  %t\n",
			u.ID, u.Email, u.Name, orDash(u.TenantID), tenantLabel, u.Active)
		return nil
	},
}

func init() {
	tenantListCmd.Flags().StringVar(&tenantOrg, "org", "", "org id or slug (required)")
	tenantCmd.AddCommand(tenantListCmd)

	userCreateCmd.Flags().StringVar(&userOrg, "org", "", "org id or slug (required)")
	userCreateCmd.Flags().StringVar(&userTenant, "tenant", "", "tenant id or slug to place the user in")
	userCreateCmd.Flags().StringVar(&userEmail, "email", "", "the user's email (required)")
	userCreateCmd.Flags().StringVar(&userName, "name", "", "display name (IAM uses the email's local part when empty)")
	userCreateCmd.Flags().StringVar(&userPasswordFile, "password-file", "", "file holding the password")
	userCreateCmd.Flags().BoolVar(&userPasswordStdin, "password-stdin", false, "read the password from stdin")
	userCmd.AddCommand(userCreateCmd)
	root.AddCommand(tenantCmd, userCmd)
}
