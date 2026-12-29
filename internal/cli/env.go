package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Syluxso/byz-cli/internal/envfile"
)

// DefaultServicesDir is where each service lives on a Byzantine host:
// /opt/services/<name>/ with start.sh and its env file.
const DefaultServicesDir = "/opt/services"

var (
	envService string
	envDir     string
	envFile    string
	envStdin   bool
)

var envCmd = &cobra.Command{
	Use:   "env [KEY | path]",
	Short: "Read or set a service's env file on this host",
	Long: `Reads or sets one key in a service's env file, on the host the service runs on.
No profile and no network: byz edits the file in place.

  byz env                    list the keys the file sets (names only)
  byz env KEY                print KEY's value
  byz env KEY --stdin        set KEY to stdin's first line
  byz env path               print the env file's full path

The value is never KEY=VALUE on the command line: that would put it in
shell history. A set reads the first line of stdin.

The file is --file, else the service's file under --dir (default /opt/services,
or $BYZ_SERVICES_DIR): <dir>/<service>/<service>.env, then <dir>/<service>/.env.
The service is --service, else $BYZ_SERVICE, else the folder you are in when it
is under <dir>. So in /opt/services/byz-pay, "byz env PORT" reads byz-pay's file.

A set keeps every other line, writes the old file to <file>.bak, and keeps the
file's mode and owner. The service reads its env only at start: restart it to
pick up a change (sudo supervisorctl restart <service>).`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path, svc, err := envPath()
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if len(args) == 1 && args[0] == "path" {
			if envStdin {
				return errors.New("--stdin sets a key; it does not go with path")
			}
			fmt.Fprintln(out, path)
			return nil
		}
		f, err := envfile.Load(path)
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				return fmt.Errorf("%s: permission denied; env files are root-only, run with sudo", path)
			}
			return err
		}

		if len(args) == 0 {
			if envStdin {
				return errors.New("--stdin needs a KEY to set")
			}
			for _, k := range f.Keys() {
				fmt.Fprintln(out, k)
			}
			return nil
		}

		if strings.Contains(args[0], "=") {
			return errors.New("pass the value with --stdin; KEY=VALUE would put it in shell history")
		}
		key := strings.TrimSpace(args[0])
		if !envfile.ValidKey(key) {
			return fmt.Errorf("%q is not a valid key (letters, digits and _, not starting with a digit)", key)
		}
		var value string
		isSet := false
		if envStdin {
			b, err := io.ReadAll(in)
			if err != nil {
				return err
			}
			value, _, _ = strings.Cut(string(b), "\n")
			value = strings.TrimRight(value, "\r")
			isSet = true
		}

		if !isSet {
			v, err := f.Get(key)
			if errors.Is(err, envfile.ErrNotSet) {
				return fmt.Errorf("%s is not set in %s", key, path)
			}
			if err != nil {
				return err
			}
			fmt.Fprintln(out, v)
			return nil
		}

		existed := true
		if _, getErr := f.Get(key); errors.Is(getErr, envfile.ErrNotSet) {
			existed = false
		} else if getErr != nil {
			return getErr
		}
		changed, err := f.Set(key, value)
		if err != nil {
			return err
		}
		if !changed {
			fmt.Fprintf(out, "%s already has that value in %s\n", key, path)
			return nil
		}
		if err := f.Save(); err != nil {
			if errors.Is(err, os.ErrPermission) {
				return fmt.Errorf("%s: permission denied; env files are root-only, run with sudo", path)
			}
			return err
		}
		verb := "added"
		if existed {
			verb = "changed"
		}
		fmt.Fprintf(out, "%s %s in %s (old file: %s.bak)\n", key, verb, path, path)
		if svc != "" {
			fmt.Fprintf(out, "restart to apply: sudo supervisorctl restart %s\n", svc)
		} else {
			fmt.Fprintln(out, "restart the service to apply")
		}
		return nil
	},
}

// envPath picks the env file and, when it knows it, the service name.
func envPath() (path, service string, err error) {
	if envFile != "" {
		abs, err := filepath.Abs(envFile)
		if err != nil {
			return "", "", err
		}
		if _, err := os.Stat(abs); err != nil {
			return "", "", err
		}
		return abs, envService, nil
	}
	dir := envDir
	if dir == "" {
		dir = os.Getenv("BYZ_SERVICES_DIR")
	}
	if dir == "" {
		dir = DefaultServicesDir
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}

	svc := strings.TrimSpace(envService)
	if svc == "" {
		svc = strings.TrimSpace(os.Getenv("BYZ_SERVICE"))
	}
	if svc == "" {
		svc = serviceFromCwd(dir)
	}
	if svc == "" {
		return "", "", fmt.Errorf("which service? pass --service <name>, set BYZ_SERVICE, or run from inside %s/<name>", dir)
	}
	if strings.ContainsAny(svc, `/\`) || svc == "." || svc == ".." {
		return "", "", fmt.Errorf("%q is not a service name", svc)
	}
	tried := []string{
		filepath.Join(dir, svc, svc+".env"),
		filepath.Join(dir, svc, ".env"),
	}
	for _, p := range tried {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p, svc, nil
		} else if errors.Is(err, os.ErrPermission) {
			return "", "", fmt.Errorf("%s: permission denied; env files are root-only, run with sudo", p)
		}
	}
	return "", "", fmt.Errorf("no env file for %s: tried %s", svc, strings.Join(tried, ", "))
}

// serviceFromCwd is <name> when the working directory is <dir>/<name> or
// inside it.
func serviceFromCwd(dir string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	rel, err := filepath.Rel(dir, cwd)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	return first
}

func init() {
	envCmd.Flags().StringVarP(&envService, "service", "s", "", "service name, the folder under --dir (default: $BYZ_SERVICE, else the current folder)")
	envCmd.Flags().StringVar(&envDir, "dir", "", "services directory (default: $BYZ_SERVICES_DIR, else "+DefaultServicesDir+")")
	envCmd.Flags().StringVarP(&envFile, "file", "f", "", "env file to use, instead of finding the service's")
	envCmd.Flags().BoolVar(&envStdin, "stdin", false, "set KEY to the first line of stdin")
	root.AddCommand(envCmd)
}
