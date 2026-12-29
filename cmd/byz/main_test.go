package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

// TestMain lets the test binary act as byz when BYZ_RUN_MAIN is set, so the
// exit code is the real one from main.
func TestMain(m *testing.M) {
	if os.Getenv("BYZ_RUN_MAIN") == "1" {
		os.Args = append([]string{"byz"}, strings.Fields(os.Getenv("BYZ_ARGS"))...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestNoProfileExitsOneWithNoHTTP(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()

	dir := t.TempDir()
	// A profile exists and points at the server, but nothing selects it.
	cfg := "profiles:\n  dev:\n    iam: " + srv.URL + "\n    notifications: " + srv.URL + "\n    pay: " + srv.URL + "\n"
	if err := os.WriteFile(dir+"/config.yaml", []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{"whoami", "org list", "client create --org x --client-id y --name z --secret-file s"} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "BYZ_RUN_MAIN=1", "BYZ_ARGS="+args, "BYZ_HOME="+dir, "BYZ_PROFILE=")
		out, err := cmd.CombinedOutput()
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 1 {
			t.Fatalf("byz %s: err %v, want exit 1\n%s", args, err, out)
		}
		if !strings.Contains(string(out), "no profile selected") {
			t.Fatalf("byz %s: %s", args, out)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d HTTP calls, want 0", n)
	}
}
