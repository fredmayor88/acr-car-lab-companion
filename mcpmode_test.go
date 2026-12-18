//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"debug/pe"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/guide"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/settings"
)

// The environment of the test binary started again as the --mcp process: only this test file reads it, so the
// release build has no way to be given other folders.
const (
	childEnv       = "ACR_COMPANION_TEST_MCP_CHILD"
	childAppEnv    = "ACR_COMPANION_TEST_MCP_APP"
	childRunsEnv   = "ACR_COMPANION_TEST_MCP_RUNS"
	childSaveEnv   = "ACR_COMPANION_TEST_MCP_SAVE"
	childBackupEnv = "ACR_COMPANION_TEST_MCP_BACKUPS"
	childArgsEnv   = "ACR_COMPANION_TEST_MCP_ARGS"
	mcpTestTimeout = 2 * time.Minute // only a guard: CI runs -race
)

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" {
		places := mcpPlaces{appDir: os.Getenv(childAppEnv), defaultRuns: os.Getenv(childRunsEnv), saveFile: os.Getenv(childSaveEnv),
			backupDir: os.Getenv(childBackupEnv)}
		os.Exit(serveMCP(os.Stdin, os.Stdout, strings.Fields(os.Getenv(childArgsEnv)), places, siteFiles(), mcpHidden(), mcpWords()))
	}
	os.Exit(m.Run())
}

// layered serves each name from the first of its file systems that has it.
type layered []fs.FS

func (l layered) Open(name string) (fs.File, error) {
	for i, f := range l {
		file, err := f.Open(name)
		if err == nil || i == len(l)-1 || !errors.Is(err, fs.ErrNotExist) {
			return file, err
		}
	}
	return nil, fs.ErrNotExist
}

// madeRunFile is a made-up run file of n records, made by the embedded site's own encodeRun (internal/analysis's
// test module test/maderun.js over the embedded site).
func madeRunFile(t *testing.T, n int) []byte {
	t.Helper()
	e, err := jsengine.New(layered{os.DirFS("internal/analysis/testdata/site"), siteFiles()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Load("made", "test/maderun.js"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer cancel()
	r, err := e.Call(ctx, "made", "runBase64", n, "lancia_stratos")
	if err != nil {
		t.Fatal(err)
	}
	var s string
	json.Unmarshal(r, &s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// mcpChild is the test binary started again as the --mcp process.
type mcpChild struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stdout bytes.Buffer // every line it wrote
	stderr bytes.Buffer
	id     int
}

func startMCPChild(t *testing.T, places mcpPlaces, args string) *mcpChild {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := &mcpChild{t: t}
	c.cmd = exec.Command(exe, "-test.run=^$")
	c.cmd.Env = append(os.Environ(), childEnv+"=1", childAppEnv+"="+places.appDir, childRunsEnv+"="+places.defaultRuns,
		childSaveEnv+"="+places.saveFile, childBackupEnv+"="+places.backupDir, childArgsEnv+"="+args)
	c.cmd.Stderr = &c.stderr
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.out = bufio.NewReaderSize(out, 1<<20)
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if c.cmd.ProcessState == nil {
			c.cmd.Process.Kill()
			c.cmd.Wait()
		}
	})
	return c
}

// request sends a request and gives its result.
func (c *mcpChild) request(method, params string) json.RawMessage {
	c.t.Helper()
	c.id++
	id := c.id
	if _, err := fmt.Fprintf(c.in, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+"\n", id, method, params); err != nil {
		c.t.Fatal(err)
	}
	type response struct {
		ID     *int            `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	got := make(chan response, 1)
	failed := make(chan error, 1)
	go func() {
		for {
			line, err := c.out.ReadString('\n')
			c.stdout.WriteString(line)
			if err != nil {
				failed <- err
				return
			}
			var r response
			if json.Unmarshal([]byte(line), &r) == nil && r.ID != nil && *r.ID == id {
				got <- r
				return
			}
		}
	}()
	select {
	case r := <-got:
		if r.Error != nil {
			c.t.Fatalf("%s: %s", method, r.Error)
		}
		return r.Result
	case err := <-failed:
		c.t.Fatalf("%s: %v (standard error: %s)", method, err, c.stderr.String())
	case <-time.After(mcpTestTimeout):
		c.t.Fatalf("%s: no answer", method)
	}
	return nil
}

// call calls a tool and gives its text and whether it is an error.
func (c *mcpChild) call(tool, args string) (string, bool) {
	c.t.Helper()
	var res struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	r := c.request("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, tool, args))
	if err := json.Unmarshal(r, &res); err != nil || len(res.Content) != 1 {
		c.t.Fatalf("%s: %s", tool, r)
	}
	return res.Content[0].Text, res.IsError
}

// stillCalculating is the MCP server's answer to a call whose calculation runs longer than the call waits (40 s).
const stillCalculating = "Still calculating. Call this tool again with the same arguments."

// nodeAnswers are the site's analysis's answers in Node (internal/analysis/testdata/node/answers.mjs), for the runs it
// wrote into runsDir; ok is false when there is no Node.
func nodeAnswers(t *testing.T, runsDir string) (n struct {
	Questions []struct {
		Tool string          `json:"tool"`
		Args json.RawMessage `json:"args"`
	} `json:"questions"`
	Answers []string `json:"answers"`
}, ok bool) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		return n, false
	}
	site, err := filepath.Abs("site")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, filepath.Join("internal", "analysis", "testdata", "node", "answers.mjs"), site, runsDir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	if err := json.Unmarshal(out, &n); err != nil || len(n.Questions) == 0 || len(n.Questions) != len(n.Answers) {
		t.Fatalf("node's answers: %v %.300s", err, out)
	}
	return n, true
}

func writeSettings(t *testing.T, dir string, s settings.Settings) {
	t.Helper()
	if err := settings.Save(dir, s); err != nil {
		t.Fatal(err)
	}
}

// The process test: the test binary starts itself again and runs serveMCP, the function main runs for --mcp, with
// folders of the test.
func TestMCPProcess(t *testing.T) {
	if exe, err := os.Executable(); err == nil {
		if f, err := pe.Open(exe); err == nil {
			if h, ok := f.OptionalHeader.(*pe.OptionalHeader64); ok {
				t.Logf("the process's subsystem: %d (2: windows GUI, 3: console)", h.Subsystem)
			}
			f.Close()
		}
	}
	base := t.TempDir()
	places := mcpPlaces{
		appDir:      filepath.Join(base, "App"),
		defaultRuns: filepath.Join(base, "Default Runs"),
		saveFile:    filepath.Join(base, "SaveGames", "CarSetupsDataSaveSlot.sav"),
		backupDir:   filepath.Join(base, "Backups"),
	}
	chosen := filepath.Join(base, "Chosen Runs")
	for _, d := range []string{places.defaultRuns, chosen} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run := madeRunFile(t, 40)
	if err := os.WriteFile(filepath.Join(chosen, "Stratos chosen.acrdrive"), run, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(places.defaultRuns, "Stratos default.acrdrive"), run, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chosen, "damaged.acrdrive"), run[:100], 0o644); err != nil {
		t.Fatal(err)
	}
	set := settings.Defaults()
	set.MCP, set.RunsDir = true, chosen
	writeSettings(t, places.appDir, set)

	c := startMCPChild(t, places, "--mcp --nope")
	began := time.Now()
	init := c.request("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`)
	t.Logf("initialize answered %s after the start", time.Since(began))
	var initRes struct {
		Instructions string
		Capabilities struct{ Extensions map[string]any }
	}
	if err := json.Unmarshal(init, &initRes); err != nil || initRes.Instructions != guide.Instructions() ||
		initRes.Capabilities.Extensions["io.modelcontextprotocol/skills"] == nil {
		t.Errorf("initialize: %v %.300s", err, init)
	}
	fmt.Fprintln(c.in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if list := c.request("tools/list", `{}`); !strings.Contains(string(list), `"name":"run_overview"`) || !strings.Contains(string(list), `"name":"guide"`) {
		t.Errorf("tools/list: %s", list)
	}
	// the guide, from Go
	if text, isError := c.call("guide", `{"topic":"grip"}`); isError || !strings.HasPrefix(text, "# Grip and its limits") {
		t.Errorf("guide: %v %.100s", isError, text)
	}
	if list := c.request("skills/list", `{}`); !strings.Contains(string(list), `"uri":"skill://acr-run-analysis/SKILL.md"`) {
		t.Errorf("skills/list: %.300s", list)
	}

	// the runs of the folder the settings name
	if text, isError := c.call("list_runs", `{}`); isError || !strings.Contains(text, `"Stratos chosen.acrdrive"`) || strings.Contains(text, "default") {
		t.Errorf("list_runs: %v %s", isError, text)
	}
	// refused, damaged
	if text, isError := c.call("run_overview", `{"run":"missing.acrdrive"}`); !isError || !strings.Contains(text, `"unknown-run"`) {
		t.Errorf("a missing run: %v %s", isError, text)
	}
	if text, isError := c.call("run_overview", `{"run":"damaged.acrdrive"}`); !isError || !strings.Contains(text, `"not-a-run"`) {
		t.Errorf("a damaged run: %v %s", isError, text)
	}
	// the car's data from the embedded site, and no save file (quick: no physics model; that comes with Node's
	// questions below)
	if text, isError := c.call("setup", `{"car":"lancia-stratos","setup":"Mine"}`); !isError || !strings.Contains(text, `"unknown-setup"`) {
		t.Errorf("a setup of the player's without a save file: %v %.300s", isError, text)
	}

	// the checkbox off while it runs, then on again
	set.MCP, set.Language = false, "en" // the menu's language is the setting's, or Windows' when none: fixed here
	writeSettings(t, places.appDir, set)
	if text, isError := c.call("list_runs", `{}`); !isError || !strings.Contains(text, `Turn on "Enable MCP"`) {
		t.Errorf("off: %v %s", isError, text)
	}
	// the menu line's name in the language the tray uses now: a change of the setting counts at the next call
	set.Language = "es"
	writeSettings(t, places.appDir, set)
	if text, isError := c.call("list_runs", `{}`); !isError || !strings.Contains(text, `Turn on "`+lang.Pick("es", nil).Texts.EnableMCP+`" in the menu`) {
		t.Errorf("off, Spanish menu: %v %s", isError, text)
	}
	set.Language = "en"
	writeSettings(t, places.appDir, set)
	if text, isError := c.call("guide", `{}`); !isError || !strings.Contains(text, `Turn on "Enable MCP"`) {
		t.Errorf("the guide when off: %v %s", isError, text)
	}
	// the default folder when the settings name none
	set.MCP, set.RunsDir = true, ""
	writeSettings(t, places.appDir, set)
	if text, isError := c.call("list_runs", `{}`); isError || !strings.Contains(text, `"Stratos default.acrdrive"`) {
		t.Errorf("the default folder: %v %s", isError, text)
	}
	// a folder that is missing
	set.RunsDir = filepath.Join(base, "gone")
	writeSettings(t, places.appDir, set)
	if text, isError := c.call("list_runs", `{}`); isError || !strings.Contains(text, `"count":0,"runs":[]`) {
		t.Errorf("a missing folder: %v %s", isError, text)
	}
	// every tool of the embedded site, on two made-up runs, with the same JSON as in Node
	nodeRuns := filepath.Join(base, "Node Runs")
	if err := os.MkdirAll(nodeRuns, 0o755); err != nil {
		t.Fatal(err)
	}
	if raceDetector {
		t.Log("-race: the analysis of a run takes minutes; the answers are set against Node's without -race")
	} else if n, ok := nodeAnswers(t, nodeRuns); !ok {
		t.Log("no Node: the answers are not set against Node's")
	} else {
		set.RunsDir = nodeRuns
		writeSettings(t, places.appDir, set)
		for i, q := range n.Questions {
			began := time.Now()
			text, isError := c.call(q.Tool, string(q.Args))
			for text == stillCalculating && time.Since(began) < mcpTestTimeout {
				text, isError = c.call(q.Tool, string(q.Args))
			}
			t.Logf("%s: %s", q.Tool, time.Since(began).Round(time.Millisecond))
			if q.Tool == "save_setup" {
				// Node's host has no writeSave; this process has a save folder, without a save file in it
				if _, err := os.Stat(places.saveFile); !isError || !errors.Is(err, fs.ErrNotExist) ||
					!strings.HasPrefix(text, `{"error":"no-save",`) {
					t.Errorf("save_setup without a save file: isError %v, %s (%v)", isError, text, err)
				}
				continue
			}
			if isError != strings.HasPrefix(n.Answers[i], `{"error":`) || text != n.Answers[i] {
				t.Errorf("%s %s: isError %v\n   app: %.600s\n  node: %.600s", q.Tool, q.Args, isError, text, n.Answers[i])
			}
		}
	}

	// it ends when its input closes
	c.in.Close()
	ended := make(chan error, 1)
	go func() {
		rest, _ := io.ReadAll(c.out)
		c.stdout.Write(rest)
		ended <- c.cmd.Wait()
	}()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("the process ended with %v", err)
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("the process did not end after its input closed")
	}

	// nothing but MCP messages on standard output, nothing on standard error
	for _, line := range strings.Split(strings.TrimSuffix(c.stdout.String(), "\n"), "\n") {
		var m struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if json.Unmarshal([]byte(line), &m) != nil || m.JSONRPC != "2.0" {
			t.Errorf("standard output holds %q", line)
		}
	}
	if c.stderr.Len() > 0 {
		t.Errorf("standard error: %s", c.stderr.String())
	}

	// the log: beside the settings, with the ignored argument, and no folder or user name
	log, err := os.ReadFile(filepath.Join(places.appDir, "mcp.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"mcp started", "1 other argument was ignored", "mcp ended: the input closed"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("mcp.log has no %q:\n%s", want, log)
		}
	}
	if _, err := os.Stat(filepath.Join(places.appDir, "companion.log")); err == nil {
		t.Error("--mcp wrote the app's own log")
	}
	all := strings.ToLower(c.stdout.String() + string(log))
	// the temporary folder's own name (TestMCPProcess<number>), the folders made in it, the user's name and profile folder
	for _, private := range []string{filepath.Base(filepath.Dir(base)), "Default Runs", "Chosen Runs", "Node Runs", "SaveGames", base,
		os.Getenv("USERNAME"), filepath.Base(os.Getenv("USERPROFILE"))} {
		if len(private) > 2 && strings.Contains(all, strings.ToLower(private)) {
			t.Errorf("%q is in the output or the log:\n%s\n%s", private, c.stdout.String(), log)
		}
	}
}

// The --mcp process writes the save through a Store on the save's folder and the app's backups folder, with the game
// check; without either folder it has no Store, so the site answers that it cannot save.
func TestMCPHostWritesWithTheTrayAppsFolders(t *testing.T) {
	base := t.TempDir()
	p := mcpPlaces{saveFile: filepath.Join(base, "SaveGames", "CarSetupsDataSaveSlot.sav"), backupDir: filepath.Join(base, "Backups")}
	h := mcpHost(p, func() string { return "" })
	if h.Store == nil || h.GameRunning == nil {
		t.Fatalf("no store or no game check: %+v", h)
	}
	if h.SaveFile != p.saveFile || h.Store.SaveDir != filepath.Join(base, "SaveGames") || h.Store.BackupDir != p.backupDir || h.Store.Now == nil {
		t.Fatalf("store %+v, save file %q", h.Store, h.SaveFile)
	}
	for _, q := range []mcpPlaces{{saveFile: p.saveFile}, {backupDir: p.backupDir}, {}} {
		if h := mcpHost(q, func() string { return "" }); h.Store != nil {
			t.Errorf("%+v: a store", q)
		}
	}
	// the runs folder: the setting's, else the default
	h = mcpHost(mcpPlaces{defaultRuns: "D"}, func() string { return "" })
	if got := h.RunsDir(); got != "D" {
		t.Errorf("runs folder %q", got)
	}
	if got := mcpHost(mcpPlaces{defaultRuns: "D"}, func() string { return "C" }).RunsDir(); got != "C" {
		t.Errorf("runs folder %q", got)
	}
}

func TestWantsMCP(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"--mcp"}, true},
		{[]string{"-mcp"}, true},
		{[]string{"--dev", "--mcp", "--nope"}, true},
		{[]string{"--help", "-mcp"}, true},
		{[]string{"--mcp=true"}, false},
		{[]string{"mcp"}, false},
		{[]string{"--MCP"}, false},
		{[]string{"--dev"}, false},
	} {
		if got := wantsMCP(c.args); got != c.want {
			t.Errorf("wantsMCP(%q) = %v", c.args, got)
		}
	}
}

func TestIgnoredArgsText(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--mcp"}, ""},
		{[]string{"--mcp", "-mcp"}, ""},
		{[]string{"--mcp", "--nope"}, "1 other argument was ignored"},
		{[]string{"--dev", "--mcp", `C:\Users\Somebody`}, "2 other arguments were ignored"},
	} {
		if got := ignoredArgsText(c.args); got != c.want {
			t.Errorf("ignoredArgsText(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestUserWords(t *testing.T) {
	got := userWords("somebody", `C:\Users\Some Body`)
	want := map[string]string{"somebody": "%USERNAME%", "Some Body": "%USERNAME%"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := userWords("", ""); len(got) != 0 {
		t.Errorf("empty names: %q", got)
	}
	// the real ones: the folders of the app log, and the user name and the profile folder's name as words
	t.Setenv("USERNAME", "Somebody")
	t.Setenv("USERPROFILE", `C:\Users\somebody.else`)
	if got := mcpHidden(); got[`C:\Users\somebody.else`] != "%USERPROFILE%" || got["Somebody"] != "" {
		t.Errorf("mcpHidden() = %q", got)
	}
	if got := mcpWords(); !reflect.DeepEqual(got, map[string]string{"Somebody": "%USERNAME%", "somebody.else": "%USERNAME%"}) {
		t.Errorf("mcpWords() = %q", got)
	}
}

// A client that closes the input and no longer reads the output: the process ends at most 5 s after the input closed,
// even with an answer it cannot write.
func TestMCPEndsWhenTheOutputIsNotRead(t *testing.T) {
	base := t.TempDir()
	places := mcpPlaces{appDir: filepath.Join(base, "App"), defaultRuns: filepath.Join(base, "Runs")}
	set := settings.Defaults()
	set.MCP = true
	writeSettings(t, places.appDir, set)
	c := startMCPChild(t, places, "--mcp")
	c.request("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`)
	fmt.Fprintf(c.in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	// each answer is about 25 KB: far more than the pipe holds, and nothing reads them
	for id := 100; id < 140; id++ {
		if _, err := fmt.Fprintf(c.in, `{"jsonrpc":"2.0","id":%d,"method":"tools/list","params":{}}`+"\n", id); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(500 * time.Millisecond) // the answers fill the pipe
	closed := time.Now()
	c.in.Close()
	done := make(chan error, 1)
	go func() { done <- c.cmd.Wait() }()
	select {
	case err := <-done:
		took := time.Since(closed)
		t.Logf("the process ended %s after the input closed: %v", took.Round(time.Millisecond), err)
		if took > 8*time.Second {
			t.Errorf("it took %s, want at most 5 s and the start of a process", took)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the process did not end within 30 s after the input closed")
	}
	log, err := os.ReadFile(filepath.Join(places.appDir, "mcp.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "mcp ended: the output was not read") {
		t.Errorf("mcp.log:\n%s", log)
	}
}
