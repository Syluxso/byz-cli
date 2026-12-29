// Package envfile reads and edits a service's env file in place: the
// KEY=VALUE file that a service's start.sh sources with `set -a; . file`.
//
// Edits keep every other line (comments, blank lines, order) as it was.
// A write goes to a temp file in the same directory, keeps the old file
// as <file>.bak, and renames over the original, so a reader never sees a
// half-written file and the mode and owner stay what they were.
package envfile

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var keyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidKey reports whether k can be a shell variable name.
func ValidKey(k string) bool { return keyRe.MatchString(k) }

// ErrNotSet is returned by Get for a key the file does not set.
var ErrNotSet = errors.New("not set")

// File is one env file, held as lines.
type File struct {
	Path  string
	lines []string
	mode  os.FileMode
}

// Load reads path. A missing file is an error: byz edits a service's
// existing env file, it does not create one.
func Load(path string) (*File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &File{Path: path, mode: st.Mode().Perm()}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		f.lines = append(f.lines, strings.TrimRight(sc.Text(), "\r"))
	}
	return f, sc.Err()
}

// parse splits a line into key and raw value. ok is false for comments,
// blank lines and anything that is not KEY=VALUE.
func parse(line string) (key, raw string, ok bool) {
	s := strings.TrimSpace(line)
	if s == "" || strings.HasPrefix(s, "#") {
		return "", "", false
	}
	s = strings.TrimPrefix(s, "export ")
	k, v, found := strings.Cut(s, "=")
	if !found || !ValidKey(strings.TrimSpace(k)) {
		return "", "", false
	}
	return strings.TrimSpace(k), v, true
}

// unquote reads a value the way the shell would for the forms byz writes
// and the usual hand-written ones: bare, 'single', "double".
func unquote(raw string) string {
	v := strings.TrimSpace(raw)
	if len(v) >= 2 && v[0] == '\'' {
		// 'a'\''b' is the shell spelling of a'b.
		return strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(v, "'"), "'"), `'\''`, "'")
	}
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		inner := v[1 : len(v)-1]
		r := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`")
		return r.Replace(inner)
	}
	// A bare value ends at an unquoted " #" comment.
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return v
}

// quote writes v so `. file` in bash gives back exactly v.
func quote(v string) string {
	if v == "" {
		return ""
	}
	safe := true
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-.,/:@%+=", r)) {
			safe = false
			break
		}
	}
	if safe {
		return v
	}
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

// Keys is the keys the file sets, in file order, each once.
func (f *File) Keys() []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range f.lines {
		if k, _, ok := parse(l); ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// Get returns the value the file gives key. When a key appears more than
// once the last one wins, as it does when the shell sources the file.
func (f *File) Get(key string) (string, error) {
	val, found := "", false
	for _, l := range f.lines {
		if k, raw, ok := parse(l); ok && k == key {
			val, found = unquote(raw), true
		}
	}
	if !found {
		return "", ErrNotSet
	}
	return val, nil
}

// Set gives key the value v. The last line that sets key is rewritten in
// place and earlier ones are dropped, so the file is left with one line
// for the key; a new key is appended. changed is false when the value is
// already v.
func (f *File) Set(key, v string) (changed bool, err error) {
	if !ValidKey(key) {
		return false, fmt.Errorf("%q is not a valid key (letters, digits and _, not starting with a digit)", key)
	}
	if strings.ContainsAny(v, "\n\r\x00") {
		return false, errors.New("a value cannot contain a newline or a NUL byte")
	}
	if old, err := f.Get(key); err == nil && old == v {
		return false, nil
	}
	line := key + "=" + quote(v)
	last := -1
	for i, l := range f.lines {
		if k, _, ok := parse(l); ok && k == key {
			last = i
		}
	}
	if last < 0 {
		f.lines = append(f.lines, line)
		return true, nil
	}
	out := f.lines[:0:0]
	for i, l := range f.lines {
		k, _, ok := parse(l)
		switch {
		case i == last:
			out = append(out, line)
		case ok && k == key:
			// an earlier duplicate: drop it
		default:
			out = append(out, l)
		}
	}
	f.lines = out
	return true, nil
}

// Save writes the file back: old file to <path>.bak, new content through a
// temp file renamed over the original, with the original's mode and owner.
func (f *File) Save() error {
	dir := filepath.Dir(f.Path)
	st, err := os.Stat(f.Path)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(f.Path)
	if err != nil {
		return err
	}
	if err := writeLike(f.Path+".bak", old, st); err != nil {
		return fmt.Errorf("write backup: %w", err)
	}
	var buf bytes.Buffer
	for _, l := range f.lines {
		buf.WriteString(l)
		buf.WriteByte('\n')
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(f.Path)+".byz-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, st.Mode().Perm()); err != nil {
		return err
	}
	if err := sameOwner(tmpPath, st); err != nil {
		return err
	}
	return os.Rename(tmpPath, f.Path)
}

func writeLike(path string, data []byte, like os.FileInfo) error {
	if err := os.WriteFile(path, data, like.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Chmod(path, like.Mode().Perm()); err != nil {
		return err
	}
	return sameOwner(path, like)
}
