package guide

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/mcp"
)

// designTools are the tools of the design (.superpowers/specs/2026-12-16-mcp-design.md, "The tools").
var designTools = []string{"guide", "list_runs", "run_overview", "list_measurements", "measure", "series", "corners", "events",
	"unused_grip", "compare_runs", "setup"}

// arguments are the other words the guide writes in backticks: the tools' arguments (the design's `road`, `tyre`, `car`,
// `setup`; query.js's measure and series requests and its statistic share; the guide's own `topic`) and the values of
// `road`.
var arguments = []string{"road", "tyre", "car", "topic", "values", "where", "groupBy", "range", "stats", "share", "dry", "unknown"}

// forbidden are words the guide never uses: advice ("should", "soften", ...), "drive" for a run, "time lost", a path,
// personal information, other products.
var forbidden = regexp.MustCompile(`(?i)\b(should|soften\w*|stiffen\w*|raise[sd]?|lower(s|ed)?|recommend\w*|try|tries|improve\w*|` +
	`optimal|best setup|drives?|time lost|fred\w*|notion|setup engineer|car lab)\b|[a-z]:\\|/users/|\\users\\`)

// texts gives every text of the guide by name: "short" and the topics.
func texts(t *testing.T) map[string]string {
	t.Helper()
	all := map[string]string{"short": Short()}
	for _, name := range Topics() {
		text, ok := Text(name)
		if !ok {
			t.Fatalf("topic %s has no text", name)
		}
		all[name] = text
	}
	return all
}

func TestLengths(t *testing.T) {
	for name, text := range texts(t) {
		n, most := utf8.RuneCountInString(text), 6000
		if name == "short" {
			most = 2500
		}
		t.Logf("%s: %d characters", name, n)
		if n >= most {
			t.Errorf("%s has %d characters, the most is under %d", name, n, most)
		}
	}
}

func TestTheInstructionsFirst512CharactersStandAlone(t *testing.T) {
	text := Instructions()
	if text != Short() {
		t.Fatal("the instructions are not the short version")
	}
	first, _, _ := strings.Cut(text, "\n\n")
	if n := utf8.RuneCountInString(first); n > 512 {
		t.Fatalf("the first paragraph has %d characters", n)
	}
	// complete sentences: it ends with one, and no sentence is cut
	if !strings.HasSuffix(first, ".") || strings.Contains(first, "\n") {
		t.Fatalf("the first paragraph is not whole sentences: %q", first)
	}
	for _, part := range []string{"Assetto Corsa Rally", "saved runs", "only reads", "`guide`", "`list_runs`", "`unused_grip`",
		"ask the player", "road", "tyres", "records neither", "measured", "your own opinion", `"Not known" is an answer`, "reason"} {
		if !strings.Contains(first, part) {
			t.Errorf("the first paragraph lacks %q", part)
		}
	}
}

func TestTheShortVersionListsTheTopics(t *testing.T) {
	var listed []string
	for _, m := range regexp.MustCompile("(?m)^- `([a-z-]+)`: ").FindAllStringSubmatch(Short(), -1) {
		listed = append(listed, m[1])
	}
	if !slices.Equal(listed, Topics()) {
		t.Fatalf("the short version lists %v, the topics are %v", listed, Topics())
	}
	names, err := topicFiles()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, sorted(Topics())) {
		t.Fatalf("the topic files are %v", names)
	}
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// TestEveryToolNameIsADesignTool: every word in backticks that could be a tool's name is one of the design's tools, a
// topic, or an argument.
func TestEveryToolNameIsADesignTool(t *testing.T) {
	word := regexp.MustCompile("`([a-zA-Z_]+)`")
	known := slices.Concat(designTools, Topics(), arguments)
	seen := map[string]bool{}
	for name, text := range texts(t) {
		for _, m := range word.FindAllStringSubmatch(text, -1) {
			seen[m[1]] = true
			if !slices.Contains(known, m[1]) {
				t.Errorf("%s: `%s` is no tool of the design, no topic and no argument", name, m[1])
			}
		}
	}
	for _, tool := range designTools {
		if !seen[tool] {
			t.Errorf("the guide never names %s", tool)
		}
	}
}

func TestForbiddenWords(t *testing.T) {
	for name, text := range texts(t) {
		for _, line := range strings.Split(text, "\n") {
			if m := forbidden.FindString(line); m != "" {
				t.Errorf("%s: %q in %q", name, m, line)
			}
		}
	}
	// the list bites
	for _, s := range []string{"You should soften the front bar.", "Raise the rear.", "the drive", "C:\\Users\\x", "time lost"} {
		if !forbidden.MatchString(s) {
			t.Errorf("forbidden does not catch %q", s)
		}
	}
	for _, s := range []string{"the driver", "driven", "driving", "a larger K"} {
		if forbidden.MatchString(s) {
			t.Errorf("forbidden catches %q", s)
		}
	}
}

func answer(t *testing.T, args string) (string, bool) {
	t.Helper()
	r := Answer(json.RawMessage(args))
	var e struct{ Error, Message string }
	if json.Unmarshal(r, &e) == nil && e.Error != "" {
		return e.Message, true
	}
	return string(r), false
}

func TestAnswer(t *testing.T) {
	for _, args := range []string{`{}`, ``, `null`, `{"topic":""}`} {
		if text, isError := answer(t, args); isError || text != Short() {
			t.Errorf("%s: %v %.60q", args, isError, text)
		}
	}
	for _, name := range Topics() {
		want, _ := Text(name)
		if text, isError := answer(t, `{"topic":"`+name+`"}`); isError || text != want {
			t.Errorf("%s: %v %.60q", name, isError, text)
		}
	}
	// an unknown topic lists the topics
	for _, args := range []string{`{"topic":"tyres"}`, `{"topic":3}`, `{"topic":"grip","more":1}`, `[1]`} {
		text, isError := answer(t, args)
		if !isError {
			t.Errorf("%s: not an error: %.60q", args, text)
			continue
		}
		for _, name := range Topics() {
			if !strings.Contains(text, name) {
				t.Errorf("%s: %q does not name %s", args, text, name)
			}
		}
	}
	if r := Answer(json.RawMessage(`{"topic":"tyres"}`)); !json.Valid(r) {
		t.Errorf("the error answer is not JSON: %s", r)
	}
}

func TestTool(t *testing.T) {
	tool := Tool()
	if tool.Name != "guide" || tool.Description == "" {
		t.Fatalf("%+v", tool)
	}
	var schema struct {
		Type       string
		Properties map[string]struct {
			Type string
			Enum []string
		}
		Required             []string
		AdditionalProperties bool `json:"additionalProperties"`
	}
	if err := json.Unmarshal(tool.Input, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Type != "object" || len(schema.Required) != 0 || !slices.Equal(schema.Properties["topic"].Enum, Topics()) {
		t.Fatalf("%s", tool.Input)
	}
}

// inner is a stand-in for the site's analysis.
type inner struct {
	tools []mcp.Tool
	asked []string
}

func (i *inner) Tools() ([]mcp.Tool, error) { return i.tools, nil }

func (i *inner) Answer(_ context.Context, tool string, _ json.RawMessage) (json.RawMessage, error) {
	i.asked = append(i.asked, tool)
	return json.RawMessage(`{"ok":true}`), nil
}

func TestWith(t *testing.T) {
	in := &inner{tools: []mcp.Tool{{Name: "list_runs"}, {Name: "measure"}}}
	a := With(in)
	tools, err := a.Tools()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, []string{"guide", "list_runs", "measure"}) {
		t.Fatalf("tools %v", names)
	}
	r, err := a.Answer(context.Background(), "guide", json.RawMessage(`{"topic":"grip"}`))
	if grip, _ := Text("grip"); err != nil || string(r) != grip {
		t.Fatalf("guide: %v %.60q", err, r)
	}
	if len(in.asked) != 0 {
		t.Fatalf("the guide asked the analysis: %v", in.asked)
	}
	if r, err := a.Answer(context.Background(), "measure", json.RawMessage(`{}`)); err != nil || string(r) != `{"ok":true}` {
		t.Fatalf("measure: %v %s", err, r)
	}
	// the analysis has a tool of the same name: an error, not two tools
	if _, err := With(&inner{tools: []mcp.Tool{{Name: "guide"}}}).Tools(); err == nil {
		t.Fatal("two tools named guide")
	}
	// the analysis's error passes
	if _, err := With(failing{}).Tools(); !errors.Is(err, errFailing) {
		t.Fatalf("%v", err)
	}
}

var errFailing = errors.New("no tools")

type failing struct{}

func (failing) Tools() ([]mcp.Tool, error) { return nil, errFailing }
func (failing) Answer(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return nil, errFailing
}

func TestSkill(t *testing.T) {
	s := Skill()
	// a plain YAML value: no colon, quote, hash or line break
	if s.Name != "acr-run-analysis" || s.Description == "" || len(s.Description) > 1024 || strings.ContainsAny(s.Description, ":\"'#\n") {
		t.Fatalf("%q %q", s.Name, s.Description)
	}
	if len(s.Files) != 1+len(Topics()) || s.Files[0].Path != "SKILL.md" {
		t.Fatalf("%d files, first %q", len(s.Files), s.Files[0].Path)
	}
	head := "---\nname: " + s.Name + "\ndescription: " + s.Description + "\n---\n\n"
	body := string(s.Files[0].Text)
	if !strings.HasPrefix(body, head) || !strings.Contains(body, Short()) || !strings.Contains(body, "references/grip.md") {
		t.Fatalf("SKILL.md:\n%.400s", body)
	}
	for i, name := range Topics() {
		f := s.Files[i+1]
		text, _ := Text(name)
		if f.Path != "references/"+name+".md" || string(f.Text) != text {
			t.Errorf("file %d: %s", i+1, f.Path)
		}
	}
}
