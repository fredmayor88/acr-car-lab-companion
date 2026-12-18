package analysis

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/mcp"
)

// guard is only a guard against a test that hangs: CI runs -race, which is slow.
const guard = 2 * time.Minute

// standIn is the site from the submodule with the stand-in js/analysis/tools.js and test/maderun.js over it.
func standIn() fs.FS { return layers{os.DirFS("testdata/site"), os.DirFS("../../site")} }

var (
	madeMu   sync.Mutex
	madeRuns = map[string][]byte{}
)

// madeRun is a made-up run file of n records of the car carModel, made by the site's own encodeRun.
func madeRun(t *testing.T, n int, carModel string) []byte {
	t.Helper()
	madeMu.Lock()
	defer madeMu.Unlock()
	key := fmt.Sprint(n, carModel)
	if b, ok := madeRuns[key]; ok {
		return b
	}
	e, err := jsengine.New(standIn())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Load("made", "test/maderun.js"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	r, err := e.Call(ctx, "made", "runBase64", n, carModel)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	madeRuns[key] = b
	return b
}

// fakeSave is a file that passes bridge.CheckSave: it is not a real save of the game.
var fakeSave = []byte("GVAS\x00\x00 a made-up file for the test CarSetupsSaveGameData\x00 end")

// logs collects log lines.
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

// waitFor waits for a line holding part.
func (l *logs) waitFor(t *testing.T, part string) {
	t.Helper()
	timeout := time.After(guard)
	for {
		l.mu.Lock()
		changed := l.changed
		for _, line := range l.lines {
			if strings.Contains(line, part) {
				l.mu.Unlock()
				return
			}
		}
		l.mu.Unlock()
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("no log line with %q in:\n%s", part, l.all())
		}
	}
}

// world is an analysis over temporary folders, served by mcp.Serve on pipes.
type world struct {
	t        *testing.T
	runsDir  atomic.Value // string
	save     string
	enabled  atomic.Bool
	a        *Analysis
	logs     *logs
	in       *io.PipeWriter
	out      *bufio.Reader
	served   chan error
	nextID   int
	received strings.Builder // everything the server wrote
}

func newWorld(t *testing.T, change func(h *Host)) *world {
	t.Helper()
	return newWorldOf(t, standIn(), change, 0)
}

// newWorldOf is newWorld with the site's files given, and how long a call waits for its calculation (0: the server's
// own 40 s).
func newWorldOf(t *testing.T, files fs.FS, change func(h *Host), wait time.Duration) *world {
	t.Helper()
	return newWorldWith(t, files, change, wait, nil)
}

// newWorldWith is newWorldOf with prepare called on the analysis before it is served (the engine starts then).
func newWorldWith(t *testing.T, files fs.FS, change func(h *Host), wait time.Duration, prepare func(*Analysis)) *world {
	t.Helper()
	w := &world{t: t, logs: newLogs(), served: make(chan error, 1)}
	base := t.TempDir()
	w.runsDir.Store(filepath.Join(base, "Runs"))
	if err := os.MkdirAll(w.runsDir.Load().(string), 0o755); err != nil {
		t.Fatal(err)
	}
	w.save = filepath.Join(base, "SaveGames", "CarSetupsDataSaveSlot.sav")
	w.enabled.Store(true)
	h := Host{RunsDir: func() string { return w.runsDir.Load().(string) }, SaveFile: w.save}
	if change != nil {
		change(&h)
	}
	a, err := New(files, h, w.logs.Logf)
	if err != nil {
		t.Fatal(err)
	}
	w.a = a
	if prepare != nil {
		prepare(a)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	w.in, w.out = inW, bufio.NewReaderSize(outR, 1<<20)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		w.served <- mcp.Serve(ctx, inR, outW, mcp.Options{Version: "test", Enabled: w.enabled.Load, Analysis: a, Logf: w.logs.Logf, Wait: wait})
		outW.Close()
	}()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-w.served:
		case <-time.After(guard):
			t.Error("Serve did not end")
		}
		cancel()
		a.Close()
	})
	w.request("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`)
	w.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return w
}

func (w *world) send(line string) {
	w.t.Helper()
	if _, err := io.WriteString(w.in, line+"\n"); err != nil {
		w.t.Fatal(err)
	}
}

// request sends a request and gives its result (or fails the test on an error response).
func (w *world) request(method, params string) json.RawMessage {
	w.t.Helper()
	return w.response(method, w.sendRequest(method, params))
}

// sendRequest sends a request and gives its id, without waiting for the answer.
func (w *world) sendRequest(method, params string) int {
	w.t.Helper()
	w.nextID++
	w.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, w.nextID, method, params))
	return w.nextID
}

// response reads the output up to the response to request id, skipping all else, and gives its result (or fails the
// test on an error response).
func (w *world) response(method string, id int) json.RawMessage {
	w.t.Helper()
	type response struct {
		ID     *int            `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	lines := make(chan string, 1)
	failed := make(chan error, 1)
	go func() {
		for {
			line, err := w.out.ReadString('\n')
			if err != nil {
				failed <- err
				return
			}
			w.received.WriteString(line)
			var r response
			if json.Unmarshal([]byte(line), &r) == nil && r.ID != nil && *r.ID == id {
				lines <- line
				return
			}
		}
	}()
	select {
	case line := <-lines:
		var r response
		json.Unmarshal([]byte(line), &r)
		if r.Error != nil {
			w.t.Fatalf("%s: %s", method, r.Error)
		}
		return r.Result
	case err := <-failed:
		w.t.Fatalf("%s: %v", method, err)
	case <-time.After(guard):
		w.t.Fatalf("%s: no answer", method)
	}
	return nil
}

// call calls a tool and gives the text of its answer and whether it is an error.
func (w *world) call(tool, args string) (string, bool) {
	w.t.Helper()
	return w.answer(tool, w.request("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, tool, args)))
}

// sendCall calls a tool without waiting for the answer, and gives the request's id: answerOf gives the answer.
func (w *world) sendCall(tool, args string) int {
	w.t.Helper()
	return w.sendRequest("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, tool, args))
}

// answerOf is call's answer to the request sendCall gave id of.
func (w *world) answerOf(tool string, id int) (string, bool) {
	w.t.Helper()
	return w.answer(tool, w.response("tools/call", id))
}

// answer gives the text of a tool's result and whether it is an error.
func (w *world) answer(tool string, r json.RawMessage) (string, bool) {
	w.t.Helper()
	var res struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := json.Unmarshal(r, &res); err != nil || len(res.Content) != 1 {
		w.t.Fatalf("%s: %s", tool, r)
	}
	return res.Content[0].Text, res.IsError
}

// callJSON is call for an answer that is JSON.
func (w *world) callJSON(tool, args string, wantError bool, v any) {
	w.t.Helper()
	text, isError := w.call(tool, args)
	if isError != wantError {
		w.t.Fatalf("%s %s: isError %v: %s", tool, args, isError, text)
	}
	if err := json.Unmarshal([]byte(text), v); err != nil {
		w.t.Fatalf("%s %s: %v: %s", tool, args, err, text)
	}
}

func (w *world) writeRun(name string, b []byte, modified time.Time) {
	w.t.Helper()
	p := filepath.Join(w.runsDir.Load().(string), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Chtimes(p, modified, modified); err != nil {
		w.t.Fatal(err)
	}
}

type refused struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func TestThroughTheServer(t *testing.T) {
	w := newWorld(t, nil)
	runsDir := w.runsDir.Load().(string) // the folder that held the runs; the test empties the setting later

	// the list, from the stand-in's TOOLS
	var list struct {
		Tools []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(w.request("tools/list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range list.Tools {
		names = append(names, x.Name)
	}
	if got := strings.Join(names, " "); got != "car count exit fail hog hogFreed hogQuiet list_runs logsOOM run_info save_info spin throws write_save" { // the library sorts them
		t.Errorf("tools: %s", got)
	}
	if !strings.Contains(string(list.Tools[9].InputSchema), `"required":["run"]`) {
		t.Errorf("run_info's input: %s", list.Tools[9].InputSchema)
	}

	// two runs, newest first, and a file that is no run file by its name
	older, newer := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC), time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	stratos := madeRun(t, 40, "lancia_stratos")
	w.writeRun("Stratos Loutraki.acrdrive", stratos, newer)
	w.writeRun("older ñ run.acrdrive", madeRun(t, 30, "Skoda Fabia RS Rally2"), older)
	w.writeRun("notes.txt", []byte("x"), newer)
	var runsList struct {
		Runs []struct {
			Name     string `json:"name"`
			Size     int64  `json:"size"`
			Modified int64  `json:"modified"`
		} `json:"runs"`
	}
	w.callJSON("list_runs", `{}`, false, &runsList)
	if len(runsList.Runs) != 2 || runsList.Runs[0].Name != "Stratos Loutraki.acrdrive" || runsList.Runs[1].Name != "older ñ run.acrdrive" ||
		runsList.Runs[0].Size != int64(len(stratos)) || runsList.Runs[0].Modified != newer.UnixMilli() || runsList.Runs[1].Modified != older.UnixMilli() {
		t.Errorf("list_runs: %+v", runsList)
	}

	// a question that reads a run
	var info struct {
		Run, CarModel, Track string
		Records, Bytes       int
	}
	w.callJSON("run_info", `{"run":"Stratos Loutraki.acrdrive"}`, false, &info)
	if info.Run != "Stratos Loutraki.acrdrive" || info.CarModel != "lancia_stratos" || info.Records != 40 || info.Bytes != len(stratos) {
		t.Errorf("run_info: %+v", info)
	}

	// refused: no such run, a name that is no run file's, a name that would leave the folder
	for _, name := range []string{"missing.acrdrive", "notes.txt", `..\Runs\Stratos Loutraki.acrdrive`, "../x.acrdrive", "C:/Windows/win.ini"} {
		var r refused
		args, _ := json.Marshal(map[string]string{"run": name})
		w.callJSON("run_info", string(args), true, &r)
		if r.Error != "unknown-run" {
			t.Errorf("run_info %q: %+v", name, r)
		}
	}

	// a damaged run file
	w.writeRun("damaged.acrdrive", stratos[:len(stratos)/2], older)
	var r refused
	w.callJSON("run_info", `{"run":"damaged.acrdrive"}`, true, &r)
	if r.Error != "not-a-run" {
		t.Errorf("damaged: %+v", r)
	}
	w.writeRun("empty.acrdrive", nil, older)
	w.callJSON("run_info", `{"run":"empty.acrdrive"}`, true, &r)
	if r.Error != "not-a-run" {
		t.Errorf("empty: %+v", r)
	}

	// the save file: missing, then there, then not a save file
	var save struct {
		Bytes *int
		Head  *string
	}
	w.callJSON("save_info", `{}`, false, &save)
	if save.Bytes != nil {
		t.Errorf("no save file: %+v", save)
	}
	if err := os.MkdirAll(filepath.Dir(w.save), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.save, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}
	w.callJSON("save_info", `{}`, false, &save)
	if save.Bytes == nil || *save.Bytes != len(fakeSave) || *save.Head != "GVAS" {
		t.Errorf("the save file: %+v", save)
	}
	if err := os.WriteFile(w.save, []byte("not a save"), 0o644); err != nil {
		t.Fatal(err)
	}
	save.Bytes = nil
	w.callJSON("save_info", `{}`, false, &save)
	if save.Bytes != nil {
		t.Errorf("a file that is no setups save: %+v", save)
	}

	// car data from the site's files
	var car struct {
		Slug, DataSlug, GameSlug string
		GearingSlug              *string
		Known                    bool
		Cars                     int
		Setups                   []string
	}
	w.callJSON("car", `{"slug":"lancia-stratos"}`, false, &car)
	if !car.Known || car.DataSlug != "lancia-stratos" || car.GameSlug != "lancia-stratos" || car.GearingSlug == nil ||
		*car.GearingSlug != "lancia-stratos" || car.Cars < 20 || len(car.Setups) == 0 {
		t.Errorf("car: %+v", car)
	}
	for _, slug := range []string{"no-such-car", "../setups-data/lancia-stratos", "replay-cars", "lancia-stratos.game", ""} {
		car.Known, car.Setups = true, []string{"x"}
		args, _ := json.Marshal(map[string]string{"slug": slug})
		w.callJSON("car", string(args), false, &car)
		if car.Known || car.Setups != nil {
			t.Errorf("car %q: %+v", slug, car)
		}
	}

	// the checkbox off, then on again
	w.enabled.Store(false)
	if text, isError := w.call("list_runs", `{}`); !isError || !strings.Contains(text, "Enable MCP") {
		t.Errorf("off: %v %s", isError, text)
	}
	w.enabled.Store(true)

	// a runs folder that is missing
	w.runsDir.Store(filepath.Join(t.TempDir(), "gone", "Runs"))
	w.callJSON("list_runs", `{}`, false, &runsList)
	if len(runsList.Runs) != 0 {
		t.Errorf("a missing folder: %+v", runsList)
	}
	w.callJSON("run_info", `{"run":"Stratos Loutraki.acrdrive"}`, true, &r)
	if r.Error != "unknown-run" {
		t.Errorf("a missing folder: %+v", r)
	}
	// no runs folder at all
	w.runsDir.Store("")
	w.callJSON("list_runs", `{}`, false, &runsList)
	if len(runsList.Runs) != 0 {
		t.Errorf("no folder: %+v", runsList)
	}

	// an error inside the analysis: its own answer; the details in the log, without the path
	w.callJSON("fail", `{}`, true, &r)
	if r.Error != "internal" {
		t.Errorf("fail: %+v", r)
	}
	w.logs.waitFor(t, "fail failed")
	// an error from JavaScript that reaches Go: one fixed sentence
	if text, isError := w.call("throws", `{}`); !isError || text != "The calculation failed. The details are in mcp.log." {
		t.Errorf("throws: %v %s", isError, text)
	}
	w.logs.waitFor(t, "the stand-in broke its rule")

	all := w.received.String() + "\n" + w.logs.all()
	if strings.Contains(all, "Somebody") || strings.Contains(all, `C:\`) {
		t.Errorf("a path reached the output or the log:\n%s", all)
	}
	noPrivateText(t, all, runsDir, filepath.Dir(w.save))
}

// noPrivateText fails when text holds a folder's name (any part of the temporary folders) or the user's name.
func noPrivateText(t *testing.T, text string, dirs ...string) {
	t.Helper()
	low := strings.ToLower(text)
	for _, d := range dirs {
		for _, part := range strings.FieldsFunc(d, func(r rune) bool { return r == '\\' || r == '/' || r == ':' }) {
			if len(part) > 3 && part != "Runs" && part != "SaveGames" && strings.Contains(low, strings.ToLower(part)) {
				t.Errorf("%q (of a folder) is in:\n%s", part, text)
			}
		}
	}
	for _, v := range []string{"USERNAME", "USERPROFILE"} {
		if s := os.Getenv(v); s != "" {
			name := strings.ToLower(filepath.Base(s))
			if strings.Contains(low, name) {
				t.Errorf("%s's %q is in:\n%s", v, name, text)
			}
		}
	}
}

func TestTheRunsFolderIsAskedAtEveryQuestion(t *testing.T) {
	asked := atomic.Int32{}
	dirs := []string{t.TempDir(), t.TempDir()}
	w := newWorld(t, func(h *Host) {
		h.RunsDir = func() string { return dirs[(asked.Add(1)-1)%2] }
	})
	if err := os.WriteFile(filepath.Join(dirs[1], "b.acrdrive"), madeRun(t, 20, "x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var list struct{ Runs []struct{ Name string } }
	w.callJSON("list_runs", `{}`, false, &list)
	first := len(list.Runs)
	w.callJSON("list_runs", `{}`, false, &list)
	if first+len(list.Runs) != 1 || asked.Load() != 2 {
		t.Errorf("asked %d times, runs %d then %d", asked.Load(), first, len(list.Runs))
	}
}

func TestARunOverTheSizeLimitIsNotRead(t *testing.T) {
	w := newWorld(t, func(h *Host) { h.MaxRunBytes = 100 })
	w.writeRun("big.acrdrive", madeRun(t, 20, "x"), time.Now())
	var r refused
	w.callJSON("run_info", `{"run":"big.acrdrive"}`, true, &r)
	if r.Error != "internal" {
		t.Errorf("too large: %+v", r)
	}
	w.logs.waitFor(t, "too large")
	noPrivateText(t, w.logs.all(), w.runsDir.Load().(string))
}

func TestNewStartsNoEngineAndToolsIsQuick(t *testing.T) {
	a, err := New(standIn(), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.eng != nil {
		t.Fatal("New started the engine")
	}
	began := time.Now()
	tools, err := a.Tools()
	took := time.Since(began)
	if err != nil || len(tools) != 14 || tools[0].Name != "list_runs" || tools[0].Description == "" || !json.Valid(tools[0].Input) {
		t.Fatalf("Tools: %+v %v", tools, err)
	}
	for _, tool := range tools {
		if tool.Writes != (tool.Name == "write_save") {
			t.Errorf("%s: Writes %v", tool.Name, tool.Writes)
		}
	}
	t.Logf("Tools() with a new engine took %s", took)
	began = time.Now()
	if _, err := a.Tools(); err != nil {
		t.Fatal(err)
	}
	t.Logf("Tools() again took %s", time.Since(began))
}

// without is a file system without the files under one folder.
type without struct {
	fs.FS
	folder string
}

func (w without) Open(name string) (fs.File, error) {
	if strings.HasPrefix(name, w.folder+"/") {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return w.FS.Open(name)
}

func TestToolsFailsWithoutTheSiteAnalysis(t *testing.T) {
	a, err := New(without{os.DirFS("../../site"), "js/analysis"}, Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Tools(); err == nil {
		t.Fatal("no error without tools.js")
	}
}

func TestAnEngineThatClosedItselfIsMadeAgain(t *testing.T) {
	a, err := New(standIn(), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.testHosts = map[string]jsengine.HostFunc{"testExit": func([]json.RawMessage) (any, error) {
		runtime.Goexit() // closes the engine, as a panic in the engine does
		return nil, nil
	}}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	ask := func(tool string) (string, error) {
		r, err := a.Answer(ctx, tool, json.RawMessage(`{}`))
		return string(r), err
	}
	if got, err := ask("count"); err != nil || got != `{"calls":1}` {
		t.Fatalf("count: %s %v", got, err)
	}
	if got, err := ask("exit"); err == nil {
		t.Fatalf("exit: %s", got)
	}
	if got, err := ask("count"); err != nil || got != `{"calls":1}` {
		t.Errorf("after the engine closed itself: %s %v (want a new engine)", got, err)
	}
	if got, err := ask("count"); err != nil || got != `{"calls":2}` {
		t.Errorf("the new engine is kept: %s %v", got, err)
	}
}

func TestOnlyTheServersEndCancels(t *testing.T) {
	l := newLogs()
	a, err := New(standIn(), Host{}, l.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	if r, err := a.Answer(ctx, "count", json.RawMessage(`{}`)); err != nil || string(r) != `{"calls":1}` {
		t.Fatalf("count: %s %v", r, err)
	}
	// the server's context ends while a calculation runs: the calculation ends at once
	end, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := a.Answer(end, "spin", json.RawMessage(`{}`))
		done <- err
	}()
	l.waitFor(t, "spinning")
	stop()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("spin: %v", err)
		}
	case <-time.After(guard):
		t.Fatal("the cancelled calculation did not end")
	}
	// the engine started again with the modules: their state is new, and questions are answered
	if r, err := a.Answer(ctx, "count", json.RawMessage(`{}`)); err != nil || string(r) != `{"calls":1}` {
		t.Errorf("after the cancel: %s %v", r, err)
	}
}

func TestClosedAnalysisRefuses(t *testing.T) {
	a, err := New(standIn(), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Tools(); err != nil {
		t.Fatal(err)
	}
	a.Close()
	a.Close()
	if _, err := a.Answer(context.Background(), "count", json.RawMessage(`{}`)); err == nil {
		t.Error("an answer after Close")
	}
}

func TestTheSaveFileIsOpenedSharedForReadingOnly(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "CarSetupsDataSaveSlot.sav")
	if err := os.WriteFile(p, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := openShared(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// While it is open, a writer that shares reading can write it (os.WriteFile shares reading and writing), and it can
	// be renamed away and deleted (os.Open would refuse those two). For the milliseconds of a read, renaming another file
	// over it and opening it without sharing fail (open_windows_test.go). How the game saves it is not known.
	if err := os.WriteFile(p, append([]byte{}, fakeSave...), 0o644); err != nil {
		t.Errorf("writing while it is open: %v", err)
	}
	moved := filepath.Join(dir, "moved.sav")
	if err := os.Rename(p, moved); err != nil {
		t.Errorf("renaming while it is open: %v", err)
	}
	if err := os.Remove(moved); err != nil {
		t.Errorf("deleting while it is open: %v", err)
	}
	if _, err := f.Write([]byte("x")); err == nil {
		t.Error("the handle can write")
	}
	if _, err := openShared(filepath.Join(dir, "missing.sav")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestSaveBytes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "CarSetupsDataSaveSlot.sav")
	a, err := New(standIn(), Host{SaveFile: p}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if b := a.saveBytes(); b != nil {
		t.Errorf("missing: %d bytes", len(b))
	}
	os.WriteFile(p, fakeSave, 0o644)
	if b := a.saveBytes(); string(b) != string(fakeSave) {
		t.Errorf("there: %q", b)
	}
	big := append(append([]byte{}, fakeSave...), make([]byte, 16<<20)...)
	os.WriteFile(p, big, 0o644)
	if b := a.saveBytes(); b != nil {
		t.Errorf("too large: %d bytes", len(b))
	}
	os.Remove(p)
	os.Mkdir(p, 0o755) // a folder where the file should be
	if b := a.saveBytes(); b != nil {
		t.Errorf("a folder: %d bytes", len(b))
	}
}

// The save file is opened only when its time or size changed since it was last read: a writer that opens it without
// sharing would fail while it is read.
func TestTheSaveIsReadOnlyWhenItChanged(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "CarSetupsDataSaveSlot.sav")
	a, err := New(standIn(), Host{SaveFile: p}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var opened int
	a.open = func(name string) (*os.File, error) { opened++; return openShared(name) }
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return at.Add(time.Hour) } // long after every file time below
	write := func(b []byte, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, want []byte, wantOpened int) {
		t.Helper()
		if got := a.saveBytes(); string(got) != string(want) || (got == nil) != (want == nil) {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
		if opened != wantOpened {
			t.Errorf("%s: opened %d times, want %d", what, opened, wantOpened)
		}
	}
	check("missing", nil, 0)
	write(fakeSave, at)
	check("there", fakeSave, 1)
	check("again", fakeSave, 1)
	check("and again", fakeSave, 1)
	other := append([]byte{}, fakeSave...)
	other[5] = 'x'
	write(other, at.Add(time.Second)) // same size, newer
	check("same size, another time", other, 2)
	check("same size, another time, again", other, 2)
	longer := append(append([]byte{}, fakeSave...), 'y')
	write(longer, at.Add(time.Second)) // same time, another size
	check("another size", longer, 3)
	write([]byte("not a save"), at.Add(2*time.Second))
	check("no setups save", nil, 4)
	check("no setups save, again", nil, 4)
	write(append(append([]byte{}, fakeSave...), make([]byte, 16<<20)...), at.Add(3*time.Second))
	check("too large: not opened", nil, 4)
	os.Remove(p)
	check("removed", nil, 4)
	write(fakeSave, at) // back with the time and size it had at first
	check("back", fakeSave, 5)
}

// carData gives the car's gearing data (data/<slug>.json) beside its setups data, or null for gearing when the site
// has none for the car.
func TestCarDataGearing(t *testing.T) {
	files := fstest.MapFS{
		"setups-data/a.json":      {Data: []byte(`{"slug":"a","setups":[{"name":"x"}]}`)},
		"setups-data/a.game.json": {Data: []byte(`{"slug":"a"}`)},
		"data/a.json":             {Data: []byte(`{"slug":"a","gear_sets":[]}`)},
		"setups-data/b.json":      {Data: []byte(`{"slug":"b","setups":[]}`)},
		"setups-data/b.game.json": {Data: []byte(`{"slug":"b"}`)},
		"data/c.json":             {Data: []byte(`{"slug":"c"}`)},
		"setups-data/d.json":      {Data: []byte(`{"slug":"d","setups":[]}`)},
		"setups-data/d.game.json": {Data: []byte(`{"slug":"d"}`)},
		"data/d.json":             {Data: []byte(`{`)},
	}
	a, err := New(files, Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, c := range []struct{ slug, want string }{
		{"a", `{"data":{"slug":"a","setups":[{"name":"x"}]},"game":{"slug":"a"},"gearing":{"slug":"a","gear_sets":[]}}`},
		{"b", `{"data":{"slug":"b","setups":[]},"game":{"slug":"b"},"gearing":null}`},
		{"c", "null"},
		{"../data/a", "null"},
	} {
		v, err := a.hostCarData([]json.RawMessage{json.RawMessage(strconv.Quote(c.slug))})
		got, _ := json.Marshal(v)
		if err != nil || string(got) != c.want {
			t.Errorf("carData(%q) = %s %v, want %s", c.slug, got, err, c.want)
		}
	}
	// gearing data that is not JSON: an error with a fixed sentence
	if v, err := a.hostCarData([]json.RawMessage{json.RawMessage(`"d"`)}); err == nil || err.Error() != "HostError (car-data): The car's data could not be read." {
		t.Errorf("carData(d) = %v %v", v, err)
	}
}

func TestCars(t *testing.T) {
	a, err := New(os.DirFS("../../site"), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if len(a.cars) < 20 {
		t.Errorf("cars: %v", a.cars)
	}
	for _, c := range a.cars {
		if strings.ContainsAny(c, `./\`) || c == "replay-cars" {
			t.Errorf("not a car: %q", c)
		}
	}
}

// A copy read within 2 s of the file's time is not kept: a write in the same step of the file's clock (about 0.5 to
// 16 ms) leaves the time as it was, and the size can stay too.
func TestASaveReadRightAfterItsTimeIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "CarSetupsDataSaveSlot.sav")
	a, err := New(standIn(), Host{SaveFile: p}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var opened int
	a.open = func(name string) (*os.File, error) { opened++; return openShared(name) }
	mod := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	if err := os.WriteFile(p, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what       string
		readAt     time.Time
		wantOpened int
	}{
		{"just written", mod.Add(time.Second), 1},
		{"just written, again", mod.Add(1999 * time.Millisecond), 2},
		{"a time ahead of the clock", mod.Add(-time.Second), 3},
		{"2 s later: kept", mod.Add(2 * time.Second), 4},
		{"kept", mod.Add(3 * time.Second), 4},
		{"kept, again", mod.Add(time.Hour), 4},
	} {
		a.now = func() time.Time { return c.readAt }
		if got := a.saveBytes(); string(got) != string(fakeSave) {
			t.Errorf("%s: got %q", c.what, got)
		}
		if opened != c.wantOpened {
			t.Errorf("%s: opened %d times, want %d", c.what, opened, c.wantOpened)
		}
	}
}

// After idleAfter without a question, and none answered, the engine is closed (its memory goes back); the next
// question starts a new one, also one that arrives while it is being closed.
func TestTheEngineIsClosedWhenIdle(t *testing.T) {
	lg := newLogs()
	var during chan string // set: the answer to a question asked while the engine is being closed
	var hooked atomic.Bool
	var a *Analysis
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	ask := func() (string, error) {
		r, err := a.Answer(ctx, "count", json.RawMessage(`{}`))
		return string(r), err
	}
	logf := func(format string, args ...any) {
		lg.Logf(format, args...)
		if strings.Contains(format, "without a question") && during != nil && hooked.CompareAndSwap(false, true) {
			go func() { s, _ := ask(); during <- s }()
			time.Sleep(50 * time.Millisecond) // the question waits for the turn, which the closing holds
		}
	}
	a, err := New(standIn(), Host{}, logf)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var clock atomic.Int64
	start := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return start.Add(time.Duration(clock.Load())) }
	a.idleAfter = 20 * time.Millisecond
	engine := func() *jsengine.Engine { a.mu.Lock(); defer a.mu.Unlock(); return a.eng }
	want := func(what, wantAnswer string) {
		t.Helper()
		if got, err := ask(); err != nil || got != wantAnswer {
			t.Fatalf("%s: %s %v, want %s", what, got, err, wantAnswer)
		}
	}
	idleLines := func() int { return strings.Count(lg.all(), "without a question") }

	want("the first question", `{"calls":1}`)
	time.Sleep(100 * time.Millisecond) // the timer runs out again and again; the clock stands
	want("the clock stood", `{"calls":2}`)

	// a question that runs past the time holds the turn: nothing is closed under it, and its end starts the time again
	if err := a.begin(ctx); err != nil {
		t.Fatal(err)
	}
	clock.Add(int64(time.Hour))
	time.Sleep(100 * time.Millisecond)
	if engine() == nil {
		t.Fatal("closed while a question was answered")
	}
	a.end()
	time.Sleep(100 * time.Millisecond)
	want("the time starts at a question's end", `{"calls":3}`)
	if n := idleLines(); n != 0 {
		t.Fatalf("%d closings logged", n)
	}

	// idle: closed, with one log line
	clock.Add(int64(19 * time.Millisecond))
	time.Sleep(100 * time.Millisecond)
	if engine() == nil {
		t.Fatal("closed before the time")
	}
	clock.Add(int64(time.Millisecond))
	lg.waitFor(t, "without a question")
	if engine() != nil {
		t.Fatal("the engine is still there")
	}
	if n := idleLines(); n != 1 {
		t.Fatalf("%d closings logged", n)
	}
	want("a new engine", `{"calls":1}`)

	// a question that arrives while the engine is being closed is answered by the new one
	during = make(chan string, 1)
	clock.Add(int64(time.Hour))
	select {
	case got := <-during:
		if got != `{"calls":1}` {
			t.Errorf("the question asked while closing: %s", got)
		}
	case <-time.After(guard):
		t.Fatal("no answer to the question asked while closing")
	}
	if n := idleLines(); n != 2 {
		t.Errorf("%d closings logged", n)
	}

	// after Close nothing more is closed or logged
	a.Close()
	clock.Add(int64(time.Hour))
	time.Sleep(100 * time.Millisecond)
	if n := idleLines(); n != 2 {
		t.Errorf("after Close: %d closings logged", n)
	}
}

// drop closes only the engine in use, and not after Close: closeIfIdle logs and hands memory back only when it did.
func TestDropReportsWhetherItClosed(t *testing.T) {
	a, err := New(standIn(), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	e, err := a.engine()
	if err != nil {
		t.Fatal(err)
	}
	if !a.drop(e) {
		t.Error("the engine in use was not dropped")
	}
	if a.drop(e) {
		t.Error("dropped twice")
	}
	e, err = a.engine()
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	if a.drop(e) {
		t.Error("dropped after Close")
	}
}

// A question that needs more memory than the engine may use is answered with the reason, the engine is closed (its
// memory goes back), and the next question works: whether the memory stays held or not, and whether the site's answer
// logged the error or not. Any other failure keeps the engine.
func TestAQuestionOutOfMemoryIsAnsweredWithTheReason(t *testing.T) {
	lg := newLogs()
	a, err := New(standIn(), Host{}, lg.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.memoryLimit = 64 << 20
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	ask := func(tool string) string {
		t.Helper()
		r, err := a.Answer(ctx, tool, json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return string(r)
	}
	if got := ask("count"); got != `{"calls":1}` {
		t.Fatalf("the first question: %s", got)
	}
	for _, tool := range []string{"hog", "hogFreed", "hogQuiet"} {
		var r refused
		if got := ask(tool); json.Unmarshal([]byte(got), &r) != nil || r.Error != "too-large" ||
			r.Message != "There was not enough memory to answer this. Try asking about one run at a time." {
			t.Errorf("%s: %s", tool, got)
		}
		if got := ask("count"); got != `{"calls":1}` {
			t.Errorf("after %s, a new engine: %s", tool, got)
		}
		if !strings.Contains(lg.all(), "analysis: "+tool+" ran out of the engine's memory (64 MB); the engine was closed") {
			t.Errorf("after %s, the log: %s", tool, lg.all())
		}
	}
	// another failure keeps the engine
	if got := ask("fail"); !strings.Contains(got, `"internal"`) {
		t.Errorf("fail: %s", got)
	}
	if got := ask("count"); got != `{"calls":2}` {
		t.Errorf("after fail, the same engine: %s", got)
	}
	// without a limit set, the analysis's own
	b, err := New(standIn(), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.memoryLimit != engineMemoryLimit || b.maxRunBytes != maxRunBytes {
		t.Errorf("the limits: %d %d", b.memoryLimit, b.maxRunBytes)
	}
}

// The out-of-memory handling looks at the engine the question really used: after an engine closed itself, the
// question goes to a new one, and that one is closed when it runs out of memory.
func TestOutOfMemoryInTheEngineOfTheRetry(t *testing.T) {
	a, err := New(standIn(), Host{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.memoryLimit = 64 << 20
	a.testHosts = map[string]jsengine.HostFunc{"testExit": func([]json.RawMessage) (any, error) {
		runtime.Goexit() // closes the engine, as a panic in the engine does
		return nil, nil
	}}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	ask := func(tool string) (string, error) {
		r, err := a.Answer(ctx, tool, json.RawMessage(`{}`))
		return string(r), err
	}
	if got, err := ask("exit"); err == nil {
		t.Fatalf("exit: %s", got)
	}
	// the engine is closed: the question goes to a new one, and runs out of memory there
	if got, err := ask("hog"); err != nil || !strings.Contains(got, `"too-large"`) {
		t.Fatalf("hog: %s %v", got, err)
	}
	if got, err := ask("count"); err != nil || got != `{"calls":1}` {
		t.Errorf("after: %s %v (want a new engine)", got, err)
	}
}

// "out of memory" in a log line beside a normal answer is not the engine running out of memory.
func TestAnOutOfMemoryLogLineBesideANormalAnswer(t *testing.T) {
	lg := newLogs()
	a, err := New(standIn(), Host{}, lg.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	for _, want := range []string{`{"calls":1}`, `{"calls":2}`} {
		if r, err := a.Answer(ctx, "logsOOM", json.RawMessage(`{}`)); err != nil || string(r) != want {
			t.Errorf("logsOOM: %s %v, want %s", r, err, want)
		}
	}
	if strings.Contains(lg.all(), "ran out of the engine's memory") {
		t.Errorf("the log: %s", lg.all())
	}
}
