package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/analysis"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/guide"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
)

// measurementID finds a measurement's id in the guide's text: a group's word, a dot and a name.
var measurementID = regexp.MustCompile(`\b(driver|motion|tyre|axle|balance|weight|suspension|drivetrain|brakes|road|stage)\.[A-Za-z]+\b`)

// guideTexts gives every text of the guide by name: "short" and the topics.
func guideTexts(t *testing.T) map[string]string {
	t.Helper()
	all := map[string]string{"short": guide.Short()}
	for _, name := range guide.Topics() {
		text, ok := guide.Text(name)
		if !ok {
			t.Fatalf("topic %s has no text", name)
		}
		all[name] = text
	}
	return all
}

// TestEveryMeasurementIDInTheGuideIsInTheTable reads the embedded site's table of measurements through the engine and
// checks every id the guide names: each is in the table, and one the table lists as not given (absent) is named only
// in the topic not-known.
func TestEveryMeasurementIDInTheGuideIsInTheTable(t *testing.T) {
	e, err := jsengine.New(siteFiles())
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
	var table []struct{ ID, Absent string }
	if err := json.Unmarshal(r, &table); err != nil {
		t.Fatal(err)
	}
	absent := map[string]bool{}
	for _, m := range table {
		absent[m.ID] = m.Absent != ""
	}
	t.Logf("the table has %d ids", len(table))

	seen := map[string]bool{}
	for name, text := range guideTexts(t) {
		for _, id := range measurementID.FindAllString(text, -1) {
			seen[id] = true
			given, ok := absent[id]
			switch {
			case !ok:
				t.Errorf("%s names %s, which is not in the table", name, id)
			case given && name != "not-known":
				t.Errorf("%s names %s, which the table lists as not given: only the topic not-known names those", name, id)
			}
		}
	}
	if len(seen) < 20 {
		t.Errorf("only %d ids found in the guide", len(seen))
	}
	t.Logf("the guide names %d ids", len(seen))
}

// answerWords are the words the guide writes in backticks that are neither a tool, an argument nor a topic: fields of
// the answers and values of arguments. Each must be a word of the site's js/analysis.
var answerWords = []string{
	"dry", "wet", "snow", "unknown", "share", // values of road, tyre and stats
	"setup",                                                   // the field that names an answer's setup
	"s", "other_s", "otherBehind_s", "otherLost_s", "atStart", // compare_runs
	"inCorners", "onStraights", "corner", "sidewaysG", "pedals", "limit", "halvesApartPct", "spreadPct", "noGripUsed",
	"forceOverLoad", "rule", "highestForce", "forceOfHighestPct", "limitSeconds", "reachedLimit", // unused_grip
	"tyreCheck", "forces", "ratio", "alsoFit", // the tyres check
	"judged", "notJudged", "reasons", "overLimit_pct", "revsMatch_pct", "throttlePeak_pct", "throttleLead_s", "slipFromShift_pct",
	"effect", "effectNotJudged", "throttle", "wheelspin", "limiter", "nearLimiter", "unsteady", "loose", "surface", // shifts
	"side", "slidePoints", // events' slides
	"brakeEnd", "brakeRising", "slow", // shifts' downshifts
	"brakeBiasInStage", "forcesRecorded", "namesInGame", "tyresForSurface", "modelUses", // run_overview
	"radiusFromTyresFor", // setup
}

// TestEveryWordInBackticksIsTheSites: every word the guide writes in backticks is one of the embedded site's tools or
// its arguments, the guide tool or its topic, a topic, or an answer's field that the site's analysis writes. Every
// tool of the site is named.
func TestEveryWordInBackticksIsTheSites(t *testing.T) {
	a, err := analysis.New(siteFiles(), analysis.Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	tools, err := a.Tools()
	if err != nil {
		t.Fatal(err)
	}
	known := slices.Concat([]string{guide.ToolName, "topic"}, guide.Topics())
	var toolNames []string
	for _, tool := range tools {
		toolNames = append(toolNames, tool.Name)
		var input struct{ Properties map[string]json.RawMessage }
		if err := json.Unmarshal(tool.Input, &input); err != nil {
			t.Fatal(err)
		}
		for arg := range input.Properties {
			known = append(known, arg)
		}
	}
	known = append(known, toolNames...)

	// the answer words are the analysis' own
	var source strings.Builder
	err = fs.WalkDir(siteFiles(), "js/analysis", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".js") {
			return err
		}
		b, err := fs.ReadFile(siteFiles(), name)
		source.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range answerWords {
		if !regexp.MustCompile(`\b` + w + `\b`).MatchString(source.String()) {
			t.Errorf("%q is no word of the site's js/analysis", w)
		}
	}
	known = append(known, answerWords...)

	seen := map[string]bool{}
	for name, text := range guideTexts(t) {
		for _, m := range regexp.MustCompile("`([a-zA-Z_]+)`").FindAllStringSubmatch(text, -1) {
			seen[m[1]] = true
			if !slices.Contains(known, m[1]) {
				t.Errorf("%s: `%s` is no tool, argument, topic or answer field of the site", name, m[1])
			}
		}
	}
	for _, tool := range toolNames {
		if !seen[tool] {
			t.Errorf("the guide never names the tool %s", tool)
		}
	}
}
