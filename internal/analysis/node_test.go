package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stillCalculating is the MCP server's answer to a call whose calculation runs longer than the call waits.
const stillCalculating = "Still calculating. Call this tool again with the same arguments."

// nodeAnswers are the site's analysis's answers in Node (testdata/node/answers.mjs), for the runs it wrote into runsDir.
type nodeAnswers struct {
	Questions []struct {
		Tool string          `json:"tool"`
		Args json.RawMessage `json:"args"`
	} `json:"questions"`
	Answers []string `json:"answers"`
}

// askNode runs testdata/node/answers.mjs (paths from this package's folder) on the site in siteDir. It skips the test
// when there is no Node.
func askNode(t *testing.T, script, siteDir, runsDir string) nodeAnswers {
	t.Helper()
	if raceDetector {
		t.Skip("-race: the analysis of a run takes minutes; the answers are set against Node's without -race")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node: the answers are not set against Node's")
	}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, siteDir, runsDir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var n nodeAnswers
	if err := json.Unmarshal(out, &n); err != nil || len(n.Questions) == 0 || len(n.Questions) != len(n.Answers) {
		t.Fatalf("node's answers: %v %.300s", err, out)
	}
	return n
}

// The site's own tools.js, through mcp.Serve, answers every tool with the same JSON as in Node, on two made-up runs.
func TestTheSiteToolsAnswerAsInNode(t *testing.T) {
	site, err := filepath.Abs("../../site")
	if err != nil {
		t.Fatal(err)
	}
	// 2 s: the first question about a run takes longer, so it is answered "Still calculating" and asked again
	w := newWorldOf(t, os.DirFS(site), nil, 2*time.Second)
	n := askNode(t, filepath.Join("testdata", "node", "answers.mjs"), site, w.runsDir.Load().(string))
	tools := map[string]bool{}
	again := 0
	for i, q := range n.Questions {
		began := time.Now()
		text, isError := w.call(q.Tool, string(q.Args))
		for text == stillCalculating && time.Since(began) < guard {
			again++
			text, isError = w.call(q.Tool, string(q.Args))
		}
		t.Logf("%s: %s", q.Tool, time.Since(began).Round(time.Millisecond))
		if isError != strings.HasPrefix(n.Answers[i], `{"error":`) || text != n.Answers[i] {
			t.Errorf("%s %s: isError %v\n   app: %.600s\n  node: %.600s", q.Tool, q.Args, isError, text, n.Answers[i])
		}
		tools[q.Tool] = true
	}
	if again == 0 {
		t.Error("no question was answered \"Still calculating\" and asked again")
	}
	list, err := w.a.Tools()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list {
		if !tools[tool.Name] {
			t.Errorf("%s is not asked", tool.Name)
		}
	}
	if logged := w.logs.all(); strings.Contains(logged, "failed") {
		t.Errorf("the log: %s", logged)
	}
}

// A run over the analysis's own size limit gets the site's "too-large" answer; one at the limit is read.
func TestARunOverTheLimitGetsTheSitesTooLarge(t *testing.T) {
	run := madeRun(t, 40, "lancia_stratos")
	for _, c := range []struct {
		max      int64
		tooLarge bool
	}{{int64(len(run)) - 1, true}, {int64(len(run)), false}} {
		w := newWorldOf(t, os.DirFS("../../site"), func(h *Host) { h.MaxRunBytes = c.max }, 0)
		if w.a.maxRunBytes != c.max {
			t.Fatalf("the limit: %d", w.a.maxRunBytes)
		}
		w.writeRun("Stratos.acrdrive", run, time.Now())
		text, isError := w.call("run_overview", `{"run":"Stratos.acrdrive"}`)
		want := `{"error":"too-large","message":"This run's file is larger than the companion app reads, so it cannot be ` +
			`analysed. Other runs can be."}`
		if (text == want) != c.tooLarge || (c.tooLarge && !isError) {
			t.Errorf("limit %d, a run of %d bytes: %v %.300s", c.max, len(run), isError, text)
		}
	}
}
