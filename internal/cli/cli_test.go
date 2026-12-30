package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Syluxso/byz-cli/internal/config"
)

// home is a BYZ_HOME with a config.yaml naming the profiles given.
func home(t *testing.T, current string, profiles map[string]*install) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BYZ_HOME", dir)
	t.Setenv("BYZ_PROFILE", "")
	f := &config.File{Current: current, Profiles: map[string]config.Profile{}}
	for name, in := range profiles {
		f.Profiles[name] = config.Profile{IAM: in.IAM(), Notifications: in.Notify(), Pay: in.Pay()}
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// run executes byz in-process. stdin may be "".
func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	resetFlags(root)
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// resetFlags clears flag values so one test does not answer the next.
func resetFlags(cmd *cobra.Command) {
	reset := func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	}
	cmd.Flags().VisitAll(reset)
	cmd.PersistentFlags().VisitAll(reset)
	for _, c := range cmd.Commands() {
		resetFlags(c)
	}
}

func mustRun(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, err := run(t, stdin, args...)
	if err != nil {
		t.Fatalf("byz %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func login(t *testing.T, profile string) {
	t.Helper()
	mustRun(t, "pw\n", "--profile", profile, "login", "--email", "op@example.com", "--password-stdin")
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// ── version ──────────────────────────────────────────────────────────────────

func TestVersion(t *testing.T) {
	out := mustRun(t, "", "--version")
	if strings.TrimSpace(out) != "byz "+Version {
		t.Fatalf("got %q", out)
	}
}

// ── profile selection ────────────────────────────────────────────────────────

func TestNoProfileStopsBeforeAnyHTTP(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	for _, args := range [][]string{
		{"whoami"},
		{"login", "--email", "op@example.com", "--password-stdin"},
		{"org", "list"},
		{"org", "create", "--name", "Swell"},
		{"client", "list", "--org", "swell"},
		{"email", "sender", "show", "--org", "swell"},
		{"notification", "--user", "11111111-1111-1111-1111-111111111111", "--org", "swell"},
		{"pay", "config", "list", "--client-id", "x", "--secret-file", "nope"},
	} {
		_, err := run(t, "pw\n", args...)
		if !errors.Is(err, config.ErrNoProfile) {
			t.Errorf("byz %s: err = %v, want ErrNoProfile", strings.Join(args, " "), err)
		}
	}
	if n := dev.hits(); n != 0 {
		t.Fatalf("%d HTTP calls with no profile, want 0", n)
	}
}

func TestProfileOrder(t *testing.T) {
	a, b, c := newInstall(t), newInstall(t), newInstall(t)
	home(t, "c", map[string]*install{"a": a, "b": b, "c": c})

	if got := firstLine(mustRun(t, "", "whoami")); !strings.HasPrefix(got, "profile c (current)  iam "+c.IAM()) {
		t.Errorf("current: %q", got)
	}
	t.Setenv("BYZ_PROFILE", "b")
	if got := firstLine(mustRun(t, "", "whoami")); !strings.HasPrefix(got, "profile b (BYZ_PROFILE)  iam "+b.IAM()) {
		t.Errorf("env: %q", got)
	}
	if got := firstLine(mustRun(t, "", "--profile", "a", "whoami")); !strings.HasPrefix(got, "profile a (--profile)  iam "+a.IAM()) {
		t.Errorf("flag: %q", got)
	}
	if _, err := run(t, "", "--profile", "nosuch", "whoami"); err == nil || !strings.Contains(err.Error(), "no profile named") {
		t.Errorf("unknown profile: %v", err)
	}
}

func TestProfileUseSetsCurrent(t *testing.T) {
	home(t, "", nil)
	mustRun(t, "", "profile", "use", "dev")
	out := mustRun(t, "", "whoami")
	if !strings.HasPrefix(firstLine(out), "profile dev (current)  iam https://iam.dev.byzantineapp.dev") {
		t.Fatalf("got %q", out)
	}
	if out := mustRun(t, "", "profile", "list"); !strings.Contains(out, "* dev") || !strings.Contains(out, "  prod") {
		t.Fatalf("list: %q", out)
	}
}

func TestBuiltinProfiles(t *testing.T) {
	home(t, "", nil)
	out := mustRun(t, "", "--profile", "prod", "whoami")
	for _, want := range []string{
		"profile prod (--profile)  iam https://iam.byzantineapp.dev",
		"notifications  https://notifications.byzantineapp.dev",
		"pay            https://api.byzantineapp.dev/pay",
		"token          none",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	out = mustRun(t, "", "--profile", "dev", "whoami")
	for _, want := range []string{
		"iam https://iam.dev.byzantineapp.dev",
		"notifications  https://notifications.dev.byzantineapp.dev",
		"pay            https://api.dev.byzantineapp.dev/pay",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

// ── whoami ───────────────────────────────────────────────────────────────────

func TestWhoamiPrintsProfileHostsAndToken(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	out := mustRun(t, "", "--profile", "dev", "whoami")
	for _, want := range []string{
		"profile dev (--profile)  iam " + dev.IAM(),
		"  iam            " + dev.IAM(),
		"  notifications  " + dev.Notify(),
		"  pay            " + dev.Pay(),
		"token          good: op@example.com",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

// ── tokens stay with their profile ───────────────────────────────────────────

func TestDevTokenIsNotSentToProd(t *testing.T) {
	dev, prod := newInstall(t), newInstall(t)
	home(t, "", map[string]*install{"dev": dev, "prod": prod})
	login(t, "dev")

	_, err := run(t, "", "--profile", "prod", "org", "list")
	if err == nil || !strings.Contains(err.Error(), "not logged in on profile prod") {
		t.Fatalf("err = %v", err)
	}
	if n := prod.hits(); n != 0 {
		t.Fatalf("prod got %d requests", n)
	}

	// Even a dev token filed under prod's name is refused: its iss is dev's IAM.
	creds, _ := config.LoadCredentials()
	creds.Profiles["prod"] = creds.Profiles["dev"]
	if err := creds.Save(); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "", "--profile", "prod", "org", "list")
	if err == nil || !strings.Contains(err.Error(), "refusing to send it") {
		t.Fatalf("err = %v", err)
	}
	if n := prod.hits(); n != 0 {
		t.Fatalf("prod got %d requests", n)
	}

	// And dev still works with its own token.
	mustRun(t, "", "--profile", "dev", "org", "list")
	for _, auth := range dev.seenAuth("/iam/api/v1/admin") {
		if auth == "" {
			t.Fatal("dev admin call without a token")
		}
	}
}

func TestLoginRefusesTokenFromAnotherIssuer(t *testing.T) {
	dev := newInstall(t)
	dev.issuer = "https://iam.byzantineapp.dev"
	home(t, "", map[string]*install{"dev": dev})
	_, err := run(t, "pw\n", "--profile", "dev", "login", "--email", "op@example.com", "--password-stdin")
	if err == nil || !strings.Contains(err.Error(), "not saving the token") {
		t.Fatalf("err = %v", err)
	}
	creds, _ := config.LoadCredentials()
	if _, ok := creds.Profiles["dev"]; ok {
		t.Fatal("token saved")
	}
}

func TestTokenWithoutExpIsNotSent(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	creds := &config.Credentials{Profiles: map[string]config.Credential{
		"dev": {AccessToken: mint(map[string]any{"iss": dev.IAM(), "client_id": "byz-admin"})},
	}}
	if err := creds.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "--profile", "dev", "org", "list"); err == nil || !strings.Contains(err.Error(), "no exp") {
		t.Fatalf("err = %v", err)
	}
	if dev.hits() != 0 {
		t.Fatal("token with no exp was sent")
	}
}

func TestTokenFromAnotherClientIsNotSent(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	creds := &config.Credentials{Profiles: map[string]config.Credential{
		"dev": {AccessToken: mint(map[string]any{
			"iss": dev.IAM(), "exp": 9_999_999_999, "client_id": "swell-app",
		})},
	}}
	if err := creds.Save(); err != nil {
		t.Fatal(err)
	}
	_, err := run(t, "", "--profile", "dev", "org", "list")
	if err == nil || !strings.Contains(err.Error(), "login client") {
		t.Fatalf("err = %v", err)
	}
	if dev.hits() != 0 {
		t.Fatal("token from another client was sent")
	}
}

func TestProfileRejectsPublicHTTPAndForeignIssuer(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})

	f, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := f.Profiles["dev"]
	p.IAM = "http://iam.example.test"
	f.Profiles["dev"] = p
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "--profile", "dev", "whoami"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("public http: %v", err)
	}
	if dev.hits() != 0 {
		t.Fatal("public http profile made an HTTP call")
	}

	p.IAM = dev.IAM()
	p.Issuer = "https://iam.byzantineapp.dev"
	f.Profiles["dev"] = p
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "--profile", "dev", "whoami"); err == nil || !strings.Contains(err.Error(), "issuer") {
		t.Fatalf("foreign issuer: %v", err)
	}
	if dev.hits() != 0 {
		t.Fatal("foreign issuer made an HTTP call")
	}
}

func TestExpiredTokenIsNotSent(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	creds := &config.Credentials{Profiles: map[string]config.Credential{
		"dev": {AccessToken: mint(map[string]any{"iss": dev.IAM(), "exp": 1000})},
	}}
	if err := creds.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "--profile", "dev", "org", "list"); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
	if dev.hits() != 0 {
		t.Fatal("expired token was sent")
	}
}

func TestCredentialsFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix file modes")
	}
	dev := newInstall(t)
	dir := home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	st, err := os.Stat(filepath.Join(dir, "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
}

// ── org and client ───────────────────────────────────────────────────────────

func TestOrgAndClientCreateSecretOnlyInFile(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")

	out := mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	if !strings.HasPrefix(firstLine(out), "profile dev") || !strings.Contains(out, "slug    swell") {
		t.Fatalf("org create:\n%s", out)
	}

	secretFile := filepath.Join(t.TempDir(), "swell-api.secret")
	out = mustRun(t, "", "--profile", "dev", "client", "create", "--org", "swell",
		"--client-id", "swell-api", "--name", "Swell API", "--secret-file", secretFile)
	if strings.Contains(out, "s3cr3t") {
		t.Fatalf("secret printed:\n%s", out)
	}
	if !strings.Contains(out, "clientId    swell-api") || !strings.Contains(out, "written to "+secretFile) {
		t.Fatalf("client create:\n%s", out)
	}
	b, err := os.ReadFile(secretFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != "s3cr3t-swell-api-do-not-print" {
		t.Fatalf("secret file %q", b)
	}
	if _, err := os.Stat(secretFile + ".byz-tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}

	out = mustRun(t, "", "--profile", "dev", "client", "show", "--org", "swell", "swell-api")
	if strings.Contains(out, "s3cr3t") || !strings.Contains(out, "type        confidential") {
		t.Fatalf("client show:\n%s", out)
	}
	if out := mustRun(t, "", "--profile", "dev", "client", "list", "--org", "swell"); !strings.Contains(out, "swell-api") {
		t.Fatalf("client list:\n%s", out)
	}
}

func TestClientCreateKeepsExistingSecretFile(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	before := dev.hits()

	secretFile := filepath.Join(t.TempDir(), "old.secret")
	os.WriteFile(secretFile, []byte("keep me\n"), 0o600)
	_, err := run(t, "", "--profile", "dev", "client", "create", "--org", "swell",
		"--client-id", "swell-api", "--name", "Swell API", "--secret-file", secretFile)
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("err = %v", err)
	}
	if dev.hits() != before {
		t.Fatal("IAM was called though the secret file exists")
	}

	// --force on a create that IAM refuses leaves the old file alone.
	_, err = run(t, "", "--profile", "dev", "client", "create", "--org", "nosuch",
		"--client-id", "x", "--name", "X", "--secret-file", secretFile, "--force")
	if err == nil {
		t.Fatal("want an error for an unknown org")
	}
	if b, _ := os.ReadFile(secretFile); string(b) != "keep me\n" {
		t.Fatalf("old secret file changed: %q", b)
	}
}

func TestClientCreateRules(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	before := dev.hits()
	if _, err := run(t, "", "--profile", "dev", "client", "create", "--org", "swell", "--client-id", "a", "--name", "A"); err == nil || !strings.Contains(err.Error(), "--secret-file") {
		t.Errorf("confidential without --secret-file: %v", err)
	}
	if _, err := run(t, "", "--profile", "dev", "client", "create", "--org", "swell", "--client-id", "a", "--name", "A", "--type", "public", "--secret-file", "x"); err == nil {
		t.Error("public with --secret-file accepted")
	}
	if _, err := run(t, "", "--profile", "dev", "client", "create", "--org", "swell", "--client-id", "a", "--name", "A", "--type", "other"); err == nil {
		t.Error("bad --type accepted")
	}
	if dev.hits() != before {
		t.Fatal("IAM called for a rejected create")
	}
}

func TestClientUpdateAppBaseURL(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	mustRun(t, "", "--profile", "dev", "client", "create", "--org", "swell", "--client-id", "swell-app", "--name", "Swell app", "--type", "public")
	// The fake has no PATCH route; prove the call is a PATCH to the row id.
	_, err := run(t, "", "--profile", "dev", "client", "update", "--org", "swell", "swell-app", "--app-base-url", "https://app.swellswim.com")
	if err == nil || !strings.Contains(err.Error(), "PATCH") || !strings.Contains(err.Error(), "/clients/c0000000-") {
		t.Fatalf("err = %v", err)
	}
}

// ── email ────────────────────────────────────────────────────────────────────

func TestEmailSenderKeyFromFileOrStdinNeverPrinted(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")

	keyFile := filepath.Join(t.TempDir(), "mailersend.key")
	os.WriteFile(keyFile, []byte("mlsn.FILEKEY1234\n"), 0o600)
	out := mustRun(t, "", "--profile", "dev", "email", "sender", "set", "--org", "swell", "--provider", "mailersend",
		"--from-email", "hello@swellswim.com", "--from-name", "Swell", "--key-file", keyFile)
	if strings.Contains(out, "FILEKEY") || !strings.Contains(out, "keyHint    ...1234") {
		t.Fatalf("set from file:\n%s", out)
	}

	out = mustRun(t, "mlsn.STDINKEY9876\n", "--profile", "dev", "email", "sender", "set", "--org", "swell", "--provider", "mailersend",
		"--from-email", "hello@swellswim.com", "--from-name", "Swell", "--key-stdin")
	if strings.Contains(out, "STDINKEY") || !strings.Contains(out, "keyHint    ...9876") {
		t.Fatalf("set from stdin:\n%s", out)
	}
	got := dev.emailIn[len(dev.emailIn)-1]["credentials"].(map[string]any)["apiKey"]
	if got != "mlsn.STDINKEY9876" {
		t.Fatalf("notifications got apiKey %v", got)
	}
	if _, has := dev.emailIn[0]["credentials"].(map[string]any)["brandName"]; has {
		t.Fatal("brandName sent though --brand-name was not given")
	}

	out = mustRun(t, "", "--profile", "dev", "email", "sender", "show", "--org", "swell")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{"keyHint    ...9876", "fromEmail  hello@swellswim.com", "fromName   Swell"}
	if len(lines) != 2+len(want) {
		t.Fatalf("show printed more than the three fields:\n%s", out)
	}
	for i, w := range want {
		if strings.TrimSpace(lines[2+i]) != w {
			t.Fatalf("line %d = %q, want %q", 2+i, lines[2+i], w)
		}
	}

	if _, err := run(t, "", "--profile", "dev", "email", "sender", "set", "--org", "swell", "--provider", "mailersend", "--from-email", "a@b.c"); err == nil {
		t.Fatal("set with no key accepted")
	}
}

// ── pay ──────────────────────────────────────────────────────────────────────

func TestPayConfigUsesTheOrgsServiceToken(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	dir := t.TempDir()
	secretFile := filepath.Join(dir, "swell-api.secret")
	mustRun(t, "", "--profile", "dev", "client", "create", "--org", "swell", "--client-id", "swell-api", "--name", "Swell API", "--secret-file", secretFile)

	keyFile := filepath.Join(dir, "stripe.key")
	os.WriteFile(keyFile, []byte("sk_test_abcdWXYZ\n"), 0o600)
	out := mustRun(t, "", "--profile", "dev", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile,
		"--secret-key-file", keyFile, "--publishable-key", "pk_test_123")
	if strings.Contains(out, "abcdWXYZ") || !strings.Contains(out, "secretKeyHint  ...WXYZ") {
		t.Fatalf("pay set:\n%s", out)
	}
	if !strings.Contains(out, "org 00000000-0000-0000-0000-000000000001") {
		t.Fatalf("pay set did not name the org:\n%s", out)
	}
	for _, auth := range dev.seenAuth("/pay/") {
		c, _ := peekForTest(strings.TrimPrefix(auth, "Bearer "))
		if c["grant_type"] != "client_credentials" || c["client_id"] != "swell-api" {
			t.Fatalf("pay got a non-service token: %v", c)
		}
	}
	if out := mustRun(t, "", "--profile", "dev", "pay", "config", "list", "--client-id", "swell-api", "--secret-file", secretFile); !strings.Contains(out, "mode           test") {
		t.Fatalf("pay list:\n%s", out)
	}

	bad := filepath.Join(dir, "bad.secret")
	os.WriteFile(bad, []byte("wrong\n"), 0o600)
	before := len(dev.seenAuth("/pay/"))
	if _, err := run(t, "", "--profile", "dev", "pay", "config", "list", "--client-id", "swell-api", "--secret-file", bad); err == nil {
		t.Fatal("wrong client secret accepted")
	}
	if len(dev.seenAuth("/pay/")) != before {
		t.Fatal("pay called after IAM refused the client")
	}
}

// ── user and rotate-secret ───────────────────────────────────────────────────

func TestUserCreateIsNotACommand(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	before := dev.hits()
	out, err := run(t, "", "--profile", "dev", "user", "create")
	if err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("err = %v\nout:\n%s", err, out)
	}
	if dev.hits() != before {
		t.Fatal("user create made an HTTP call")
	}
	if len(dev.usersIn) != 0 {
		t.Fatal("IAM create-user was called")
	}
	for _, args := range [][]string{
		{"--profile", "dev", "org", "delete"},
		{"--profile", "dev", "client", "delete", "swell-api"},
		{"--profile", "dev", "user", "delete"},
	} {
		_, err := run(t, "", args...)
		if err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Fatalf("byz %s: err = %v", strings.Join(args, " "), err)
		}
	}
	if dev.hits() != before {
		t.Fatal("a delete command made an HTTP call")
	}
}

func TestUserPasswordSet(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	id := "11111111-1111-1111-1111-111111111111"
	pwFile := filepath.Join(t.TempDir(), "pw")
	os.WriteFile(pwFile, []byte("correct-horse\n"), 0o600)
	before := len(dev.passwords)
	out := mustRun(t, "", "--profile", "dev", "user", "password", "--org", "swell", "--user", id, "--password-file", pwFile)
	if strings.Contains(out, "correct-horse") || !strings.Contains(out, "password set for user "+id) {
		t.Fatalf("password set:\n%s", out)
	}
	if len(dev.passwords) != before+1 || dev.passwords[before]["password"] != "correct-horse" {
		t.Fatalf("IAM got %v", dev.passwords)
	}
	// A short password and a non-id are refused before HTTP.
	hits := dev.hits()
	if _, err := run(t, "short\n", "--profile", "dev", "user", "password", "--org", "swell", "--user", id, "--password-stdin"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, err := run(t, "long-enough-pw\n", "--profile", "dev", "user", "password", "--org", "swell", "--user", "ada@example.com", "--password-stdin"); err == nil {
		t.Fatal("email accepted as a user id")
	}
	if dev.hits() != hits {
		t.Fatal("refused password set made an HTTP call")
	}
}

func TestRotateSecretWritesANewFile(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	dir := t.TempDir()
	oldFile := filepath.Join(dir, "swell-api.secret")
	mustRun(t, "", "--profile", "dev", "client", "create", "--org", "swell", "--client-id", "swell-api", "--name", "Swell API", "--secret-file", oldFile)

	before := dev.hits()
	_, err := run(t, "", "--profile", "dev", "client", "rotate-secret", "--org", "swell", "swell-api", "--secret-file", oldFile)
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("err = %v", err)
	}
	if dev.hits() != before {
		t.Fatal("rotate called IAM though the secret file exists")
	}
	if b, _ := os.ReadFile(oldFile); strings.TrimSpace(string(b)) != "s3cr3t-swell-api-do-not-print" {
		t.Fatalf("old file changed: %q", b)
	}

	newFile := filepath.Join(dir, "swell-api.secret.new")
	out := mustRun(t, "", "--profile", "dev", "client", "rotate-secret", "--org", "swell", "swell-api", "--secret-file", newFile)
	if strings.Contains(out, "s3cr3t") || !strings.Contains(out, "written to "+newFile) {
		t.Fatalf("rotate:\n%s", out)
	}
	b, err := os.ReadFile(newFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != "s3cr3t-rotated-swell-api" {
		t.Fatalf("new secret %q", b)
	}
	st, err := os.Stat(newFile)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
}

func TestLiveStripeKeyRules(t *testing.T) {
	dev, prod := newInstall(t), newInstall(t)
	home(t, "", map[string]*install{"dev": dev, "prod": prod})
	login(t, "prod")
	mustRun(t, "", "--profile", "prod", "org", "create", "--name", "Swell", "--slug", "swell")
	secretFile := filepath.Join(t.TempDir(), "swell-api.secret")
	mustRun(t, "", "--profile", "prod", "client", "create", "--org", "swell", "--client-id", "swell-api", "--name", "Swell API", "--secret-file", secretFile)

	live := filepath.Join(t.TempDir(), "live.key")
	os.WriteFile(live, []byte("sk_live_example\n"), 0o600)
	rk := filepath.Join(t.TempDir(), "rk.key")
	os.WriteFile(rk, []byte("rk_live_example\n"), 0o600)

	devBefore := dev.hits()
	_, err := run(t, "", "--profile", "dev", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile, "--secret-key-file", live)
	if err == nil || !strings.Contains(err.Error(), "dev profile") {
		t.Fatalf("dev sk_live: %v", err)
	}
	_, err = run(t, "", "--profile", "dev", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile, "--secret-key-file", rk, "--yes")
	if err == nil || !strings.Contains(err.Error(), "dev profile") {
		t.Fatalf("dev rk_live --yes: %v", err)
	}
	testKey := filepath.Join(t.TempDir(), "test.key")
	os.WriteFile(testKey, []byte("sk_test_example\n"), 0o600)
	_, err = run(t, "", "--profile", "dev", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile, "--secret-key-file", testKey, "--mode", "live")
	if err == nil || !strings.Contains(err.Error(), "dev profile") {
		t.Fatalf("dev --mode live: %v", err)
	}
	if dev.hits() != devBefore {
		t.Fatal("dev live key made an HTTP call")
	}

	prodPay := len(prod.seenAuth("/pay/"))
	_, err = run(t, "", "--profile", "prod", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile, "--secret-key-file", testKey, "--mode", "live")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("prod --mode live without --yes: %v", err)
	}
	if len(prod.seenAuth("/pay/")) != prodPay {
		t.Fatal("prod --mode live without --yes called pay")
	}
	_, err = run(t, "", "--profile", "prod", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile, "--secret-key-file", live)
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("prod live without --yes: %v", err)
	}
	if len(prod.seenAuth("/pay/")) != prodPay {
		t.Fatal("prod live without --yes called pay")
	}
	out := mustRun(t, "", "--profile", "prod", "pay", "config", "set", "--client-id", "swell-api", "--secret-file", secretFile, "--secret-key-file", live, "--yes")
	if strings.Contains(out, "sk_live_example") || !strings.Contains(out, "pay config saved") {
		t.Fatalf("prod live --yes:\n%s", out)
	}
}

func TestNotificationDefaultsToHelloWorld(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	user := "22222222-2222-2222-2222-222222222222"
	out := mustRun(t, "", "--profile", "dev", "notification", "--user-uuid", user, "--org", "swell")
	if !strings.Contains(out, "sent ") || !strings.Contains(out, "title    Hello") || !strings.Contains(out, "message  hello world") {
		t.Fatalf("default send:\n%s", out)
	}
	if len(dev.notes) != 1 {
		t.Fatalf("notes = %d", len(dev.notes))
	}
	got := dev.notes[0]
	if got["userId"] != user || got["title"] != "Hello" || got["message"] != "hello world" || got["data"] != nil {
		t.Fatalf("body = %#v", got)
	}
	if got["organizationId"] != "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("org = %v", got["organizationId"])
	}
}

func TestNotificationDataKeepsExtraFields(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	mustRun(t, "", "--profile", "dev", "org", "create", "--name", "Swell", "--slug", "swell")
	user := "22222222-2222-2222-2222-222222222222"
	raw := `{"title":"Lane 3","body":"<b>on deck</b>","html":true}`
	out := mustRun(t, "", "--profile", "dev", "notification", "--user", user, "--org", "swell", "--data", raw)
	if !strings.Contains(out, "title    Lane 3") || !strings.Contains(out, "message  <b>on deck</b>") {
		t.Fatalf("data send:\n%s", out)
	}
	data, _ := dev.notes[0]["data"].(map[string]any)
	if data["html"] != true {
		t.Fatalf("data = %#v", dev.notes[0]["data"])
	}
	if _, ok := data["title"]; ok {
		t.Fatal("title was copied into data")
	}
	if _, ok := data["body"]; ok {
		t.Fatal("body was copied into data")
	}
}

func TestNotificationRejectsBadInputBeforeHTTP(t *testing.T) {
	dev := newInstall(t)
	home(t, "", map[string]*install{"dev": dev})
	login(t, "dev")
	before := dev.hits()
	if _, err := run(t, "", "--profile", "dev", "notification", "--org", "swell"); err == nil {
		t.Fatal("missing user accepted")
	}
	if _, err := run(t, "", "--profile", "dev", "notification", "--user", "ada@example.com", "--org", "swell"); err == nil {
		t.Fatal("email accepted as a user id")
	}
	if _, err := run(t, "", "--profile", "dev", "notification", "--user", "22222222-2222-2222-2222-222222222222", "--org", "swell", "--data", "{title:hi}"); err == nil {
		t.Fatal("javascript object accepted")
	}
	if dev.hits() != before {
		t.Fatal("rejected notification called the install")
	}
}

func TestNoDestructiveCommands(t *testing.T) {
	banned := []string{"delete", "remove", "destroy", "drop", "deactivate", "purge", "wipe"}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		name := c.Name()
		for _, bad := range banned {
			if name == bad || strings.Contains(name, bad) {
				t.Errorf("destructive command %s", c.CommandPath())
			}
		}
		for _, ch := range c.Commands() {
			walk(ch)
		}
	}
	walk(root)
}

func TestNoDatabaseDriver(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	rootDir := filepath.Join(filepath.Dir(file), "..", "..")
	needles := []string{
		"database/" + "sql",
		"github.com/" + "jackc/pgx",
		"github.com/" + "lib/pq",
		"github.com/" + "go-sql-driver/mysql",
		"gorm.io/" + "gorm",
	}
	err := filepath.Walk(rootDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() && (info.Name() == ".git" || info.Name() == "vendor") {
			return filepath.SkipDir
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s := string(b)
		for _, n := range needles {
			if strings.Contains(s, n) {
				t.Errorf("%s contains %s", path, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
