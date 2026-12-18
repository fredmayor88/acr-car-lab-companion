package analysis

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
)

// The site's own save_setup (the submodule's js/analysis, not the stand-in) through the server, the engine and
// host.writeSave, on a made-up save file in a temporary folder.

const stratos = "lancia-stratos"

// carJSON is a car's setups-data JSON of the site.
func carJSON(t *testing.T, slug string) json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "site", "setups-data", slug+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// carWithMostSettings is the car of the site with the most settings.
func carWithMostSettings(t *testing.T) (slug string, n int) {
	t.Helper()
	names, err := fs.Glob(os.DirFS("../../site"), "setups-data/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, ".game.json") {
			continue
		}
		s := strings.TrimSuffix(strings.TrimPrefix(name, "setups-data/"), ".json")
		var d struct{ Params []json.RawMessage }
		if err := json.Unmarshal(carJSON(t, s), &d); err != nil {
			t.Fatal(err)
		}
		if len(d.Params) > n {
			slug, n = s, len(d.Params)
		}
	}
	return slug, n
}

// madeSave runs a function of test/madesave.js over the site's savefile.js in an engine of its own.
func madeSave(t *testing.T, fn string, args ...any) json.RawMessage {
	t.Helper()
	e, err := jsengine.New(standIn())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Load("made", "test/madesave.js"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	r, err := e.Call(ctx, "made", fn, args...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type saveEntry struct {
	Slug    string         `json:"slug"`
	Name    string         `json:"name"`
	From    string         `json:"from"`
	Track   string         `json:"track"`
	Surface string         `json:"surface,omitempty"`
	Values  map[string]any `json:"values,omitempty"`
	Drop    []string       `json:"drop,omitempty"`
}

// saveOf is a made-up save file with the entries' setups.
func saveOf(t *testing.T, data map[string]json.RawMessage, entries ...saveEntry) []byte {
	t.Helper()
	var s string
	if err := json.Unmarshal(madeSave(t, "saveBase64", data, entries), &s); err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type carSetups struct {
	Car    string
	Names  []string
	Tracks []string
}

// setupsIn gives the setups of a save file by car, as the site's savefile.js reads them.
func setupsIn(t *testing.T, b []byte) []carSetups {
	t.Helper()
	var out []carSetups
	if err := json.Unmarshal(madeSave(t, "setupsOf", base64.StdEncoding.EncodeToString(b)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func namesOf(cars []carSetups, saveID string) []string {
	for _, c := range cars {
		if c.Car == saveID {
			return c.Names
		}
	}
	return nil
}

// mostCharacters is the site's own limit of an answer's length (js/analysis/query.js MOST_CHARACTERS).
func mostCharacters(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "site", "js", "analysis", "query.js"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const MOST_CHARACTERS = (\d+);`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no MOST_CHARACTERS in query.js")
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

type savedAnswer struct {
	Saved struct {
		Car      string
		Name     string
		Stage    struct{ ID, Name, Location string }
		Surface  string
		Replaced bool
		Place    struct{ N, Of int }
		Backup   *string
	}
	From    struct{ Name, Source string }
	Changed []json.RawMessage
	Note    string
}

type carAlone struct {
	DefaultSetups []struct{ Name, Surface string }
	OwnSetups     json.RawMessage
	Stages        []struct {
		ID       string
		Surfaces []string
	}
}

func TestSaveSetupOfTheSiteEndToEnd(t *testing.T) {
	var running atomic.Bool
	var changeOnce atomic.Pointer[[]byte] // a file to put on the disk right after save_setup's next read
	var w *world
	files := os.DirFS("../../site")
	began := time.Now()
	w = newWorldWith(t, files, saving(func() (bool, error) { return running.Load(), nil }), 0, func(a *Analysis) {
		a.testHosts = map[string]jsengine.HostFunc{"saveBytes": func([]json.RawMessage) (any, error) {
			b := a.saveBytes()
			if next := changeOnce.Swap(nil); next != nil {
				if err := os.WriteFile(w.save, *next, 0o644); err != nil {
					return nil, err
				}
			}
			return nilIfEmpty(b), nil
		}}
	})
	t.Logf("the server started and answered initialize in %s", time.Since(began).Round(time.Millisecond))

	// (h) listed as the one tool that writes
	var list struct {
		Tools []struct {
			Name        string
			Annotations map[string]any
		}
	}
	if err := json.Unmarshal(w.request("tools/list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}
	writes := map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false}
	listed := false
	for _, tool := range list.Tools {
		want := readOnly
		if tool.Name == "save_setup" {
			want, listed = writes, true
		}
		if !sameMap(tool.Annotations, want) {
			t.Errorf("%s: annotations %v, want %v", tool.Name, tool.Annotations, want)
		}
	}
	if !listed {
		t.Fatal("save_setup is not listed")
	}

	// the stages from setup with the car alone (no save file yet)
	var alone carAlone
	w.callJSON("setup", `{"car":"`+stratos+`"}`, false, &alone)
	if len(alone.Stages) == 0 || len(alone.Stages[0].Surfaces) == 0 {
		t.Fatalf("setup with the car alone lists no stages: %+v", alone)
	}
	stage, surface := alone.Stages[0].ID, alone.Stages[0].Surfaces[0]
	from := ""
	for _, s := range alone.DefaultSetups {
		if s.Surface == surface {
			from = s.Name
			break
		}
	}
	if from == "" {
		t.Fatalf("no default setup for %s: %+v", surface, alone.DefaultSetups)
	}
	t.Logf("stage %s, surface %s, from %q", stage, surface, from)

	// the made save: two setups of the Stratos and one of the car with the most settings
	most, nParams := carWithMostSettings(t)
	data := map[string]json.RawMessage{stratos: carJSON(t, stratos), most: carJSON(t, most)}
	var mostData struct {
		SaveID string
		Setups []struct{ Name, Surface string }
	}
	if err := json.Unmarshal(data[most], &mostData); err != nil {
		t.Fatal(err)
	}
	var stratosData struct{ SaveID string }
	json.Unmarshal(data[stratos], &stratosData)
	save0 := saveOf(t, data,
		saveEntry{Slug: stratos, Name: "First", From: from, Track: stage},
		saveEntry{Slug: most, Name: "Other car", From: mostData.Setups[0].Name, Track: "Munster"},
		saveEntry{Slug: stratos, Name: "Last", From: from, Track: stage})
	if err := os.MkdirAll(filepath.Dir(w.save), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.save, save0, 0o644); err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(filepath.Dir(filepath.Dir(w.save)), "Backups")
	disk := func() []byte {
		b, err := os.ReadFile(w.save)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	nBackups := func() int { e, _ := os.ReadDir(backups); return len(e) }
	unchanged := func(what string, want []byte, backupsBefore int) {
		t.Helper()
		if string(disk()) != string(want) {
			t.Errorf("%s: the save file was written", what)
		}
		if n := nBackups(); n != backupsBefore {
			t.Errorf("%s: %d backups, before %d", what, n, backupsBefore)
		}
	}
	args := func(name string, more string) string {
		return fmt.Sprintf(`{"car":%q,"name":%q,"stage":%q,"surface":%q,"from":%q%s}`, stratos, name, stage, surface, from, more)
	}
	refusedWith := func(what, a, code string) {
		t.Helper()
		var r refused
		w.callJSON("save_setup", a, true, &r)
		if r.Error != code {
			t.Errorf("%s: %+v, want %s", what, r, code)
		}
	}

	// (a) a new setup from a default setup: last in the car's list, after a backup
	began = time.Now()
	var a savedAnswer
	w.callJSON("save_setup", args("E2E One", ""), false, &a)
	t.Logf("(a) saved in %s", time.Since(began).Round(time.Millisecond))
	if a.Saved.Name != "E2E One" || a.Saved.Car != stratos || a.Saved.Stage.ID != stage || a.Saved.Surface != surface || a.Saved.Replaced ||
		a.Saved.Place.N != 3 || a.Saved.Place.Of != 3 || a.Saved.Backup == nil || *a.Saved.Backup != backupName {
		t.Errorf("(a) the answer: %+v", a.Saved)
	}
	if !strings.Contains(a.Note, "The game lists the new setup after its next start.") {
		t.Errorf("(a) the note: %q", a.Note)
	}
	save1 := disk()
	if got := namesOf(setupsIn(t, save1), stratosData.SaveID); !slices.Equal(got, []string{"First", "Last", "E2E One"}) {
		t.Errorf("(a) the Stratos's setups on the disk: %v", got)
	}
	if got := namesOf(setupsIn(t, save1), mostData.SaveID); most != stratos && !slices.Equal(got, []string{"Other car"}) {
		t.Errorf("(a) the other car's setups: %v", got)
	}
	if b, err := os.ReadFile(filepath.Join(backups, backupName)); err != nil || string(b) != string(save0) {
		t.Errorf("(a) the backup is not the old file: %v", err)
	}
	w.callJSON("setup", `{"car":"`+stratos+`"}`, false, &alone)
	if !strings.Contains(string(alone.OwnSetups), `"E2E One"`) {
		t.Errorf("(a) setup with the car alone does not list the new setup: %s", alone.OwnSetups)
	}

	// (b) the same name again: refused; with replace saved in the same place
	refusedWith("(b) the same name", args("E2E One", ""), "name-taken")
	unchanged("(b) the same name", save1, 1)
	var b savedAnswer
	w.callJSON("save_setup", args("E2E One", `,"replace":true,"changes":{"Suspensions.Front.SpringStiffness":50000}`), false, &b)
	if !b.Saved.Replaced || b.Saved.Place.N != 3 || b.Saved.Place.Of != 3 || b.Saved.Backup == nil ||
		*b.Saved.Backup != strings.TrimSuffix(backupName, ".sav")+"-2.sav" {
		t.Errorf("(b) with replace: %+v", b.Saved)
	}
	save2 := disk()
	if string(save2) == string(save1) {
		t.Error("(b) with replace: the file is as it was")
	}
	if got := namesOf(setupsIn(t, save2), stratosData.SaveID); !slices.Equal(got, []string{"First", "Last", "E2E One"}) {
		t.Errorf("(b) the Stratos's setups after replace: %v", got)
	}

	// (c) a value that is not legal
	refusedWith("(c) not legal", args("E2E Two", `,"changes":{"Suspensions.Front.SpringStiffness":87500}`), "not-legal")
	unchanged("(c) not legal", save2, 2)

	// (d) the game runs
	running.Store(true)
	refusedWith("(d) the game runs", args("E2E Two", ""), "game-running")
	unchanged("(d) the game runs", save2, 2)
	running.Store(false)

	// (e) the file changes on the disk between the tool's read and its write, once: saved on the changed file
	changed := saveOf(t, data,
		saveEntry{Slug: stratos, Name: "First", From: from, Track: stage},
		saveEntry{Slug: most, Name: "Other car", From: mostData.Setups[0].Name, Track: "Munster"},
		saveEntry{Slug: stratos, Name: "Elsewhere", From: from, Track: stage})
	changeOnce.Store(&changed)
	var e savedAnswer
	w.callJSON("save_setup", args("E2E Three", ""), false, &e)
	if changeOnce.Load() != nil {
		t.Fatal("(e) the file was not changed")
	}
	if e.Saved.Place.N != 3 || e.Saved.Place.Of != 3 {
		t.Errorf("(e) the answer: %+v", e.Saved)
	}
	save3 := disk()
	if got := namesOf(setupsIn(t, save3), stratosData.SaveID); !slices.Equal(got, []string{"First", "Elsewhere", "E2E Three"}) {
		t.Errorf("(e) the Stratos's setups: %v, want the other change kept", got)
	}
	if n := nBackups(); n != 3 {
		t.Errorf("(e) %d backups, want 3", n)
	}
	w.logs.waitFor(t, "the save file was not written: the file changed since it was read")

	// (f) a name of 16 characters, a name with a zero-width space
	refusedWith("(f) 16 characters", args("ABCDEFGHIJKLMNOP", ""), "bad-request")
	refusedWith("(f) U+200B", args("E2E\u200bFour", ""), "bad-request")
	unchanged("(f)", save3, 3)

	// (g) off
	w.enabled.Store(false)
	if text, isError := w.call("save_setup", args("E2E Off", "")); !isError || !strings.Contains(text, `Turn on "Enable MCP"`) {
		t.Errorf("(g) off: %v %s", isError, text)
	}
	unchanged("(g) off", save3, 3)
	w.enabled.Store(true)

	// (i) the answer for the car with the most settings, with every value sent, fits the site's limit
	var mostAlone carAlone
	w.callJSON("setup", `{"car":"`+most+`"}`, false, &mostAlone)
	mostStage, mostSurface := mostAlone.Stages[0].ID, mostAlone.Stages[0].Surfaces[0]
	mostFrom := ""
	for _, s := range mostAlone.DefaultSetups {
		if s.Surface == mostSurface {
			mostFrom = s.Name
			break
		}
	}
	var values struct {
		Params []struct {
			ID             string
			Kind           string
			Min, Max, Step float64
		}
		Setups []struct {
			Name   string
			Values map[string]any
		}
	}
	json.Unmarshal(data[most], &values)
	var all map[string]any
	for _, s := range values.Setups {
		if s.Name == mostFrom {
			all = s.Values
		}
	}
	// every setting sent, each number one step away from the setup's: the longest list of changed values
	moved := 0
	for _, p := range values.Params {
		v, ok := all[p.ID].(float64)
		if !ok || p.Step <= 0 {
			continue
		}
		next := v + p.Step
		if next > p.Max+p.Step/1000 {
			next = v - p.Step
		}
		all[p.ID] = math.Round(next/p.Step) * p.Step
		moved++
	}
	changes, _ := json.Marshal(all)
	text, isError := w.call("save_setup", fmt.Sprintf(`{"car":%q,"name":"E2E Most","stage":%q,"surface":%q,"from":%q,"changes":%s}`,
		most, mostStage, mostSurface, mostFrom, changes))
	if isError {
		t.Fatalf("(i) %s", text)
	}
	var big savedAnswer
	if err := json.Unmarshal([]byte(text), &big); err != nil || len(big.Changed) < moved {
		t.Errorf("(i) %d values changed in the answer, %d moved: %v", len(big.Changed), moved, err)
	}
	t.Logf("(i) %s, %d settings, %d changed: the answer has %d characters (the site's limit %d)", most, nParams, len(big.Changed),
		len([]rune(text)), mostCharacters(t))
	if n := len([]rune(text)); n > mostCharacters(t) {
		t.Errorf("(i) the answer has %d characters, more than %d", n, mostCharacters(t))
	}

	// (j) an own setup that lacks a setting, which the Setups page would fill in when it reads it: refused unless sent
	lacking := saveOf(t, data,
		saveEntry{Slug: stratos, Name: "First", From: from, Track: stage},
		saveEntry{Slug: stratos, Name: "Lacking", From: from, Track: stage,
			Drop: []string{"Suspensions.FrontLeft.SpringStiffness", "Suspensions.FrontRight.SpringStiffness"}})
	if err := os.WriteFile(w.save, lacking, 0o644); err != nil {
		t.Fatal(err)
	}
	before := nBackups()
	lackingArgs := func(more string) string {
		return fmt.Sprintf(`{"car":%q,"name":"E2E Fill","stage":%q,"surface":%q,"from":"Lacking"%s}`, stratos, stage, surface, more)
	}
	var r refused
	w.callJSON("save_setup", lackingArgs(""), true, &r)
	if r.Error != "not-legal" || !strings.Contains(r.Message, "Suspensions.Front.SpringStiffness = null") {
		t.Errorf("(j) the setting the setup lacks, not sent: %+v", r)
	}
	unchanged("(j) not sent", lacking, before)
	var j struct {
		savedAnswer
		Changed []struct {
			ID   string
			From any
			To   any
		}
	}
	w.callJSON("save_setup", lackingArgs(`,"changes":{"Suspensions.Front.SpringStiffness":65000}`), false, &j)
	if j.Saved.Place.N != 3 || len(j.Changed) != 1 || j.Changed[0].ID != "Suspensions.Front.SpringStiffness" || j.Changed[0].From != nil ||
		j.Changed[0].To != float64(65000) {
		t.Errorf("(j) sent: %+v, changed %+v", j.Saved, j.Changed)
	}
	if got := namesOf(setupsIn(t, disk()), stratosData.SaveID); !slices.Equal(got, []string{"First", "Lacking", "E2E Fill"}) {
		t.Errorf("(j) the Stratos's setups: %v", got)
	}

	noPrivateText(t, w.logs.all(), filepath.Dir(w.save))
}
