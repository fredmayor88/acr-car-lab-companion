package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path"
	"testing"
	"time"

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
	for _, name := range []string{"js/setups/runfile.js", "js/gearing.js", "js/i18n.js", "setups-data/lancia-stratos.json",
		"setups-data/lancia-stratos.game.json", "data/lancia-stratos.json"} {
		if _, err := fs.Stat(files, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"index.html", "site/js/gearing.js", "../go.mod"} {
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
	if err := e.Load("gearing", "js/gearing.js"); err != nil {
		t.Fatal(err)
	}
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
