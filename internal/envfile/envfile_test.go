package envfile

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "svc.env")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGetReadsTheUsualForms(t *testing.T) {
	p := write(t, `# a comment
PORT=8231
export BIND=127.0.0.1
NAME="Swell \"Swim\""
QUOTED='it'\''s'
TRAILING=abc # note
EMPTY=
DUP=first
DUP=second
not a line
`)
	f, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"PORT": "8231", "BIND": "127.0.0.1", "NAME": `Swell "Swim"`, "QUOTED": "it's",
		"TRAILING": "abc", "EMPTY": "", "DUP": "second",
	} {
		got, err := f.Get(k)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", k, got, err, want)
		}
	}
	if _, err := f.Get("MISSING"); err != ErrNotSet {
		t.Errorf("MISSING: %v", err)
	}
	if got := strings.Join(f.Keys(), ","); got != "PORT,BIND,NAME,QUOTED,TRAILING,EMPTY,DUP" {
		t.Errorf("keys %s", got)
	}
}

func TestSetKeepsOtherLinesAndBacksUp(t *testing.T) {
	orig := "# header\nPORT=8231\n\nDUP=a\nKEEP=yes\nDUP=b\n"
	p := write(t, orig)
	f, _ := Load(p)
	if ch, err := f.Set("PORT", "8240"); err != nil || !ch {
		t.Fatal(ch, err)
	}
	if ch, _ := f.Set("DUP", "c"); !ch {
		t.Fatal("DUP unchanged")
	}
	if ch, _ := f.Set("NEW", "v"); !ch {
		t.Fatal("NEW unchanged")
	}
	if ch, _ := f.Set("KEEP", "yes"); ch {
		t.Fatal("same value reported as a change")
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	want := "# header\nPORT=8240\n\nKEEP=yes\nDUP=c\nNEW=v\n"
	if string(got) != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
	bak, _ := os.ReadFile(p + ".bak")
	if string(bak) != orig {
		t.Fatalf("backup:\n%s", bak)
	}
	if runtime.GOOS != "windows" {
		for _, path := range []string{p, p + ".bak"} {
			st, _ := os.Stat(path)
			if st.Mode().Perm() != 0o600 {
				t.Errorf("%s mode %v", path, st.Mode().Perm())
			}
		}
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".svc.env.byz-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestSetRefusesBadInput(t *testing.T) {
	f, _ := Load(write(t, "A=1\n"))
	for _, k := range []string{"1A", "A-B", "", "A B"} {
		if _, err := f.Set(k, "x"); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
	if _, err := f.Set("A", "two\nlines"); err == nil {
		t.Error("newline accepted")
	}
}

func TestLoadNeedsTheFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.env")); err == nil {
		t.Fatal("missing file loaded")
	}
}

// TestBashReadsBackWhatSetWrote sources the file the way start.sh does.
func TestBashReadsBackWhatSetWrote(t *testing.T) {
	bash := findBash()
	if bash == "" {
		t.Skip("no usable bash")
	}
	values := map[string]string{
		"PLAIN":  "postgres://pay:pw@127.0.0.1:5432/pay",
		"SPACES": "hello world",
		"QUOTE":  `it's "quoted"`,
		"META":   "$HOME `id` $(id) \\ ; & | > < * ? ! #",
		"EQUALS": "k1:abc==",
		"EMPTY":  "",
	}
	p := write(t, "")
	f, _ := Load(p)
	for k, v := range values {
		if _, err := f.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f2, _ := Load(p)
	for k, v := range values {
		got, err := f2.Get(k)
		if err != nil || got != v {
			t.Errorf("Get %s = %q, %v; want %q", k, got, err, v)
		}
		// The file goes in on stdin, so the bash found (Git Bash, WSL, Linux)
		// does not need to resolve this test's path.
		script := `set -e; tmp=$(mktemp); cat >"$tmp"; set -a; . "$tmp"; set +a; rm -f "$tmp"; printf '%s' "${` + k + `-UNSET}"`
		body, _ := os.ReadFile(p)
		cmd := exec.Command(bash, "-c", script)
		cmd.Stdin = strings.NewReader(string(body))
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("bash (%s) for %s: %v: %s", bash, k, err, stderr.String())
		}
		if string(out) != v {
			t.Errorf("bash %s = %q; want %q", k, out, v)
		}
	}
}

// findBash is a bash that runs scripts reliably. On Windows that is Git
// Bash: the WSL launcher (System32 or WindowsApps bash.exe) mangles some
// command lines, so it is not used.
func findBash() string {
	if runtime.GOOS != "windows" {
		p, _ := exec.LookPath("bash")
		return p
	}
	for _, p := range []string{`C:\Program Files\Git\bin\bash.exe`, `C:\Program Files\Git\usr\bin\bash.exe`} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
