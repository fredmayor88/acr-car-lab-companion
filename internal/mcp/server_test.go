package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// stand is a stand-in for the analysis.
type stand struct {
	tools  []Tool
	err    error
	answer func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error)
	calls  atomic.Int32
}

func (s *stand) Tools() ([]Tool, error) { return s.tools, s.err }

func (s *stand) Answer(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
	s.calls.Add(1)
	return s.answer(ctx, tool, args)
}

var testTools = []Tool{
	{Name: "list_runs", Description: "The saved runs.", Input: json.RawMessage(`{"type":"object","properties":{}}`)},
	{Name: "measure", Description: "Values of a run.", Input: json.RawMessage(`{"type":"object","properties":{"run":{"type":"string"}},"required":["run"]}`)},
}

func echo(_ context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(fmt.Sprintf(`{"tool":%q,"args":%s}`, tool, args)), nil
}

// logs collects the server's log lines.
type logs struct {
	mu      sync.Mutex
	lines   []string
	changed chan struct{}
}

func newLogs() *logs { return &logs{changed: make(chan struct{})} }

func (l *logs) Logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *logs) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// waitFor waits for a line that holds all of the parts, and gives it.
func (l *logs) waitFor(t *testing.T, parts ...string) string {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		l.mu.Lock()
		changed := l.changed
		for _, line := range l.lines {
			if holdsAll(line, parts) {
				l.mu.Unlock()
				return line
			}
		}
		l.mu.Unlock()
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("no log line with %q in:\n%s", parts, l.all())
		}
	}
}

func holdsAll(s string, parts []string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

// testLog writes lines to the test's log only while the test runs: the client's goroutines can outlive it.
type testLog struct {
	mu     sync.Mutex
	t      *testing.T
	prefix string
	buf    []byte
}

func newTestLog(t *testing.T, prefix string) *testLog {
	l := &testLog{t: t, prefix: prefix}
	t.Cleanup(func() { l.mu.Lock(); l.t = nil; l.mu.Unlock() })
	return l
}

func (l *testLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, p...)
	for {
		i := strings.IndexByte(string(l.buf), '\n')
		if i < 0 {
			break
		}
		if l.t != nil {
			l.t.Logf("%s %s", l.prefix, l.buf[:i])
		}
		l.buf = l.buf[i+1:]
	}
	return len(p), nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

type writeCloser struct {
	io.Writer
	io.Closer
}

// served is a server with the library's client connected to it through pipes.
type served struct {
	cs   *sdk.ClientSession
	logs *logs
	done chan error
}

// newClient makes the client start connects.
var newClient = func() *sdk.Client { return sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil) }

func start(t *testing.T, o Options, version string) *served {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &served{logs: newLogs(), done: make(chan error, 1)}
	o.Logf = s.logs.Logf
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		err := Serve(ctx, inR, outW, o)
		outW.Close()
		s.done <- err
	}()
	client := newClient()
	tr := &sdk.IOTransport{
		Reader: readCloser{io.TeeReader(outR, newTestLog(t, "server:")), outR},
		Writer: writeCloser{io.MultiWriter(inW, newTestLog(t, "client:")), inW},
	}
	cs, err := client.Connect(ctx, tr, &sdk.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	s.cs = cs
	t.Cleanup(func() {
		cs.Close()
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
			t.Error("Serve did not end after the client closed")
		}
		cancel()
		t.Logf("the log:\n%s", s.logs.all())
	})
	return s
}

func call(t *testing.T, s *served, tool, args string) *sdk.CallToolResult {
	t.Helper()
	res, err := callCtx(context.Background(), s, tool, args)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func callCtx(ctx context.Context, s *served, tool, args string) (*sdk.CallToolResult, error) {
	return s.cs.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: json.RawMessage(args)})
}

func textOf(t *testing.T, res *sdk.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("%d contents", len(res.Content))
	}
	tc, ok := res.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content is %T", res.Content[0])
	}
	return tc.Text
}

func on() bool  { return true }
func off() bool { return false }

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("got  %s\nwant %s", gb, wb)
	}
}

const versionLegacy = "2025-11-25"

func TestListAlsoWhenOff(t *testing.T) {
	for _, version := range []string{"", versionLegacy} { // "": the library's newest
		t.Run("protocol "+version, func(t *testing.T) {
			a := &stand{tools: testTools, answer: echo}
			s := start(t, Options{Version: "1.2.3", Enabled: off, Analysis: a, Instructions: "Call guide first."}, version)

			init := s.cs.InitializeResult()
			if init.ServerInfo.Name != "acr-setup-studio" || init.ServerInfo.Version != "1.2.3" {
				t.Fatalf("server info %+v", init.ServerInfo)
			}
			if init.Instructions != "Call guide first." {
				t.Fatalf("instructions %q", init.Instructions)
			}
			t.Logf("protocol version answered: %s", init.ProtocolVersion)

			res, err := s.cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Tools) != 2 {
				t.Fatalf("%d tools", len(res.Tools))
			}
			for i, tool := range res.Tools {
				want := testTools[i]
				if tool.Name != want.Name || tool.Description != want.Description {
					t.Fatalf("tool %d: %s %q", i, tool.Name, tool.Description)
				}
				schema, _ := json.Marshal(tool.InputSchema)
				sameJSON(t, string(schema), string(want.Input))
				an := tool.Annotations
				if an == nil || !an.ReadOnlyHint || an.DestructiveHint == nil || *an.DestructiveHint ||
					an.OpenWorldHint == nil || *an.OpenWorldHint {
					t.Fatalf("tool %s annotations %+v", tool.Name, an)
				}
			}
			if a.calls.Load() != 0 {
				t.Fatal("listing called the analysis")
			}
			s.logs.waitFor(t, "started", "1.2.3")
		})
	}
}

// A tool that writes is listed as one that can save over the player's data; the others stay read-only, as before.
func TestAToolThatWritesIsNotReadOnly(t *testing.T) {
	tools := append(append([]Tool{}, testTools...),
		Tool{Name: "save_setup", Description: "Saves a setup.", Input: json.RawMessage(`{"type":"object"}`), Writes: true})
	s := start(t, Options{Enabled: on, Analysis: &stand{tools: tools, answer: echo}}, "")
	res, err := s.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 3 {
		t.Fatalf("%d tools", len(res.Tools))
	}
	for _, tool := range res.Tools {
		got, _ := json.Marshal(tool.Annotations)
		want := `{"destructiveHint":false,"idempotentHint":false,"openWorldHint":false,"readOnlyHint":true}`
		if tool.Name == "save_setup" {
			want = `{"destructiveHint":true,"idempotentHint":false,"openWorldHint":false,"readOnlyHint":false}`
		}
		sameJSON(t, string(got), want)
	}
}

// No argument of a tool that writes reaches the log, not even one shaped like a run file's name.
func TestTheArgumentsOfAToolThatWritesAreNotLogged(t *testing.T) {
	tools := append(append([]Tool{}, testTools...), Tool{Name: "save_setup", Writes: true})
	s := start(t, Options{Enabled: on, Analysis: &stand{tools: tools, answer: echo}}, "")
	call(t, s, "save_setup", `{"name":"Stage.acrdrive","from":"Mine.acrdrive"}`)
	call(t, s, "measure", `{"run":"Stratos.acrdrive"}`)
	s.logs.waitFor(t, "call save_setup took", "answered")
	s.logs.waitFor(t, "calculation save_setup took")
	s.logs.waitFor(t, "call measure (Stratos.acrdrive)")
	if all := s.logs.all(); strings.Contains(all, "Stage.acrdrive") || strings.Contains(all, "Mine.acrdrive") {
		t.Fatalf("an argument of save_setup is in the log:\n%s", all)
	}
}

// Off, the tool that writes is refused as every tool, and the analysis is not asked.
func TestAToolThatWritesIsRefusedWhenOff(t *testing.T) {
	a := &stand{tools: []Tool{{Name: "save_setup", Writes: true}}, answer: echo}
	s := start(t, Options{Enabled: off, Analysis: a}, "")
	res := call(t, s, "save_setup", `{"car":"lancia-stratos","name":"Mine"}`)
	want := `Turn on "Enable MCP" in the menu of ACR Setup Studio Companion, next to the clock.`
	if !res.IsError || textOf(t, res) != want {
		t.Fatalf("error %v, %q", res.IsError, textOf(t, res))
	}
	if a.calls.Load() != 0 {
		t.Fatal("the analysis was asked while off")
	}
}

func TestCall(t *testing.T) {
	a := &stand{tools: testTools, answer: echo}
	s := start(t, Options{Enabled: on, Analysis: a}, "")
	res := call(t, s, "measure", `{"run":"Stratos.acrdrive", "from_s": 10}`)
	if res.IsError {
		t.Fatal("marked as an error")
	}
	sameJSON(t, textOf(t, res), `{"tool":"measure","args":{"from_s":10,"run":"Stratos.acrdrive"}}`)
	s.logs.waitFor(t, "call measure", "Stratos.acrdrive", "answered")
}

func TestOffThenOnWithoutARestart(t *testing.T) {
	var enabled atomic.Bool
	a := &stand{tools: testTools, answer: echo}
	s := start(t, Options{Enabled: enabled.Load, Analysis: a}, "")

	for _, tool := range []string{"list_runs", "measure"} {
		res := call(t, s, tool, `{"run":"x.acrdrive"}`)
		want := `Turn on "Enable MCP" in the menu of ACR Setup Studio Companion, next to the clock.`
		if !res.IsError || textOf(t, res) != want {
			t.Fatalf("%s: error %v, %q", tool, res.IsError, textOf(t, res))
		}
	}
	if a.calls.Load() != 0 {
		t.Fatal("the analysis was called while off")
	}
	s.logs.waitFor(t, "call list_runs", "off")

	enabled.Store(true)
	res := call(t, s, "list_runs", `{}`)
	if res.IsError || a.calls.Load() != 1 {
		t.Fatalf("on: error %v, %d calls", res.IsError, a.calls.Load())
	}
}

func TestStillCalculatingThenTheResult(t *testing.T) {
	release := make(chan struct{})
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		<-release
		return echo(ctx, tool, args)
	}}
	s := start(t, Options{Enabled: on, Analysis: a, Wait: 20 * time.Millisecond}, "")

	res := call(t, s, "measure", `{"run":"a.acrdrive","from_s":1}`)
	if res.IsError || textOf(t, res) != wantStill {
		t.Fatalf("error %v, %q", res.IsError, textOf(t, res))
	}
	s.logs.waitFor(t, "call measure", "still calculating")
	close(release)
	s.logs.waitFor(t, "calculation measure", "answered")

	// the same arguments in another key order and spacing get the kept result at once
	res = call(t, s, "measure", "{ \"from_s\" : 1,\n \"run\": \"a.acrdrive\" }")
	if res.IsError {
		t.Fatal("marked as an error")
	}
	sameJSON(t, textOf(t, res), `{"tool":"measure","args":{"from_s":1,"run":"a.acrdrive"}}`)
	if a.calls.Load() != 1 {
		t.Fatalf("calculated %d times", a.calls.Load())
	}
}

func TestTwoDifferentCallsAtOnce(t *testing.T) {
	arrived := make(chan struct{}, 2)
	both := make(chan struct{})
	var once sync.Once
	var n atomic.Int32
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		arrived <- struct{}{}
		if n.Add(1) == 2 {
			once.Do(func() { close(both) })
		}
		<-both // each waits for the other: they run at the same time
		return echo(ctx, tool, args)
	}}
	s := start(t, Options{Enabled: on, Analysis: a, Wait: 5 * time.Second}, "")

	var wg sync.WaitGroup
	results := make([]*sdk.CallToolResult, 2)
	errs := make([]error, 2)
	for i, args := range []string{`{"run":"a.acrdrive"}`, `{"run":"b.acrdrive"}`} {
		wg.Go(func() { results[i], errs[i] = callCtx(context.Background(), s, "measure", args) })
	}
	wg.Wait()
	for i, name := range []string{"a", "b"} {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		sameJSON(t, textOf(t, results[i]), `{"tool":"measure","args":{"run":"`+name+`.acrdrive"}}`)
	}
}

func TestClientCancelsAndTheWorkStillEnds(t *testing.T) {
	started := make(chan struct{})
	var startedOnce sync.Once
	release := make(chan struct{})
	ctxErr := make(chan error, 2)
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		startedOnce.Do(func() { close(started) })
		<-release
		ctxErr <- ctx.Err()
		return echo(ctx, tool, args)
	}}
	s := start(t, Options{Enabled: on, Analysis: a, Wait: 5 * time.Second}, "")

	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := callCtx(ctx, s, "measure", `{"run":"a.acrdrive"}`)
		errc <- err
	}()
	<-started
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("the client's call: %v", err)
	}
	s.logs.waitFor(t, "call measure", "no answer")

	close(release)
	if err := <-ctxErr; err != nil {
		t.Fatalf("the calculation's context: %v", err)
	}
	s.logs.waitFor(t, "calculation measure", "answered")
	// the cancelled call's result is not kept: the next call calculates again
	res := call(t, s, "measure", `{"run":"a.acrdrive"}`)
	sameJSON(t, textOf(t, res), `{"tool":"measure","args":{"run":"a.acrdrive"}}`)
	if a.calls.Load() != 2 {
		t.Fatalf("calculated %d times, want 2", a.calls.Load())
	}
}

func TestAnalysisErrorPassesAsItIs(t *testing.T) {
	answer := `{"error":"no-run","message":"There is no run called x.acrdrive."}`
	a := &stand{tools: testTools, answer: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(answer), nil
	}}
	s := start(t, Options{Enabled: on, Analysis: a}, "")
	res := call(t, s, "measure", `{"run":"x.acrdrive"}`)
	if !res.IsError || textOf(t, res) != answer {
		t.Fatalf("error %v, %q", res.IsError, textOf(t, res))
	}
	s.logs.waitFor(t, "call measure", "error answer")
}

func TestGoErrorDoesNotReachTheClient(t *testing.T) {
	a := &stand{tools: testTools, answer: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return nil, errors.New(`open C:\Users\Somebody\Documents\acr-recordings\x.acrdrive: Access is denied.`)
	}}
	s := start(t, Options{Enabled: on, Analysis: a}, "")
	res := call(t, s, "measure", `{"run":"x.acrdrive"}`)
	if !res.IsError || textOf(t, res) != wantFailed {
		t.Fatalf("error %v, %q", res.IsError, textOf(t, res))
	}
	s.logs.waitFor(t, "calculation measure", "failed: open [path removed]")
	if all := s.logs.all(); strings.Contains(all, "Somebody") || strings.Contains(all, `\`) {
		t.Fatalf("the log holds a folder:\n%s", all)
	}
}

func TestCutPaths(t *testing.T) {
	const cut = "[path removed]"
	for in, want := range map[string]string{
		`open C:\Users\Some Body\Documents\acr-recordings\x y.acrdrive: Access is denied.`: `open ` + cut,
		`read d:/runs/a.acrdrive: EOF`:                       `read ` + cut,
		`stat C:\: no`:                                       `stat ` + cut,
		`no path here: 1:2, a/b and c\d`:                     `no path here: 1:2, a/b and c\d`,
		`stat C:\Users\Somebody: x`:                          `stat ` + cut,
		`stat C:\Users\Some Body: x`:                         `stat ` + cut,
		`stat C:\Users\some.body: x`:                         `stat ` + cut,
		`open C:\Users\Somebody\Documents\acr-recordings`:    `open ` + cut,
		`open C:/Users/Somebody/Documents: x`:                `open ` + cut,
		`list \\server\share\Somebody\Runs`:                  `list ` + cut,
		`list //server/share/Somebody/Runs: x`:               `list ` + cut,
		`copy C:\a\x.acrdrive C:\Users\Somebody: x`:          `copy ` + cut,
		`escaped "C:\\Users\\Somebody\\x.acrdrive.gz"`:       `escaped "` + cut,
		`see https://example.com/a`:                          `see http` + cut, // "s:/" reads as a drive: one letter more goes
		`load file:///C:/Users/Somebody/site/js/tools.js: x`: `load fil` + cut,
		`error:C:\Users\Somebody\x: x`:                       `error:` + cut,
		`(C:\Users\Somebody)`:                                `(` + cut,
		`'C:\Users\O'Brien\x.acrdrive' failed`:               `'` + cut,
		`stat C:\Users\Somebody failed, see mcp.log`:         `stat ` + cut,
		`open C:\Users\O'Brien: Access is denied.`:           `open ` + cut,
		`in \Users\Somebody\x`:                               `in ` + cut,
		`in /users/somebody`:                                 `in ` + cut,
		`abC:\x`:                                             `ab` + cut,
		// each line on its own
		"first C:\\x\nsecond, no path\n\tC:/Users/Somebody/w/x.go:12 +0x1d\r\nlast": "first " + cut + "\nsecond, no path\n\t" + cut + "\nlast",
	} {
		if got := cutPaths(in); got != want {
			t.Errorf("cutPaths(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogTextOfStructuredErrors(t *testing.T) {
	denied := errors.New("Access is denied.")
	run := `C:\Users\Somebody\Documents\acr-recordings\Stratos 1.acrdrive`
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"run file":       {&fs.PathError{Op: "open", Path: run, Err: denied}, "open Stratos 1.acrdrive: Access is denied."},
		"capitals":       {&fs.PathError{Op: "open", Path: `D:/Runs/A.ACRDRIVE`, Err: denied}, "open A.ACRDRIVE: Access is denied."},
		"other file":     {&fs.PathError{Op: "open", Path: `C:\Users\Somebody\x.json`, Err: denied}, "open a file: Access is denied."},
		"gz is no run":   {&fs.PathError{Op: "open", Path: `C:\Users\Somebody\x.acrdrive.gz`, Err: denied}, "open a file: Access is denied."},
		"a folder":       {&fs.PathError{Op: "stat", Path: `C:\Users\Somebody`, Err: denied}, "stat a file: Access is denied."},
		"wrapped":        {fmt.Errorf("reading the run: %w", &fs.PathError{Op: "read", Path: run, Err: io.ErrUnexpectedEOF}), "reading the run: read Stratos 1.acrdrive: unexpected EOF"},
		"inner path":     {&fs.PathError{Op: "open", Path: run, Err: errors.New(`see C:\Users\Somebody\x`)}, "open Stratos 1.acrdrive: see [path removed]"},
		"link":           {&os.LinkError{Op: "rename", Old: run, New: `C:\Users\Somebody\tmp\x.part`, Err: denied}, "rename Stratos 1.acrdrive a file: Access is denied."},
		"syscall":        {fmt.Errorf("x: %w", os.NewSyscallError("CreateFile", errors.New(`bad C:\Users\Somebody`))), "x: CreateFile: bad [path removed]"},
		"plain text":     {errors.New(`stat C:\Users\Somebody failed, see mcp.log`), "stat [path removed]"},
		"panic of error": {&panicError{value: &fs.PathError{Op: "open", Path: run, Err: denied}}, "panic: open Stratos 1.acrdrive: Access is denied."},
	} {
		if got := logText(c.err); got != c.want {
			t.Errorf("%s: logText = %q, want %q", name, got, c.want)
		}
	}
}

// TestCutPathsNeverLeavesTheUserName puts a user folder into many forms of paths and texts around them, and checks that
// no word of the user name remains.
func TestCutPathsNeverLeavesTheUserName(t *testing.T) {
	type sep struct{ s, name string }
	seps := []sep{{`\`, "backslash"}, {`/`, "slash"}, {`\\`, "doubled backslash"}}
	users := map[string][]string{
		"Somebody": {"somebody"}, "Some Body": {"some", "body"}, "O'Brien": {"brien"}, "some.body": {"some", "body"},
		"Somebody (2)": {"somebody"},
	}
	tails := []string{"", "Documents", "Documents/acr-recordings", "x.acrdrive", "Documents/a b.acrdrive.gz", "AppData/Local/acr"}
	before := []string{"", " ", ":", "=", "(", `"`, "'", "[", "open ", "error:", "path=", "file:///"}
	after := []string{"", ")", `"`, "'", "]", ": x", " is missing", ", next", " failed, see mcp.log", "\n", ")/more"}
	n := 0
	for _, sp := range seps {
		j := func(parts ...string) string { return strings.ReplaceAll(strings.Join(parts, "/"), "/", sp.s) }
		for user, words := range users {
			for _, tail := range tails {
				paths := []string{
					j("C:", "Users", user, tail), j("c:", "Users", user, tail), j("D:", "Users", user, tail),
					j("", "", "server", "share", "Users", user, tail), j("", "", "?", "C:", "Users", user, tail),
					j("", "", "server", "share", user, tail), j("C:", "Data", user, tail), j("", "Users", user, tail),
				}
				for _, path := range paths {
					path = strings.TrimSuffix(path, sp.s) // no tail: the path ends at the user folder
					for _, b := range before {
						for _, a := range after {
							for _, text := range []string{b + path + a, "x " + b + path + a + " y", b + path + a + " " + b + path + a} {
								n++
								got := strings.ToLower(cutPaths(text))
								for _, w := range words {
									if strings.Contains(got, w) {
										t.Fatalf("%s: cutPaths(%q) = %q holds %q", sp.name, text, got, w)
									}
								}
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d texts", n)
}

func TestPanicIsAnErrorAndTheServerGoesOn(t *testing.T) {
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		if tool == "measure" {
			var m []int
			_ = m[3]
		}
		return echo(ctx, tool, args)
	}}
	s := start(t, Options{Enabled: on, Analysis: a}, "")
	res := call(t, s, "measure", `{"run":"x.acrdrive"}`)
	if !res.IsError || textOf(t, res) != wantFailed {
		t.Fatalf("error %v, %q", res.IsError, textOf(t, res))
	}
	s.logs.waitFor(t, "calculation measure", "panic", "index out of range")
	// the stack: function names stay, the build's paths go
	s.logs.waitFor(t, "TestPanicIsAnErrorAndTheServerGoesOn")
	if all := s.logs.all(); strings.Contains(all, ".go:") || strings.Contains(all, ":/") || strings.Contains(all, `:\`) ||
		strings.Contains(all, "0x") {
		t.Fatalf("the log holds a path:\n%s", all)
	}
	res = call(t, s, "list_runs", `{}`)
	if res.IsError {
		t.Fatal("the next call failed")
	}
}

func TestLogHoldsNoArgumentsAndNoFolders(t *testing.T) {
	a := &stand{tools: testTools, answer: echo}
	s := start(t, Options{Enabled: on, Analysis: a}, "")
	call(t, s, "measure", `{"run":"C:\\Users\\Somebody\\Documents\\acr-recordings\\Stratos 2026-12-07.acrdrive","other":"b.ACRDRIVE","note":"secret-word","n":[1,2]}`)
	line := s.logs.waitFor(t, "call measure", "answered")
	if !strings.Contains(line, "Stratos 2026-12-07.acrdrive") || !strings.Contains(line, "b.ACRDRIVE") {
		t.Fatalf("the run file names are missing: %s", line)
	}
	all := s.logs.all()
	for _, bad := range []string{"secret-word", "Somebody", "acr-recordings", `\`, "[1,2]"} {
		if strings.Contains(all, bad) {
			t.Fatalf("the log holds %q:\n%s", bad, all)
		}
	}
}

func TestToolsErrorEndsServe(t *testing.T) {
	l := newLogs()
	a := &stand{err: errors.New("the site's modules did not load")}
	err := Serve(context.Background(), strings.NewReader(""), io.Discard, Options{Enabled: on, Analysis: a, Logf: l.Logf})
	if err == nil {
		t.Fatal("no error")
	}
	l.waitFor(t, "the site's modules did not load")
}

// raw is a server on plain pipes, for what the library's client cannot send.
type raw struct {
	in    *io.PipeWriter
	lines chan string
	done  chan error
	logs  *logs
}

func startRaw(t *testing.T, o Options) *raw {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &raw{in: inW, lines: make(chan string, 100), done: make(chan error, 1), logs: newLogs()}
	o.Logf = r.logs.Logf
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		err := Serve(ctx, inR, outW, o)
		outW.Close()
		r.done <- err
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			r.lines <- sc.Text()
		}
		close(r.lines)
	}()
	t.Cleanup(func() {
		inW.Close()
		cancel()
		outR.Close()
		t.Logf("the log:\n%s", r.logs.all())
	})
	return r
}

func (r *raw) send(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(r.in, line+"\n"); err != nil {
		t.Fatal(err)
	}
	t.Logf("client: %s", line)
}

// read gives the next line on the output, and checks that it is a JSON-RPC message.
func (r *raw) read(t *testing.T) string {
	t.Helper()
	select {
	case line, ok := <-r.lines:
		if !ok {
			t.Fatal("the output closed")
		}
		t.Logf("server: %s", line)
		if _, err := jsonrpc.DecodeMessage([]byte(line)); err != nil && !strings.Contains(line, `"id":null`) {
			t.Fatalf("not a JSON-RPC message: %v", err)
		}
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("no line on the output")
		return ""
	}
}

const initLine = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`

func (r *raw) initialize(t *testing.T) {
	t.Helper()
	r.send(t, initLine)
	if line := r.read(t); !strings.Contains(line, `"acr-setup-studio"`) {
		t.Fatalf("initialize: %s", line)
	}
	r.send(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
}

func TestDamagedLinesOnTheInput(t *testing.T) {
	r := startRaw(t, Options{Enabled: on, Analysis: &stand{tools: testTools, answer: echo}})
	r.send(t, `this is not JSON {`)
	if got := r.read(t); got != `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}` {
		t.Fatalf("got %s", got)
	}
	r.send(t, `{"jsonrpc":"2.0","id":3,"method":5}`)
	if got := r.read(t); got != `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid Request"}}` {
		t.Fatalf("got %s", got)
	}
	r.send(t, `[1]`)
	if got := r.read(t); got != `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid Request"}}` {
		t.Fatalf("got %s", got)
	}
	// without a method a line is shaped like a response, and a response is never answered: the next line read is
	// the answer to initialize
	r.send(t, `{"hello":1}`)
	r.send(t, `{"jsonrpc":"2.0","id":7,"error":{"code":"bad"}}`)
	r.send(t, ``) // an empty line is no message, and gets no answer
	r.initialize(t)
	r.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_runs","arguments":{}}}`)
	if got := r.read(t); !strings.Contains(got, `"id":2`) || !strings.Contains(got, `list_runs`) {
		t.Fatalf("got %s", got)
	}
	r.logs.waitFor(t, "damaged line")
	r.logs.waitFor(t, "a line without a method on the input was skipped")
	r.in.Close()
	select {
	case err := <-r.done:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not end")
	}
}

func TestEndsWithin300msWhileACalculationRuns(t *testing.T) {
	started := make(chan struct{})
	forever := make(chan struct{})
	t.Cleanup(func() { close(forever) })
	a := &stand{tools: testTools, answer: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		close(started)
		<-forever // ignores its context
		return json.RawMessage(`{}`), nil
	}}
	r := startRaw(t, Options{Version: "1.2.3", Enabled: on, Analysis: a})
	r.initialize(t)
	r.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"measure","arguments":{"run":"a.acrdrive"}}}`)
	<-started

	closed := time.Now()
	r.in.Close()
	select {
	case err := <-r.done:
		took := time.Since(closed)
		if took > 300*time.Millisecond {
			t.Fatalf("Serve took %v after the input closed", took)
		}
		t.Logf("Serve ended %v after the input closed", took)
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not end")
	}
	r.logs.waitFor(t, "ended", "input closed")
}

// the server's own texts
const (
	wantStill  = "Still calculating. Call this tool again with the same arguments."
	wantFailed = "The calculation failed. The details are in mcp.log."
)

func TestServerEndCancelsTheCalculation(t *testing.T) {
	started := make(chan struct{})
	ctxErr := make(chan error, 1)
	a := &stand{tools: testTools, answer: func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		ctxErr <- ctx.Err()
		return nil, ctx.Err()
	}}
	inR, inW := io.Pipe()
	defer inW.Close()
	ctx, cancel := context.WithCancel(context.Background())
	l := newLogs()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, inR, io.Discard, Options{Enabled: on, Analysis: a, Logf: l.Logf}) }()
	for _, line := range []string{initLine, `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"measure","arguments":{}}}`} {
		io.WriteString(inW, line+"\n")
	}
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not end")
	}
	select {
	case err := <-ctxErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("the calculation's context: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server's end did not reach the calculation")
	}
	l.waitFor(t, "call measure", "no answer, the server ended")
	l.waitFor(t, "mcp ended: stopped")
}

func TestNilEnabledOrAnalysisIsAnError(t *testing.T) {
	a := &stand{tools: testTools, answer: echo}
	for name, o := range map[string]Options{"Enabled": {Analysis: a}, "Analysis": {Enabled: on}} {
		if err := Serve(context.Background(), strings.NewReader(""), io.Discard, o); err == nil {
			t.Errorf("no error without %s", name)
		}
	}
	if a.calls.Load() != 0 {
		t.Fatal("the analysis was called")
	}
}

func TestOffWhileWaitingKeepsTheResult(t *testing.T) {
	var enabled atomic.Bool
	enabled.Store(true)
	started := make(chan struct{})
	release := make(chan struct{})
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		close(started)
		<-release
		return echo(ctx, tool, args)
	}}
	s := start(t, Options{Enabled: enabled.Load, Analysis: a, Wait: 5 * time.Second}, "")

	out := make(chan *sdk.CallToolResult, 1)
	go func() {
		res, err := callCtx(context.Background(), s, "measure", `{"run":"a.acrdrive"}`)
		if err != nil {
			res = text(err.Error(), true)
		}
		out <- res
	}()
	<-started
	enabled.Store(false) // switched off while the call waits
	close(release)
	res := <-out
	want := `Turn on "Enable MCP" in the menu of ACR Setup Studio Companion, next to the clock.`
	if !res.IsError || textOf(t, res) != want {
		t.Fatalf("error %v, %q", res.IsError, textOf(t, res))
	}

	enabled.Store(true)
	res = call(t, s, "measure", `{"run":"a.acrdrive"}`)
	sameJSON(t, textOf(t, res), `{"tool":"measure","args":{"run":"a.acrdrive"}}`)
	if a.calls.Load() != 1 {
		t.Fatalf("calculated %d times: the result was not kept", a.calls.Load())
	}
}

// list_runs switched off while it waits keeps nothing: when on again it lists anew, with a run saved since.
func TestOffWhileWaitingKeepsNoListOfRuns(t *testing.T) {
	var enabled atomic.Bool
	enabled.Store(true)
	started := make(chan struct{})
	var startedOnce sync.Once
	release := make(chan struct{})
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		startedOnce.Do(func() { close(started) })
		<-release
		return echo(ctx, tool, args)
	}}
	s := start(t, Options{Enabled: enabled.Load, Analysis: a, Wait: 5 * time.Second}, "")

	out := make(chan *sdk.CallToolResult, 1)
	go func() {
		res, err := callCtx(context.Background(), s, "list_runs", `{}`)
		if err != nil {
			res = text(err.Error(), true)
		}
		out <- res
	}()
	<-started
	enabled.Store(false)
	close(release)
	if res := <-out; !res.IsError {
		t.Fatalf("not the off answer: %q", textOf(t, res))
	}
	enabled.Store(true)
	call(t, s, "list_runs", `{}`)
	if a.calls.Load() != 2 {
		t.Fatalf("calculated %d times: the list was kept", a.calls.Load())
	}
}

func TestNoArgumentsReachTheAnalysisAsAnEmptyObject(t *testing.T) {
	got := make(chan string, 1)
	a := &stand{tools: testTools, answer: func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		got <- string(args)
		return json.RawMessage(`{}`), nil
	}}
	r := startRaw(t, Options{Enabled: on, Analysis: a})
	r.initialize(t)
	r.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_runs"}}`)
	r.read(t)
	if args := <-got; args != "{}" {
		t.Fatalf("the analysis got %q", args)
	}
}

// A batch where the session's protocol has none is answered with an error, and the session goes on.
func TestBatchWithoutBatchesInTheProtocol(t *testing.T) {
	for _, version := range []string{"", "2025-06-18", "2025-11-25", "2024-11-05"} {
		t.Run("version "+version, func(t *testing.T) {
			r := startRaw(t, Options{Enabled: on, Analysis: &stand{tools: testTools, answer: echo}})
			batch := `[{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_runs","arguments":{}}}]`
			if version != "" {
				r.send(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+version+
					`","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
				r.read(t)
				r.send(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			} else {
				// before initialize: no protocol yet
				r.send(t, batch)
				if got := r.read(t); got != `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid Request"}}` {
					t.Fatalf("got %s", got)
				}
				r.initialize(t)
			}
			r.send(t, batch)
			if got := r.read(t); got != `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid Request"}}` {
				t.Fatalf("got %s", got)
			}
			r.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_runs","arguments":{}}}`)
			if got := r.read(t); !strings.Contains(got, `"id":2`) || !strings.Contains(got, `list_runs`) {
				t.Fatalf("the session did not go on: %s", got)
			}
			r.logs.waitFor(t, "batch")
		})
	}
}

// On 2025-03-26 a batch is answered as before.
func TestBatchOn20250326(t *testing.T) {
	r := startRaw(t, Options{Enabled: on, Analysis: &stand{tools: testTools, answer: echo}})
	r.send(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if got := r.read(t); !strings.Contains(got, `"2025-03-26"`) {
		t.Fatalf("initialize: %s", got)
	}
	r.send(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	r.send(t, `[{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_runs","arguments":{}}},`+
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"measure","arguments":{"run":"a.acrdrive"}}}]`)
	got := r.readAny(t)
	if !strings.HasPrefix(got, "[") || !strings.Contains(got, `"id":5`) || !strings.Contains(got, `"id":6`) {
		t.Fatalf("got %s", got)
	}
	r.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_runs","arguments":{}}}`)
	if got := r.read(t); !strings.Contains(got, `"id":2`) {
		t.Fatalf("got %s", got)
	}
}

// readAny gives the next line on the output, whatever it is.
func (r *raw) readAny(t *testing.T) string {
	t.Helper()
	select {
	case line, ok := <-r.lines:
		if !ok {
			t.Fatal("the output closed")
		}
		t.Logf("server: %s", line)
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("no line on the output")
		return ""
	}
}

const offEnglish = `Turn on "Enable MCP" in the menu of ACR Setup Studio Companion, next to the clock.`

func TestOffTextNamesTheMenuLine(t *testing.T) {
	var name atomic.Pointer[string]
	set := func(s string) { name.Store(&s) }
	set("Activar MCP")
	a := &stand{tools: testTools, answer: echo}
	s := start(t, Options{Enabled: func() bool { return false }, MenuName: func() string { return *name.Load() }, Analysis: a}, "")

	if got := textOf(t, call(t, s, "list_runs", `{}`)); got != `Turn on "Activar MCP" in the menu of ACR Setup Studio Companion, next to the clock.` {
		t.Errorf("Spanish menu: %q", got)
	}
	// the language changes between two calls: the next call uses the new one
	set("MCPを有効にする")
	if got := textOf(t, call(t, s, "list_runs", `{}`)); got != `Turn on "MCPを有効にする" in the menu of ACR Setup Studio Companion, next to the clock.` {
		t.Errorf("after the change: %q", got)
	}
	set("Enable MCP")
	if got := textOf(t, call(t, s, "list_runs", `{}`)); got != offEnglish {
		t.Errorf("English menu: %q", got)
	}
	if a.calls.Load() != 0 {
		t.Fatal("the analysis was called while off")
	}
}

func TestOffTextWithoutAMenuName(t *testing.T) {
	a := &stand{tools: testTools, answer: echo}
	for name, f := range map[string]func() string{"no function": nil, "empty name": func() string { return "" }} {
		s := start(t, Options{Enabled: func() bool { return false }, MenuName: f, Analysis: a}, "")
		if got := textOf(t, call(t, s, "list_runs", `{}`)); got != offEnglish {
			t.Errorf("%s: %q", name, got)
		}
	}
}
