package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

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
	"radiusFromTyresFor", "same", "tyresNote", "optionsBy", "dependsOn", "notLegal", // setup
	"touches", "hitTouches", "hardestAt", "hits", "speedChangeKmh", "speedBeforeKmh", "impulse", "meanForce", "duration", "peakForce",
	"pushedFrom", "angle", "up", "word", "severalPushes", "largestPushUp", // hits
}

// comingWithSaveSetup are the tool save_setup and its arguments, as the site's tool takes them. The guide names them
// before the submodule site/ has the tool: they count as known only while the embedded site has no save_setup. Once it
// has one, the test fails until this list is removed, so that the words are checked against the site's own TOOLS.
var comingWithSaveSetup = []string{"save_setup", "car", "name", "stage", "surface", "from", "fromOwn", "changes", "replace"}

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
	if slices.Contains(toolNames, "save_setup") {
		t.Error("the embedded site has save_setup now: remove comingWithSaveSetup")
	} else {
		known = append(known, comingWithSaveSetup...)
	}

	// the answer words are the analysis' own, in its code (not only in a comment)
	code := analysisCode(t)
	for _, w := range answerWords {
		if !regexp.MustCompile(`\b` + w + `\b`).MatchString(code) {
			t.Errorf("%q is no word of the code of the site's js/analysis", w)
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

// analysisCode is the code of every module of the site's js/analysis, without its comments (jsCode).
func analysisCode(t *testing.T) string {
	t.Helper()
	var code strings.Builder
	err := fs.WalkDir(siteFiles(), "js/analysis", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".js") {
			return err
		}
		b, err := fs.ReadFile(siteFiles(), name)
		code.WriteString(jsCode(string(b)))
		code.WriteByte('\n')
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return code.String()
}

// jsCode is JavaScript source without its comments (// to the end of the line, and /* ... */), outside strings,
// template texts (with their ${...}) and regular expression literals. A slash starts a regular expression where an
// operand is expected: at the start, or after one of ( , = : [ ! & | ? { } ; + - * % < > ~ ^ or a return. The line
// breaks of a comment are kept, so the lines stay where they were.
func jsCode(src string) string { return jsStrip(src, true) }

// jsBare is jsCode without the texts of strings and templates too: their quotes stay, and a template's ${...} and line
// breaks.
func jsBare(src string) string { return jsStrip(src, false) }

func jsStrip(src string, keepTexts bool) string {
	var b strings.Builder
	// modes: the code's own (with the depth of its braces, for the end of a ${...}), or a template's text
	type mode struct {
		template bool
		braces   int
	}
	stack := []mode{{}}
	last := byte(0) // the last character of code that is not a space
	for i := 0; i < len(src); i++ {
		c, top := src[i], &stack[len(stack)-1]
		if top.template {
			switch {
			case c == '\\' && i+1 < len(src):
				i++
				if keepTexts {
					b.WriteByte(c)
					b.WriteByte(src[i])
				} else if src[i] == '\n' {
					b.WriteByte('\n')
				}
			case c == '`':
				b.WriteByte(c)
				stack = stack[:len(stack)-1]
				last = '`'
			case c == '$' && i+1 < len(src) && src[i+1] == '{':
				i++
				b.WriteString("${")
				stack = append(stack, mode{})
				last = '{'
			case keepTexts || c == '\n':
				b.WriteByte(c)
			}
			continue
		}
		next := byte(0)
		if i+1 < len(src) {
			next = src[i+1]
		}
		switch {
		case c == '/' && next == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '/' && next == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			b.WriteByte(' ')
			b.WriteString(strings.Repeat("\n", strings.Count(src[i+2:i+2+end], "\n")))
			i += end + 3
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(src) && src[j] != c {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			text := src[i:min(j+1, len(src))]
			if !keepTexts {
				text = string(c) + strings.Repeat("\n", strings.Count(text, "\n")) + text[len(text)-1:]
			}
			b.WriteString(text)
			i, last = j, c
		case c == '`':
			b.WriteByte(c)
			stack = append(stack, mode{template: true})
		case c == '/' && (last == 0 || strings.IndexByte("(,=:[!&|?{};+-*%<>~^", last) >= 0 || strings.HasSuffix(strings.TrimRight(b.String(), " \t\n"), "return")):
			j, class := i+1, false
			for j < len(src) && (src[j] != '/' || class) && src[j] != '\n' {
				switch src[j] {
				case '\\':
					j++
				case '[':
					class = true
				case ']':
					class = false
				}
				j++
			}
			b.WriteString(src[i:min(j+1, len(src))])
			i, last = j, '/'
		default:
			b.WriteByte(c)
			if c == '{' {
				top.braces++
			} else if c == '}' {
				if top.braces == 0 && len(stack) > 1 {
					stack = stack[:len(stack)-1]
				} else {
					top.braces--
				}
			}
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				last = c
			}
		}
	}
	return b.String()
}

func TestJSCode(t *testing.T) {
	for src, want := range map[string]string{
		"a = 1; // note\nb":             "a = 1; \nb",
		"a /* x */ b":                   "a   b",
		"s = '// no'; // yes":           "s = '// no'; \n",
		"s = `x ${f('//')} // y` // z":  "s = `x ${f('//')} // y` \n",
		"r = /['\"]\\/\\//g; // c":      "r = /['\"]\\/\\//g; \n",
		"x = a / b; // c":               "x = a / b; \n",
		"s = `a ${`b ${c}`} d` /* e */": "s = `a ${`b ${c}`} d`  ",
	} {
		if got := jsCode(src); got != want {
			t.Errorf("%q: %q, want %q", src, got, want)
		}
	}
	for src, want := range map[string]string{
		"a /* x\ny */ b":                "a  \n b",
		"s = 'a // b'; // c":            "s = ''; \n",
		"s = \"x\\\"y\" + t":            "s = \"\" + t",
		"s = `a ${f('b')} c\nd` // e":   "s = `${f('')}\n` \n",
		"r = /['\"]\\/\\//g; s = 'x'":   "r = /['\"]\\/\\//g; s = ''",
		"s = `x\\`y`; /* z */ t = 'q';": "s = ``;   t = '';",
	} {
		if got := jsBare(src); got != want {
			t.Errorf("bare %q: %q, want %q", src, got, want)
		}
	}
}

// answerValues are values of the answers that the guide names (quoted or as plain words), by the tool that gives them:
// each must be a string the site's js/analysis code gives, not only a word in a comment.
var answerValues = []string{
	"fits", "not-checked", "slide-share", "share-of-highest-force", "at the limit", "brake", // unused_grip
	"none", "held", "released", "unclear", // shifts
	"below", "above", // events' hits
}

func TestTheGuidesValuesAreTheSites(t *testing.T) {
	code, texts := analysisCode(t), guideTexts(t)
	all := strings.Join(slices.Collect(maps.Values(texts)), "\n")
	for _, v := range answerValues {
		if !strings.Contains(code, "'"+v+"'") && !strings.Contains(code, `"`+v+`"`) {
			t.Errorf("%q is no string of the code of the site's js/analysis", v)
		}
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(v) + `\b`).MatchString(all) {
			t.Errorf("the guide does not name %q", v)
		}
	}
}

// constantsJS reads the site's own constants of the numbers the guide names.
const constantsJS = `
import * as shifts from '../js/analysis/shifts.js';
import * as grip from '../js/analysis/grip.js';
import * as events from '../js/analysis/events.js';
export const constants = () => ({ shifts: { ...shifts }, grip: { ...grip }, events: { ...events } });
`

// The numbers the guide names are the site's: each phrase is made from the site's exported constant.
func TestTheGuidesNumbersAreTheSites(t *testing.T) {
	e, err := jsengine.New(layered{fstest.MapFS{"test/constants.js": {Data: []byte(constantsJS)}}, siteFiles()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Load("c", "test/constants.js"); err != nil {
		t.Fatal(err)
	}
	r, err := e.Call(context.Background(), "c", "constants")
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Shifts, Grip, Events map[string]json.RawMessage }
	if err := json.Unmarshal(r, &c); err != nil {
		t.Fatal(err)
	}
	num := func(m map[string]json.RawMessage, name string, scale float64) any {
		var v float64
		if err := json.Unmarshal(m[name], &v); err != nil {
			t.Fatalf("%s: %v (%s)", name, err, m[name])
		}
		return math.Round(v*scale*1e6) / 1e6
	}
	s := func(name string) any { return num(c.Shifts, name, 1) }
	sPct := func(name string) any { return num(c.Shifts, name, 100) }
	g := func(name string) any { return num(c.Grip, name, 1) }
	gPct := func(name string) any { return num(c.Grip, name, 100) }
	two := func(name string) any { return fmt.Sprintf("%.2f", g(name)) }
	ev := func(name string) any { return num(c.Events, name, 1) }
	over := func(name string) any { return num(c.Shifts, name, 100).(float64) - 100 } // a share of the limit, as % over it
	texts := guideTexts(t)
	for _, p := range []struct {
		topic, format string
		values        []any
	}{
		{"workflow", "(%v %% or less)", []any{s("EARLY_PCT")}},
		{"workflow", "(%v %% or more)", []any{s("LATE_PCT")}},
		{"workflow", "move by %v s", []any{s("MOVE_S")}},
		{"workflow", "`slow`: under %v km/h", []any{s("NEED_KMH")}},
		{"workflow", "changed by under %v points", []any{sPct("NO_EFFECT")}},
		{"grip", "%v s or more above %v km/h, the throttle under %v %%", []any{g("PLACE_S"), g("PLACE_KMH"), gPct("PLACE_THROTTLE")}},
		{"grip", "under %v (%v with gravel tyres", []any{two("PLACE_SLIDE"), two("PLACE_SLIDE_GRAVEL")}},
		{"grip", "under %v %% of that axle's highest", []any{gPct("OWN_UNDER")}},
		{"grip", "at its limit for %v s or more", []any{g("GATE_S")}},
		{"grip", "%v to %v fits", []any{g("FITS_FROM"), g("FITS_TO")}},
		{"grip", "slip angles of %v to %v degrees", []any{g("CHECK_FROM_DEG"), g("CHECK_TO_DEG")}},
		{"grip", "no axle had %v s at such angles", []any{g("CHECK_LEAST_S")}},
		{"grip", "%v s or more at its limit", []any{g("LIMIT_S")}},
		{"grip", "in steps of %v", []any{g("USED_STEP")}},
		{"grip", "over %v %% apart", []any{g("HALVES_APART_PCT")}},
		{"grip", "under %v s at the limit", []any{g("HALF_LEAST_S")}},
		{"grip", "spread is %v %% or more", []any{g("SPREAD_MOST_PCT")}},
		{"grip", "Tested on %v dry tarmac and %v gravel recordings", []any{g("TESTED_TARMAC"), g("TESTED_GRAVEL")}},
		// The sentence is a measured fact (in drive the revs stop 0.03 to 0.93 % over the limit, shifts.js's header);
		// OVER_LIMIT is the downshift threshold chosen from it. If the site moves the threshold for another reason, change
		// this pin, not the sentence.
		{"not-known", "the recorded revs stop within %v %% over it", []any{over("OVER_LIMIT")}},
		{"hits", "less than %v s after the end of the hit before", []any{ev("TOUCH_S")}},
		{"hits", "whose starts are at most %v s apart count once", []any{ev("LANDING_S")}},
	} {
		phrase := fmt.Sprintf(p.format, p.values...)
		if !strings.Contains(texts[p.topic], phrase) {
			t.Errorf("%s does not say %q, as the site's constants give it", p.topic, phrase)
		}
	}
}
