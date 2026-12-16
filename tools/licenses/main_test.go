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
	_, goversion, err := goEnv(root)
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
	if made != text {
		t.Fatalf("%s is not what the command writes now: run go run ./tools/licenses in the top folder", File)
	}
}

// The file holds no path of the machine that made it.
func TestNoPathInTheFile(t *testing.T) {
	text := readFile(t)
	if m := regexp.MustCompile(`(?i)\b[a-z]:[\\/]|\\users\\|/users/|/home/`).FindString(text); m != "" {
		t.Fatalf("a path in %s: %q", File, m)
	}
	goroot, _, err := goEnv(root)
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
