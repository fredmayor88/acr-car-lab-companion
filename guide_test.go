package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
)

// guideSiteEnv names a folder with the site's files to read the table from instead of the embedded site: a copy of a
// site commit that already has js/analysis, while the submodule has none.
const guideSiteEnv = "ACR_GUIDE_SITE"

// measurementID finds a measurement's id in the guide's text: a group's word, a dot and a name.
var measurementID = regexp.MustCompile(`\b(driver|motion|tyre|axle|balance|weight|suspension|drivetrain|brakes|road|stage)\.[A-Za-z]+\b`)

// TestEveryMeasurementIDInTheGuideIsInTheTable reads the site's table of measurements through the engine, from the
// embedded site's files, and checks every id the guide names.
func TestEveryMeasurementIDInTheGuideIsInTheTable(t *testing.T) {
	files := siteFiles()
	if dir := os.Getenv(guideSiteEnv); dir != "" {
		files = os.DirFS(dir)
		t.Logf("the table from %s", guideSiteEnv)
	}
	if _, err := fs.Stat(files, "js/analysis/measurements.js"); err != nil {
		t.Skipf("the site's files have no js/analysis/measurements.js (the submodule is older than the site's analysis, or "+
			"site.go does not embed it yet), so the guide's measurement ids cannot be checked; %s=<a site copy> checks them", guideSiteEnv)
	}
	e, err := jsengine.New(files)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Load("table", "js/analysis/measurements.js"); err != nil {
		t.Fatal(err)
	}
	r, err := e.Call(context.Background(), "table", "listMeasurements")
	if err != nil {
		t.Fatal(err)
	}
	var table []struct{ ID string }
	if err := json.Unmarshal(r, &table); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range table {
		ids = append(ids, m.ID)
	}
	t.Logf("the table has %d ids", len(ids))

	texts, err := filepath.Glob(filepath.Join("internal", "guide", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	topics, _ := filepath.Glob(filepath.Join("internal", "guide", "topics", "*.md"))
	texts = append(texts, topics...)
	if len(texts) < 8 {
		t.Fatalf("the guide's texts: %v", texts)
	}
	seen := map[string]bool{}
	for _, name := range texts {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range measurementID.FindAllString(string(b), -1) {
			seen[id] = true
			if !slices.Contains(ids, id) {
				t.Errorf("%s names %s, which is not in the table", filepath.Base(name), id)
			}
		}
	}
	if len(seen) < 20 {
		t.Errorf("only %d ids found in the guide", len(seen))
	}
	t.Logf("the guide names %d ids", len(seen))
}
