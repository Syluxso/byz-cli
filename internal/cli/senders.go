package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Syluxso/byz-cli/internal/api"
	"github.com/Syluxso/byz-cli/internal/config"
)

// ── email ────────────────────────────────────────────────────────────────────

var emailCmd = &cobra.Command{Use: "email", Short: "Email through byz-notifications", Args: cobra.NoArgs, RunE: refuseUnknown}
var senderCmd = &cobra.Command{Use: "sender", Short: "The provider and from-address an org's mail goes out with", Args: cobra.NoArgs, RunE: refuseUnknown}

var (
	senderOrg, senderProvider, senderFromEmail, senderFromName, senderBrand, senderKeyFile string
	senderKeyStdin                                                                         bool
)

var senderSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Set an org's email provider key and from-address; the key comes from a file or stdin",
	Long: `Saves the org's email sender in byz-notifications. The provider key is read
from --key-file or stdin, never from a flag, and is never printed: the
read-back shows only keyHint, fromEmail and fromName.

  byz --profile dev email sender set --org swell --provider mailersend \
      --from-email hello@swellswim.com --from-name "Swell" --key-file ./mailersend.key`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		provider := strings.ToLower(strings.TrimSpace(senderProvider))
		if provider != "mailersend" && provider != "sendgrid" {
			return errors.New("--provider must be mailersend or sendgrid")
		}
		if strings.TrimSpace(senderFromEmail) == "" {
			return errors.New("--from-email is required")
		}
		p, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		key, err := readSecret(cmd, "provider key", senderKeyFile, senderKeyStdin)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, senderOrg)
		if err != nil {
			return err
		}
		creds := map[string]string{
			"apiKey":    key,
			"fromEmail": strings.TrimSpace(senderFromEmail),
			"fromName":  strings.TrimSpace(senderFromName),
		}
		if cmd.Flags().Changed("brand-name") {
			creds["brandName"] = strings.TrimSpace(senderBrand)
		}
		// Same operator token, sent to the same profile's notifications.
		notify := api.New(p.Notifications, iam.Token)
		fmt.Fprintf(cmd.OutOrStdout(), "notifications %s\n", p.Notifications)
		cfg, err := notify.SetEmailSender(ctx, api.EmailSender{OrganizationID: o.ID, Provider: provider, Credentials: creds})
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "email sender set for org %s\n", o.Slug)
		printSender(cmd, cfg)
		return nil
	},
}

var senderShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show an org's email sender: keyHint, fromEmail and fromName only",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, senderOrg)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "notifications %s\n", p.Notifications)
		list, err := api.New(p.Notifications, iam.Token).ListEmailConfigs(ctx)
		if err != nil {
			return err
		}
		for i := range list {
			if strings.EqualFold(list[i].OrganizationID, o.ID) {
				printSender(cmd, &list[i])
				return nil
			}
		}
		return fmt.Errorf("org %s has no email sender", o.Slug)
	},
}

func printSender(cmd *cobra.Command, c *api.EmailConfig) {
	fmt.Fprintf(cmd.OutOrStdout(), "  keyHint    %s\n  fromEmail  %s\n  fromName   %s\n", orDash(c.KeyHint), orDash(c.FromEmail), orDash(c.FromName))
}

// ── pay ──────────────────────────────────────────────────────────────────────

var payCmd = &cobra.Command{Use: "pay", Short: "byz-pay provider settings for an org", Args: cobra.NoArgs, RunE: refuseUnknown}
var payConfigCmd = &cobra.Command{
	Use:   "config",
	Short: "An org's Stripe keys in byz-pay",
	Args:  cobra.NoArgs,
	RunE:  refuseUnknown,
	Long: `byz-pay takes provider keys only from a service token, and pins them to that
token's org. So these commands sign in as the org's confidential client
(--client-id and its --secret-file, as written by byz client create) through
the profile's IAM, then call the profile's pay URL. No operator token is
sent to pay.`,
}

var (
	payClientID, payClientSecretFile, payMode, payTenant, payKeyFile, payPublishable, payWebhookFile string
	payKeyStdin, payYes                                                                              bool
)

// payAs signs in as the org's confidential client on this profile.
func payAs(cmd *cobra.Command) (*api.Client, api.Claims, error) {
	p, err := target(cmd)
	if err != nil {
		return nil, api.Claims{}, err
	}
	return payWith(cmd, p)
}

// payWith mints the service token. The caller has already printed the profile.
// checkToken applies (iss and exp). The login-client allowlist does not:
// this token's client_id is the org's confidential client, not byz-admin.
func payWith(cmd *cobra.Command, p config.Profile) (*api.Client, api.Claims, error) {
	if strings.TrimSpace(payClientID) == "" || payClientSecretFile == "" {
		return nil, api.Claims{}, errors.New("--client-id and --secret-file name the org's confidential client")
	}
	b, err := os.ReadFile(payClientSecretFile)
	if err != nil {
		return nil, api.Claims{}, fmt.Errorf("read client secret: %w", err)
	}
	secret, err := nonEmpty("client secret", string(b))
	if err != nil {
		return nil, api.Claims{}, err
	}
	tok, err := api.ClientCredentials(context.Background(), p.IAM, strings.TrimSpace(payClientID), secret)
	if err != nil {
		return nil, api.Claims{}, err
	}
	if err := checkToken(p, tok.AccessToken); err != nil {
		return nil, api.Claims{}, err
	}
	c, _ := api.Peek(tok.AccessToken)
	fmt.Fprintf(cmd.OutOrStdout(), "pay %s  as client %s, org %s\n", p.Pay, payClientID, orDash(c.OrganizationID))
	return api.New(p.Pay, tok.AccessToken), c, nil
}

var payConfigSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Save Stripe test or live keys for the client's org; the secret key comes from a file or stdin",
	Long: `Saves the org's Stripe keys in byz-pay. The secret key is read from
--secret-key-file or stdin. byz-pay infers test or live from the key unless
--mode says, and refuses a key whose prefix does not match the mode.

  byz --profile dev pay config set --client-id swell-api --secret-file ./swell-api.secret \
      --secret-key-file ./stripe-test.key --publishable-key pk_test_...`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if payMode != "" && payMode != "test" && payMode != "live" {
			return errors.New("--mode must be test or live")
		}
		p, err := target(cmd)
		if err != nil {
			return err
		}
		key, err := readSecret(cmd, "Stripe secret key", payKeyFile, payKeyStdin)
		if err != nil {
			return err
		}
		if err := refuseLiveStripe(p.Name, payMode, key, payYes); err != nil {
			return err
		}
		pay, _, err := payWith(cmd, p)
		if err != nil {
			return err
		}
		in := api.PayConfigInput{Provider: "stripe", Mode: payMode, TenantID: strings.TrimSpace(payTenant), SecretKey: &key}
		if pk := strings.TrimSpace(payPublishable); pk != "" {
			in.PublishableKey = &pk
		}
		if payWebhookFile != "" {
			wh, err := readSecret(cmd, "webhook secret", payWebhookFile, false)
			if err != nil {
				return err
			}
			in.WebhookSecret = &wh
		}
		cfg, err := pay.PutPayConfig(context.Background(), in)
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "pay config saved")
		printPayConfig(cmd, cfg)
		return nil
	},
}

var payConfigListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the client's org's pay configs (key hints only)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		pay, _, err := payAs(cmd)
		if err != nil {
			return err
		}
		list, err := pay.ListPayConfigs(context.Background())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "no pay configs")
		}
		for i := range list {
			printPayConfig(cmd, &list[i])
		}
		return nil
	},
}

// refuseLiveStripe stops a live key before any pay call. The dev profile
// never takes one. Any other profile takes one only with --yes. A key is
// live when --mode is live or the secret starts with sk_live_ or rk_live_,
// including when --mode is left empty.
func refuseLiveStripe(profile, mode, key string, yes bool) error {
	live := mode == "live" || strings.HasPrefix(key, "sk_live_") || strings.HasPrefix(key, "rk_live_")
	if !live {
		return nil
	}
	if profile == "dev" {
		return errors.New("refusing a live Stripe key on the dev profile")
	}
	if !yes {
		return fmt.Errorf("saving a live Stripe key on profile %s needs --yes", profile)
	}
	return nil
}

func printPayConfig(cmd *cobra.Command, c *api.PayConfig) {
	fmt.Fprintf(cmd.OutOrStdout(), "  id             %s\n  mode           %s\n  tenant         %s\n  secretKeyHint  %s\n  publishable    %s\n  webhookSecret  %t\n  webhookPath    %s\n",
		c.ID, c.Mode, orDash(c.TenantID), orDash(c.SecretKeyHint), orDash(c.PublishableKey), c.HasWebhookSecret, orDash(c.WebhookPath))
}

func init() {
	for _, c := range []*cobra.Command{senderSetCmd, senderShowCmd} {
		c.Flags().StringVar(&senderOrg, "org", "", "org id or slug (required)")
	}
	senderSetCmd.Flags().StringVar(&senderProvider, "provider", "", "mailersend or sendgrid (required)")
	senderSetCmd.Flags().StringVar(&senderFromEmail, "from-email", "", "address mail is sent from (required)")
	senderSetCmd.Flags().StringVar(&senderFromName, "from-name", "", "name mail is sent from")
	senderSetCmd.Flags().StringVar(&senderBrand, "brand-name", "", "product name in platform emails (left as is when not given)")
	senderSetCmd.Flags().StringVar(&senderKeyFile, "key-file", "", "file holding the provider API key")
	senderSetCmd.Flags().BoolVar(&senderKeyStdin, "key-stdin", false, "read the provider API key from stdin")
	senderCmd.AddCommand(senderSetCmd, senderShowCmd)
	emailCmd.AddCommand(senderCmd)

	for _, c := range []*cobra.Command{payConfigSetCmd, payConfigListCmd} {
		c.Flags().StringVar(&payClientID, "client-id", "", "the org's confidential IAM client (required)")
		c.Flags().StringVar(&payClientSecretFile, "secret-file", "", "file holding that client's secret (required)")
	}
	payConfigSetCmd.Flags().StringVar(&payMode, "mode", "", "test or live (default: read from the key)")
	payConfigSetCmd.Flags().StringVar(&payTenant, "tenant", "", "tenant id, for a tenant's own Stripe account")
	payConfigSetCmd.Flags().StringVar(&payKeyFile, "secret-key-file", "", "file holding the Stripe secret key (sk_ or rk_)")
	payConfigSetCmd.Flags().BoolVar(&payKeyStdin, "secret-key-stdin", false, "read the Stripe secret key from stdin")
	payConfigSetCmd.Flags().StringVar(&payPublishable, "publishable-key", "", "Stripe publishable key (pk_), not a secret")
	payConfigSetCmd.Flags().StringVar(&payWebhookFile, "webhook-secret-file", "", "file holding the Stripe webhook signing secret (whsec_)")
	payConfigSetCmd.Flags().BoolVar(&payYes, "yes", false, "confirm saving a live Stripe key (refused on the dev profile)")
	payConfigCmd.AddCommand(payConfigSetCmd, payConfigListCmd)
	payCmd.AddCommand(payConfigCmd)
	root.AddCommand(emailCmd, payCmd)
}
