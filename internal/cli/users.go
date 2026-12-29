package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// ── tenant ───────────────────────────────────────────────────────────────────

var tenantCmd = &cobra.Command{Use: "tenant", Short: "IAM tenants of an org: the customers inside a product", Args: cobra.NoArgs, RunE: refuseUnknown}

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

// ── user ─────────────────────────────────────────────────────────────────────

var userCmd = &cobra.Command{
	Use:   "user",
	Short: "IAM users of an org",
	Long:  `byz can set a password for a user who already exists. It has no command that creates or deletes a user: the deployed IAM has no create-user route, and deletes are not an operator action.`,
	Args:  cobra.NoArgs,
	RunE:  refuseUnknown,
}

var (
	userOrg, userID, userPasswordFile string
	userPasswordStdin                 bool
)

var userPasswordCmd = &cobra.Command{
	Use:   "password",
	Short: "Set an existing user's password; it comes from a prompt, a file or stdin",
	Long: `Sets the password of a user who already exists. The user is that user's id.
The password is prompted for, or read from --password-file or stdin. It is
never a flag value and never printed.

  byz --profile dev user password --org swell --user 11111111-1111-1111-1111-111111111111
  byz --profile dev user password --org swell --user 11111111-1111-1111-1111-111111111111 --password-file ./pw`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		id := strings.TrimSpace(userID)
		if !uuidRe.MatchString(id) {
			return errors.New("--user must be the user's id")
		}
		var pw string
		var err error
		if userPasswordFile == "" && !userPasswordStdin {
			pw = promptSecret(cmd, "new password: ")
			if pw == "" {
				return errors.New("password is empty")
			}
		} else if pw, err = readSecret(cmd, "password", userPasswordFile, userPasswordStdin); err != nil {
			return err
		}
		if len(pw) < 8 {
			return errors.New("password must be at least 8 characters")
		}
		_, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, userOrg)
		if err != nil {
			return err
		}
		if err := iam.SetUserPassword(ctx, o.ID, id, pw); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "password set for user %s in org %s\n", id, o.Slug)
		return nil
	},
}

func init() {
	tenantListCmd.Flags().StringVar(&tenantOrg, "org", "", "org id or slug (required)")
	tenantCmd.AddCommand(tenantListCmd)

	userPasswordCmd.Flags().StringVar(&userOrg, "org", "", "org id or slug (required)")
	userPasswordCmd.Flags().StringVar(&userID, "user", "", "the user's id (required)")
	userPasswordCmd.Flags().StringVar(&userPasswordFile, "password-file", "", "file holding the new password")
	userPasswordCmd.Flags().BoolVar(&userPasswordStdin, "password-stdin", false, "read the new password from stdin")
	userCmd.AddCommand(userPasswordCmd)
	root.AddCommand(tenantCmd, userCmd)
}
