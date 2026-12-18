package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/analysis"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
)

func TestSiteFilesHoldOnlyWhatTheAnalysisUses(t *testing.T) {
	files := siteFiles()
	top, err := fs.ReadDir(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range top {
		names = append(names, d.Name())
	}
	if len(names) != 3 || names[0] != "data" || names[1] != "js" || names[2] != "setups-data" {
		t.Errorf("the embedded site has %v", names)
	}
	n := 0
	err = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		// the same bytes as the submodule's file
		got, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		want, err := os.ReadFile(path.Join("site", name))
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the submodule's file", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"js/setups/runfile.js", "js/i18n.js", "setups-data/lancia-stratos.json",
		"setups-data/lancia-stratos.game.json", "data/lancia-stratos.json"} {
		if _, err := fs.Stat(files, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// page code
	for _, name := range []string{"index.html", "site/js/gearing.js", "../go.mod", "js/app.js", "js/charts/speedRevs.js",
		"js/setups/page.js", "js/setups/view3d.js", "js/app.js"} {
		if _, err := fs.Stat(files, name); err == nil {
			t.Errorf("%s is embedded", name)
		}
	}
	t.Logf("%d files embedded", n)
}

func TestTheEngineRunsTheEmbeddedSite(t *testing.T) {
	e, err := jsengine.New(siteFiles())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Load("runfile", "js/setups/runfile.js"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute) // only a guard: CI runs -race
	defer cancel()
	got, err := e.Call(ctx, "runfile", "appVersionText", " 0.7.0 ")
	if err != nil || string(got) != `"0.7.0"` {
		t.Errorf("appVersionText: %s %v", got, err)
	}
}

// importRE finds the module names of static imports and exports ("... from './x.js'", "import './x.js'") and of
// dynamic imports with a fixed name.
var importRE = regexp.MustCompile(`(?m)(?:^|[;}\s])(?:import|export)\s[^'"]*?\bfrom\s*['"]([^'"]+)['"]|(?:^|[;\s])import\s*['"]([^'"]+)['"]|\bimport\(\s*['"]([^'"]+)['"]\s*\)`)

// imports gives the modules the module name imports, as names in its file system.
func imports(t *testing.T, files fs.FS, name string) []string {
	t.Helper()
	src, err := fs.ReadFile(files, name)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range importRE.FindAllStringSubmatch(string(src), -1) {
		spec := m[1] + m[2] + m[3]
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
			t.Errorf("%s imports %q, which is not relative", name, spec)
			continue
		}
		out = append(out, path.Join(path.Dir(name), spec))
	}
	return out
}

// closure gives every module name imports, itself included, sorted.
func closure(t *testing.T, files fs.FS, name string) []string {
	seen := map[string]bool{}
	todo := []string{name}
	for len(todo) > 0 {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		todo = append(todo, imports(t, files, n)...)
	}
	var out []string
	for n := range seen {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Every car of setups-data has its gearing data in data/.
func TestEveryCarHasItsGearingData(t *testing.T) {
	games, err := fs.Glob(siteFiles(), "setups-data/*.game.json")
	if err != nil || len(games) == 0 {
		t.Fatal(games, err)
	}
	for _, g := range games {
		slug := strings.TrimSuffix(path.Base(g), ".game.json")
		if _, err := fs.Stat(siteFiles(), "data/"+slug+".json"); err != nil {
			t.Errorf("%s: %v", slug, err)
		}
	}
}

// Every import of an embedded module is embedded: no module the analysis loads can miss another.
func TestEveryImportOfTheEmbeddedModulesIsEmbedded(t *testing.T) {
	files := siteFiles()
	js, err := fs.Glob(files, "js/*/*.js")
	if err != nil {
		t.Fatal(err)
	}
	top, _ := fs.Glob(files, "js/*.js")
	for _, name := range append(js, top...) {
		for _, imp := range imports(t, files, name) {
			if _, err := fs.Stat(files, imp); err != nil {
				t.Errorf("%s imports %s, which is not embedded", name, imp)
			}
		}
	}
}

// The embedded modules are exactly what the site's js/analysis/tools.js imports (the app's entry module imports only
// tools.js).
func TestTheEmbeddedModulesAreWhatToolsJSImports(t *testing.T) {
	want := closure(t, os.DirFS("site"), "js/analysis/tools.js")
	var embedded []string
	fs.WalkDir(siteFiles(), "js", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			embedded = append(embedded, name)
		}
		return err
	})
	slices.Sort(embedded)
	if !slices.Equal(embedded, want) {
		t.Errorf("embedded %q\nwant     %q", embedded, want)
	}
}

// moduleWeakMaps is a top-level declaration of WeakMaps only, from the start of a line: "const A = new WeakMap();",
// "export const A = new WeakMap(), B = new WeakMap();" (the second may stand on the next line).
var moduleWeakMaps = regexp.MustCompile(`(?m)^(?:export )?const \w+ = new WeakMap\(\)(?:,\s*\w+ = new WeakMap\(\))*;`)

// weakMaps gives how many WeakMaps src makes in moduleWeakMaps declarations, and the lines (from 1) where it names
// WeakMap in any other way: a map made per call, inside a function, through globalThis or Reflect. Comments and the
// texts of strings and templates are left out first (jsBare).
func weakMaps(src string) (n int, others []int) {
	code := jsBare(src)
	for _, m := range moduleWeakMaps.FindAllString(code, -1) {
		n += strings.Count(m, "WeakMap")
	}
	rest := moduleWeakMaps.ReplaceAllStringFunc(code, func(m string) string { return strings.Repeat("\n", strings.Count(m, "\n")) })
	for _, at := range regexp.MustCompile(`\bWeakMap\b`).FindAllStringIndex(rest, -1) {
		others = append(others, strings.Count(rest[:at[0]], "\n")+1)
	}
	return n, others
}

func TestWeakMaps(t *testing.T) {
	for _, c := range []struct {
		src    string
		n      int
		others []int
	}{
		{"const makeProbe = () => new WeakMap();", 0, []int{1}},
		{"const probeB = () => new globalThis.WeakMap();", 0, []int{1}},
		{"const probeC = Reflect.construct(WeakMap, []);", 0, []int{1}},
		{"function f() {\n  const C = new WeakMap();\n}", 0, []int{2}},
		{"const A = new WeakMap(); const f = () => new WeakMap();", 1, []int{1}},
		{"let A = new WeakMap();", 0, []int{1}},
		{"  // a new WeakMap here\nconst A = new WeakMap();", 1, nil},
		{"/* new WeakMap()\n   twice */\nconst A = new WeakMap(); // cols -> x", 1, nil},
		{"const s = 'new WeakMap() is a string here';", 0, nil},
		{"const s = `new WeakMap() ${x}`;", 0, nil},
		{"export const X = new WeakMap();", 1, nil},
		{"const P1 = new WeakMap(),\n  P2 = new WeakMap();\nx.has(1);", 2, nil},
		{"const ALONG = new WeakMap(), SLIP_RATIOS = new WeakMap();", 2, nil},
	} {
		n, others := weakMaps(c.src)
		if n != c.n || !slices.Equal(others, c.others) {
			t.Errorf("%q: %d maps, others at %v; want %d, %v", c.src, n, others, c.n, c.others)
		}
	}
}

// Every WeakMap of the embedded modules is made in a top-level const declaration of WeakMaps (moduleWeakMaps), so it
// lives as long as the engine. The engine's WeakMap (internal/jsengine/polyfill.js) keeps a value on its key when the
// map itself is dropped: a map made per call, on keys that outlive it, would hold its values until the keys go.
func TestEveryWeakMapIsAModuleConstant(t *testing.T) {
	total := 0
	err := fs.WalkDir(siteFiles(), "js", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, err := fs.ReadFile(siteFiles(), name)
		if err != nil {
			return err
		}
		n, others := weakMaps(string(src))
		total += n
		for _, line := range others {
			t.Errorf("%s:%d names a WeakMap outside a top-level const declaration of WeakMaps", name, line)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if total == 0 {
		t.Error("no WeakMap found: the search is broken")
	}
	t.Logf("%d WeakMaps, each a module's constant", total)
}

// The site's own tools.js loads in QuickJS from the embedded files (with i18n.js's top-level await taking the English
// path, as there is no document), and lists its tools. The first load is timed.
func TestTheSiteToolsLoadInQuickJS(t *testing.T) {
	a, err := analysis.New(siteFiles(), analysis.Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	began := time.Now()
	tools, err := a.Tools()
	took := time.Since(began)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range tools {
		names = append(names, x.Name)
		if x.Writes != (x.Name == "save_setup") { // only save_setup writes
			t.Errorf("%s: Writes %v", x.Name, x.Writes)
		}
	}
	want := []string{"list_runs", "run_overview", "list_measurements", "measure", "series", "corners", "events", "shifts",
		"unused_grip", "compare_runs", "setup", "save_setup"}
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("tools: %v", names)
	}
	t.Logf("the first load of tools.js and its 44 modules, with the tools' list: %s", took)
}
