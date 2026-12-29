package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// services is a services dir with byz-pay/byz-pay.env and iam/.env.
func services(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, file := range map[string]string{"byz-pay": "byz-pay.env", "iam": ".env"} {
		os.MkdirAll(filepath.Join(dir, name, "sub"), 0o755)
		os.WriteFile(filepath.Join(dir, name, file), []byte("# "+name+"\nPORT=8231\nDB_URL=postgres://x\n"), 0o600)
	}
	os.MkdirAll(filepath.Join(dir, "empty"), 0o755)
	t.Setenv("BYZ_SERVICES_DIR", dir)
	t.Setenv("BYZ_SERVICE", "")
	t.Setenv("BYZ_HOME", t.TempDir())
	t.Setenv("BYZ_PROFILE", "")
	return dir
}

func TestEnvGetSetAndPath(t *testing.T) {
	dir := services(t)
	payEnv := filepath.Join(dir, "byz-pay", "byz-pay.env")

	if got := mustRun(t, "", "env", "-s", "byz-pay", "path"); strings.TrimSpace(got) != payEnv {
		t.Fatalf("path = %q", got)
	}
	if got := mustRun(t, "", "env", "-s", "byz-pay", "PORT"); got != "8231\n" {
		t.Fatalf("get = %q", got)
	}
	if got := mustRun(t, "", "env", "-s", "byz-pay"); got != "PORT\nDB_URL\n" {
		t.Fatalf("list = %q", got)
	}

	out := mustRun(t, "8240\n", "env", "-s", "byz-pay", "PORT", "--stdin")
	if !strings.Contains(out, "PORT changed in "+payEnv) || !strings.Contains(out, "sudo supervisorctl restart byz-pay") {
		t.Fatalf("set:\n%s", out)
	}
	if got := mustRun(t, "", "env", "-s", "byz-pay", "PORT"); got != "8240\n" {
		t.Fatalf("after set = %q", got)
	}
	if out := mustRun(t, "8240\n", "env", "-s", "byz-pay", "PORT", "--stdin"); !strings.Contains(out, "already has that value") {
		t.Fatalf("same value:\n%s", out)
	}
	if out := mustRun(t, "a b\n", "env", "-s", "byz-pay", "NEW_KEY", "--stdin"); !strings.Contains(out, "NEW_KEY added") {
		t.Fatalf("add:\n%s", out)
	}
	if got := mustRun(t, "", "env", "-s", "byz-pay", "NEW_KEY"); got != "a b\n" {
		t.Fatalf("spaced value = %q", got)
	}
	// A value with = in it is the stdin line, not a KEY=VALUE argument.
	mustRun(t, "k1:abc==\n", "env", "-s", "byz-pay", "KEYS", "--stdin")
	if got := mustRun(t, "", "env", "-s", "byz-pay", "KEYS"); got != "k1:abc==\n" {
		t.Fatalf("= value = %q", got)
	}
	body, _ := os.ReadFile(payEnv)
	if !strings.HasPrefix(string(body), "# byz-pay\nPORT=8240\nDB_URL=postgres://x\n") {
		t.Fatalf("file:\n%s", body)
	}
	if _, err := os.Stat(payEnv + ".bak"); err != nil {
		t.Fatal("no backup")
	}
}

func TestEnvStdinKeepsTheSecretOffTheCommandLine(t *testing.T) {
	services(t)
	out := mustRun(t, "sk_test_secret\nignored second line\n", "env", "-s", "byz-pay", "STRIPE_KEY", "--stdin")
	if strings.Contains(out, "sk_test_secret") {
		t.Fatalf("set printed the value:\n%s", out)
	}
	if got := mustRun(t, "", "env", "-s", "byz-pay", "STRIPE_KEY"); got != "sk_test_secret\n" {
		t.Fatalf("got %q", got)
	}
	if _, err := run(t, "x\n", "env", "-s", "byz-pay", "A=b", "--stdin"); err == nil {
		t.Fatal("KEY=VALUE with --stdin accepted")
	}
}

func TestEnvFindsTheService(t *testing.T) {
	dir := services(t)

	// From the current folder, or a folder inside it.
	t.Chdir(filepath.Join(dir, "byz-pay", "sub"))
	if got := mustRun(t, "", "env", "PORT"); got != "8231\n" {
		t.Fatalf("cwd = %q", got)
	}
	// BYZ_SERVICE beats the folder; --service beats both.
	t.Setenv("BYZ_SERVICE", "iam")
	if got := mustRun(t, "", "env", "path"); strings.TrimSpace(got) != filepath.Join(dir, "iam", ".env") {
		t.Fatalf("env var = %q", got)
	}
	if got := mustRun(t, "", "env", "-s", "byz-pay", "path"); strings.TrimSpace(got) != filepath.Join(dir, "byz-pay", "byz-pay.env") {
		t.Fatalf("flag = %q", got)
	}
	// --file names the file outright.
	other := filepath.Join(t.TempDir(), "x.env")
	os.WriteFile(other, []byte("A=1\n"), 0o600)
	if got := mustRun(t, "", "env", "--file", other, "A"); got != "1\n" {
		t.Fatalf("file = %q", got)
	}
}

func TestEnvRefusals(t *testing.T) {
	dir := services(t)
	t.Chdir(t.TempDir())
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no service", []string{"env", "PORT"}, "which service?"},
		{"no env file", []string{"env", "-s", "empty", "PORT"}, "no env file for empty"},
		{"unknown key", []string{"env", "-s", "byz-pay", "NOPE"}, "NOPE is not set"},
		{"bad key", []string{"env", "-s", "byz-pay", "1BAD"}, "not a valid key"},
		{"path escape", []string{"env", "-s", "../etc", "PORT"}, "not a service name"},
		{"key equals value", []string{"env", "-s", "byz-pay", "PORT=1"}, "--stdin"},
	}
	for _, c := range cases {
		_, err := run(t, "", c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "empty", ".env")); err == nil {
		t.Fatal("byz created an env file")
	}
}

func TestEnvNeedsNoProfile(t *testing.T) {
	services(t)
	// No profile is selected and no network is used: env is local.
	if got := mustRun(t, "", "env", "-s", "byz-pay", "PORT"); got != "8231\n" {
		t.Fatalf("got %q", got)
	}
}
