package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// root is the repository's top folder, seen from this package's folder.
const root = "../.."

// entryHead finds each entry's name and version in the file.
var entryHead = regexp.MustCompile(`(?m)^Name: (.+)\nVersion: (.+)$`)

func entriesOf(text string) []string {
	var out []string
	for _, m := range entryHead.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1]+" "+m[2])
	}
	return out
}

func readFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The file names every linked module with its version, the Go standard library and QuickJS, and nothing else; and
// it is what the command writes now.
func TestTheFileFitsTheLinkedModules(t *testing.T) {
	text := readFile(t)
	mods, err := Linked(root)
	if err != nil {
		t.Fatal(err)
	}
	goversion, err := GoVersion(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Go standard library " + goversion}
	for _, m := range mods {
		want = append(want, m.Path+" "+m.Version)
	}
	got := entriesOf(text)
	// QuickJS is checked with the whole text below; here only that it is there
	got = slices.DeleteFunc(got, func(s string) bool { return strings.HasPrefix(s, "QuickJS ") })
	if !slices.Equal(got, want) {
		t.Fatalf("%s does not fit the linked modules: run go run ./tools/licenses in the top folder\nin the file: %q\nlinked:      %q",
			File, got, want)
	}
	made, err := Make(root)
	if err != nil {
		t.Fatal(err)
	}
	// The standard library's texts come from the Go installed here, which may be newer than the one go.mod names:
	// they are compared without that entry, which only has to have both files.
	if withoutStd(made) != withoutStd(text) {
		t.Fatalf("%s is not what the command writes now: run go run ./tools/licenses in the top folder", File)
	}
	std := stdEntry(text)
	for _, name := range []string{"---- LICENSE ----", "---- PATENTS ----", "The Go Authors"} {
		if !strings.Contains(std, name) {
			t.Errorf("the Go standard library's entry has no %q", name)
		}
	}
}

// stdEntry is the Go standard library's entry, from its name to the next entry.
func stdEntry(text string) string {
	from := strings.Index(text, "\nName: Go standard library\n")
	if from < 0 {
		return ""
	}
	to := strings.Index(text[from:], "\n"+rule+"\n")
	if to < 0 {
		return text[from:]
	}
	return text[from : from+to]
}

func withoutStd(text string) string { return strings.Replace(text, stdEntry(text), "", 1) }

// The Go version comes from go.mod: its toolchain line, else its go line.
func TestGoVersion(t *testing.T) {
	for mod, want := range map[string]string{
		"module x\n\ngo 1.27.4\n":                             "go1.27.4",
		"module x\r\n\r\ngo 1.27.4\r\ntoolchain go1.27.6\r\n": "go1.27.6",
		"module x\ntoolchain go1.28.0\ngo 1.27\n":             "go1.28.0",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := GoVersion(dir); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", mod, got, err, want)
		}
	}
	if _, err := GoVersion(t.TempDir()); err == nil {
		t.Error("no go.mod: no error")
	}
}

// The file holds no path of the machine that made it.
func TestNoPathInTheFile(t *testing.T) {
	text := readFile(t)
	if m := regexp.MustCompile(`(?i)\b[a-z]:[\\/]|\\users\\|/users/|/home/`).FindString(text); m != "" {
		t.Fatalf("a path in %s: %q", File, m)
	}
	goroot, err := goRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{goroot, strings.TrimSpace(string(cache))} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(filepath.ToSlash(dir))) ||
			strings.Contains(strings.ToLower(text), strings.ToLower(dir)) {
			t.Fatalf("%s holds %q", File, dir)
		}
	}
	if !strings.Contains(text, "\nName: QuickJS\n") {
		t.Fatal("no entry for QuickJS")
	}
}

// A licence file in a folder below a module's top is taken only when that folder holds a linked package or is above
// one.
func TestLinkedAt(t *testing.T) {
	m := Module{Packages: map[string]bool{".": true, "json": true, "cpu/x86": true}}
	for dir, want := range map[string]bool{"json": true, "cpu": true, "cpu/x86": true, "json/fuzz": false, "js": false, "mersenne": false} {
		if got := linkedAt(m, dir); got != want {
			t.Errorf("linkedAt(%q) = %v, want %v", dir, got, want)
		}
	}
}
