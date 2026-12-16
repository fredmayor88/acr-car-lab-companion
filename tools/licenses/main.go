// Command licenses writes THIRD-PARTY-LICENSES.txt: the licence texts of everything the Windows exe links. These are
// the Go modules that `go list -deps` gives for GOOS=windows, the Go standard library, and QuickJS, which is inside
// modernc.org/libquickjs as Go code made from its C source. The texts are copied word for word from the modules'
// own files in the module cache, and from the Go installation for the standard library. Only the line ends are
// made "\n".
//
// Usage, in the repository's top folder: go run ./tools/licenses
//
// Run it again after a library changes. Its test fails while the file no longer fits the linked modules.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// File is the file the command writes, in the repository's top folder.
const File = "THIRD-PARTY-LICENSES.txt"

const rule = "================================================================================"

// licenceName tells a file that holds a licence or names the copyright holders. CONTRIBUTORS is not one: it lists
// people who sent changes, not who holds the copyright.
var licenceName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents|authors|copyright)([-_.].*)?$`)

// leftOut are files of a module's top folder that are not about the program. The text is the reason, written in
// the file.
var leftOut = map[string]string{
	"modernc.org/libquickjs LICENSE_TEST262":    "the licence of the ECMAScript test suite, which is not in the program",
	"modernc.org/libquickjs LICENSE-LIBQUICKJS": "the licence of QuickJS: see the entry QuickJS",
	"modernc.org/quickjs LICENSE-LIBQUICKJS":    "the licence of QuickJS: see the entry QuickJS",
	"modernc.org/memory LICENSE-LOGO":           "the licence of the project's logo, which is not in the program",
}

// quickJS is the module that holds QuickJS, and the file of its licence there.
const (
	quickJSModule  = "modernc.org/libquickjs"
	quickJSLicence = "LICENSE-LIBQUICKJS"
)

// quickJSVersion finds QuickJS's version in the module's Go code made for Windows.
var quickJSVersion = regexp.MustCompile(`(?m)^const MCONFIG_VERSION = "([^"]+)"$`)

// Module is one linked module.
type Module struct {
	Path, Version string
	Dir           string          // in the module cache
	Packages      map[string]bool // the linked packages' folders, relative to Dir, "." for the top
}

// Entry is one part of the file.
type Entry struct {
	Name, Version, Address string
	Note                   string // a line under the address, or ""
	Files                  []Text
	LeftOut                []string // "name (reason)"
}

// Text is one file's text.
type Text struct{ Name, Body string }

func main() {
	text, err := Make(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(File, []byte(text), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

// Make gives the file's text for the repository in root.
func Make(root string) (string, error) {
	mods, err := Linked(root)
	if err != nil {
		return "", err
	}
	goroot, err := goRoot(root)
	if err != nil {
		return "", err
	}
	goversion, err := GoVersion(root)
	if err != nil {
		return "", err
	}
	std := Entry{Name: "Go standard library", Version: goversion, Address: "https://go.dev/"}
	for _, name := range []string{"LICENSE", "PATENTS"} {
		body, err := read(filepath.Join(goroot, name))
		if err != nil {
			return "", fmt.Errorf("the Go installation's %s: %w", name, err)
		}
		std.Files = append(std.Files, Text{name, body})
	}
	entries := []Entry{std}
	var missing []string
	for _, m := range mods {
		e, err := entryOf(m)
		if err != nil {
			return "", err
		}
		if len(e.Files) == 0 {
			missing = append(missing, m.Path+" "+m.Version)
		}
		entries = append(entries, e)
		if m.Path == quickJSModule {
			q, err := quickJSEntry(m)
			if err != nil {
				return "", err
			}
			entries = append(entries, q)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("no licence file in %s: find the licence by hand, do not guess it", strings.Join(missing, ", "))
	}
	if !slices.ContainsFunc(mods, func(m Module) bool { return m.Path == quickJSModule }) {
		return "", fmt.Errorf("%s is not linked: QuickJS's licence has no place", quickJSModule)
	}
	return write(entries), nil
}

// Linked gives the modules of the packages the Windows exe links, sorted by path, without the repository's own.
func Linked(root string) ([]Module, error) {
	cmd := exec.Command("go", "list", "-deps", "-f",
		"{{with .Module}}{{.Path}}\t{{.Version}}\t{{.Dir}}\t{{.Main}}\t{{if .Replace}}replaced{{end}}\t{{end}}{{.Dir}}", ".")
	cmd.Dir = root
	// GOPROXY=off: the modules come from the module cache, never from the network ("go mod download" fills it)
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "GOFLAGS=-mod=readonly", "GOPROXY=off")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w\n%s", err, stderr.Bytes())
	}
	byPath := map[string]*Module{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 6 || f[3] == "true" { // the standard library has no module; the repository is the main one
			continue
		}
		if f[4] != "" {
			return nil, fmt.Errorf("%s is replaced in go.mod: its licence must be found by hand", f[0])
		}
		m := byPath[f[0]]
		if m == nil {
			m = &Module{Path: f[0], Version: f[1], Dir: f[2], Packages: map[string]bool{}}
			byPath[f[0]] = m
		}
		rel, err := filepath.Rel(m.Dir, f[5])
		if err != nil {
			return nil, err
		}
		m.Packages[filepath.ToSlash(rel)] = true
	}
	var mods []Module
	for _, m := range byPath {
		mods = append(mods, *m)
	}
	slices.SortFunc(mods, func(a, b Module) int { return strings.Compare(a.Path, b.Path) })
	return mods, nil
}

// goRoot is the Go installation whose LICENSE and PATENTS the file gets. They are the same in every Go version.
func goRoot(root string) (string, error) {
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go env: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// goModLine finds go.mod's toolchain and go lines.
var goModLine = regexp.MustCompile(`(?m)^(toolchain|go)\s+(\S+)\s*$`)

// GoVersion is the Go version go.mod asks for, which the release is built with: its toolchain line, else its go
// line, as "go1.27.4". The Go installed here may be newer.
func GoVersion(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	found := map[string]string{}
	for _, m := range goModLine.FindAllStringSubmatch(strings.ReplaceAll(string(b), "\r\n", "\n"), -1) {
		found[m[1]] = m[2]
	}
	if v := found["toolchain"]; v != "" {
		return v, nil // already "go1.x.y"
	}
	if v := found["go"]; v != "" {
		return "go" + v, nil
	}
	return "", errors.New("go.mod has no toolchain or go line")
}

// entryOf gives a module's entry: the licence files of its top folder, and those of a folder below that holds a
// linked package or is above one.
func entryOf(m Module) (Entry, error) {
	e := Entry{Name: m.Path, Version: m.Version, Address: "https://pkg.go.dev/" + m.Path + "@" + m.Version}
	err := filepath.WalkDir(m.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(m.Dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !licenceName.MatchString(d.Name()) || path.Ext(d.Name()) == ".go" {
			return nil
		}
		dir := path.Dir(rel)
		if why, ok := leftOut[m.Path+" "+rel]; ok {
			e.LeftOut = append(e.LeftOut, rel+" ("+why+")")
			return nil
		}
		if dir != "." && !linkedAt(m, dir) {
			e.LeftOut = append(e.LeftOut, rel+" (its folder holds no package of the program)")
			return nil
		}
		body, err := read(p)
		if err != nil {
			return err
		}
		e.Files = append(e.Files, Text{rel, body})
		return nil
	})
	if err != nil {
		return Entry{}, fmt.Errorf("%s: %w", m.Path, err)
	}
	// the top folder's files first, then by name
	slices.SortStableFunc(e.Files, func(a, b Text) int {
		return cmpTop(a.Name, b.Name)
	})
	return e, nil
}

func cmpTop(a, b string) int {
	at, bt := !strings.Contains(a, "/"), !strings.Contains(b, "/")
	switch {
	case at && !bt:
		return -1
	case bt && !at:
		return 1
	}
	return strings.Compare(a, b)
}

// linkedAt tells whether dir holds a linked package or is above one.
func linkedAt(m Module, dir string) bool {
	for p := range m.Packages {
		if p == dir || strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}

func quickJSEntry(m Module) (Entry, error) {
	code, err := os.ReadFile(filepath.Join(m.Dir, "ccgo_windows.go"))
	if err != nil {
		return Entry{}, fmt.Errorf("QuickJS's version: %w", err)
	}
	v := quickJSVersion.FindSubmatch(code)
	if v == nil {
		return Entry{}, errors.New("QuickJS's version is not in ccgo_windows.go")
	}
	body, err := read(filepath.Join(m.Dir, quickJSLicence))
	if err != nil {
		return Entry{}, fmt.Errorf("QuickJS's licence: %w", err)
	}
	return Entry{
		Name: "QuickJS", Version: string(v[1]), Address: "https://bellard.org/quickjs/",
		Note:  "Inside " + m.Path + " " + m.Version + ", as Go code made from QuickJS's C source.",
		Files: []Text{{quickJSLicence + " (in " + m.Path + ")", body}},
	}, nil
}

// read gives a file's text with "\n" line ends, ending in one line end.
func read(name string) (string, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return "", err
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.TrimRight(s, "\n") + "\n", nil
}

func write(entries []Entry) string {
	var b strings.Builder
	b.WriteString("Licences of the libraries in acr-setup-studio-companion.exe\n\n")
	b.WriteString("The program contains the Go standard library, the Go modules below and QuickJS. Each entry gives the\n")
	b.WriteString("name, the version, the address and the licence texts, word for word from the library's own files.\n")
	b.WriteString("The program itself is under the AGPL-3.0: see the file LICENSE.\n\n")
	b.WriteString("This file is made with: go run ./tools/licenses\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "\n%s\nName: %s\nVersion: %s\nAddress: %s\n", rule, e.Name, e.Version, e.Address)
		if e.Note != "" {
			fmt.Fprintf(&b, "%s\n", e.Note)
		}
		for _, l := range e.LeftOut {
			fmt.Fprintf(&b, "Not included: %s\n", l)
		}
		for _, f := range e.Files {
			fmt.Fprintf(&b, "\n---- %s ----\n\n%s", f.Name, f.Body)
		}
	}
	return b.String()
}
