// Package analysis answers the MCP's questions with the site's own JavaScript: js/analysis/tools.js, run by
// internal/jsengine, over the player's saved runs, the game's save file and the cars' data from the site's files.
// It reads only, but for host.writeSave: a tool that saves a setup gives it the new save file, built by the site, and
// it replaces the game's save file through bridge.Store, as the tray app does for the page.
package analysis

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/bridge"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/mcp"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
)

// entryFS holds companion/entry.js, the app's way into the site's tools.js, served beside the site's files.
//
//go:embed companion/entry.js
var entryFS embed.FS

const (
	entryName   = "companion/entry.js"
	entryModule = "entry" // the name the engine keeps it under
)

// Host is where the analysis reads the player's files.
type Host struct {
	// RunsDir gives the runs folder, "" for none. It is called once at the start of every question, so a folder the
	// player changes while the server runs counts from the next question.
	RunsDir func() string
	// MaxRunBytes is the largest run file read; 0: maxRunBytes.
	MaxRunBytes int64
	// SaveFile is the game's setups save file, "" for none.
	SaveFile string
	// Store writes the save file for host.writeSave: its save file must be SaveFile. GameRunning tells whether the
	// game runs; it is asked at the moment of each write. With either nil, host.writeSave is not offered, and the site
	// answers that this app cannot save.
	Store       *bridge.Store
	GameRunning func() (bool, error)
}

// writes tells whether host.writeSave is offered.
func (h Host) writes() bool { return h.Store != nil && h.GameRunning != nil }

// Analysis is the site's analysis in an engine of its own. It implements mcp.Analysis. Its methods may be called from
// any goroutine; questions are answered one at a time.
type Analysis struct {
	files fs.FS // the site's files, with companion/entry.js over them
	site  fs.FS // the site's files
	host  Host
	logf  func(string, ...any)
	cars  []string // the cars of setups-data, by slug

	turn chan struct{} // held while a question is answered

	// memoryLimit is what the engine's JavaScript may use (jsengine.MemoryLimit); maxRunBytes the largest run file read.
	memoryLimit int64
	maxRunBytes int64
	outOfMemory atomic.Bool // the site's analysis logged "out of memory", or a thrown null, during the question

	// wanted is the question's mcp.Wanted check, nil when its context has none: host.writeSave asks it at the moment
	// of the write.
	wanted atomic.Pointer[func() bool]

	mu     sync.Mutex // guards eng, closed, last and idle
	eng    *jsengine.Engine
	closed bool

	// After idleAfter without a question the engine is closed, so its memory (the runs it keeps open, hundreds of MB
	// for long runs) goes back; the next question starts a new one.
	idleAfter time.Duration
	last      time.Time   // when the last question ended, by now
	idle      *time.Timer // runs closeIfIdle

	folder atomic.Pointer[runs.Folder] // the runs folder of the question being answered; nil: none

	open   func(string) (*os.File, error) // opens the save file: openShared; tests count the openings
	now    func() time.Time               // the clock: the moment the save file is read, the end of a question
	saveMu sync.Mutex                     // guards save
	save   keptSave                       // the save file as it was last read

	testHosts map[string]jsengine.HostFunc // more host functions, for tests
}

var errClosed = errors.New("analysis: closed")

// failed is the error of a calculation that went wrong in the engine; the MCP server answers it with its one fixed
// sentence and logs the text, from which it cuts any path.
func failed(format string, args ...any) error { return fmt.Errorf("analysis: "+format, args...) }

// New makes the analysis of the site in files (names as "js/setups/runfile.js"). The engine is started, and the site's
// tools.js loaded, at the first need. logf may be nil.
func New(files fs.FS, h Host, logf func(string, ...any)) (*Analysis, error) {
	if files == nil {
		return nil, errors.New("analysis: no site files")
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if h.Store != nil && (h.SaveFile == "" || filepath.Clean(h.SaveFile) != filepath.Join(h.Store.SaveDir, bridge.SaveName)) {
		return nil, errors.New("analysis: the store writes another file than SaveFile")
	}
	cars, err := carsOf(files)
	if err != nil {
		return nil, err
	}
	return &Analysis{
		files:       layers{entryFS, files},
		site:        files,
		host:        h,
		logf:        logf,
		cars:        cars,
		turn:        make(chan struct{}, 1),
		open:        openShared,
		now:         time.Now,
		idleAfter:   closeIdleAfter,
		memoryLimit: engineMemoryLimit,
		maxRunBytes: cmp.Or(h.MaxRunBytes, maxRunBytes),
	}, nil
}

// maxRunBytes is the largest run file the analysis reads: about 20 minutes of driving (184 MB are 387,135 records,
// 19 minutes at 333 a second). Answering about one takes about 1.3 GB and a minute; compare_runs with two about 1.8 GB.
// The site answers a larger one with its "too-large" text.
const maxRunBytes = 200 << 20

// engineMemoryLimit is what the engine's JavaScript may use: two runs of maxRunBytes, each with the physics model's
// values, fit. A question that needs more is answered with that reason (outOfMemoryAnswer).
const engineMemoryLimit = 3 << 30

// closeIdleAfter is how long the engine stays without a question before it is closed.
const closeIdleAfter = 10 * time.Minute

// layers serves each name from the first of its file systems that has it.
type layers []fs.FS

func (l layers) Open(name string) (fs.File, error) {
	for i, f := range l {
		file, err := f.Open(name)
		if err == nil || i == len(l)-1 || !errors.Is(err, fs.ErrNotExist) {
			return file, err
		}
	}
	return nil, fs.ErrNotExist
}

// engine gives the engine, started with the host functions and tools.js when there is none.
func (a *Analysis) engine() (*jsengine.Engine, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, errClosed
	}
	if a.eng != nil {
		return a.eng, nil
	}
	var opts []jsengine.Option
	if a.memoryLimit > 0 {
		opts = append(opts, jsengine.MemoryLimit(a.memoryLimit))
	}
	e, err := jsengine.New(a.files, opts...)
	if err != nil {
		return nil, failed("the engine did not start: %w", err)
	}
	hosts := a.hostFuncs()
	for name, f := range a.testHosts {
		hosts[name] = f
	}
	for name, f := range hosts {
		if err := e.Host(name, f); err != nil {
			e.Close()
			return nil, failed("the engine did not start: %w", err)
		}
	}
	if err := e.Load(entryModule, entryName); err != nil {
		e.Close()
		return nil, failed("the site's analysis did not load: %w", err)
	}
	a.eng = e
	return e, nil
}

// call calls fn of the entry module in e, and gives the engine it really used. An engine that closed itself in an
// earlier call (a panic in it, or a restart after a cancel that failed) refuses every call with ErrClosed before
// running anything: it is forgotten, and the call goes to a new engine once.
func (a *Analysis) call(ctx context.Context, e *jsengine.Engine, fn string,
	args ...any) (json.RawMessage, *jsengine.Engine, error) {
	r, err := e.Call(ctx, entryModule, fn, args...)
	if !errors.Is(err, jsengine.ErrClosed) {
		return r, e, err
	}
	a.drop(e)
	if e, err = a.engine(); err != nil {
		return nil, nil, err
	}
	r, err = e.Call(ctx, entryModule, fn, args...)
	if errors.Is(err, jsengine.ErrClosed) {
		a.drop(e)
	}
	return r, e, err
}

// drop forgets e, which closed itself or stayed idle, and closes it: the next question gets a new engine. It reports
// whether it did: not when e is no longer the engine, or Close came first.
func (a *Analysis) drop(e *jsengine.Engine) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.eng != e || a.closed {
		return false
	}
	a.eng = nil
	e.Close() // one that closed itself returns at once
	return true
}

// begin waits for the turn to answer; end gives it back.
func (a *Analysis) begin(ctx context.Context) error {
	select {
	case a.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// end gives the turn back; from then on the engine is closed after idleAfter without a question.
func (a *Analysis) end() {
	a.mu.Lock()
	a.last = a.now()
	if !a.closed {
		if a.idle == nil {
			a.idle = time.AfterFunc(a.idleAfter, a.closeIfIdle)
		} else {
			a.idle.Reset(a.idleAfter)
		}
	}
	a.mu.Unlock()
	<-a.turn
}

// closeIfIdle closes the engine when no question came for idleAfter by the clock and none is answered. It holds the
// turn while it closes, so a question that arrives meanwhile waits and then starts a new engine.
func (a *Analysis) closeIfIdle() {
	select {
	case a.turn <- struct{}{}:
	default:
		return // a question is answered: its end sets the time again
	}
	defer func() { <-a.turn }()
	a.mu.Lock()
	e, idle := a.eng, a.now().Sub(a.last)
	if a.closed || e == nil {
		a.mu.Unlock()
		return
	}
	if idle < a.idleAfter {
		a.idle.Reset(a.idleAfter - idle)
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	if !a.drop(e) {
		return // Close came first: nothing to log, nothing to hand back
	}
	// The engine's own memory goes back as it closes; what the Go side held for it (tens of MB after a long run) would
	// stay until a collection, which nothing triggers while no question comes, and go back to Windows slowly after it.
	debug.FreeOSMemory()
	a.logf("analysis: the engine was closed after %s without a question; the next question starts a new one", a.idleAfter)
}

// Tools gives the site's tools. The first call starts the engine and loads the site's analysis.
func (a *Analysis) Tools() ([]mcp.Tool, error) {
	ctx := context.Background()
	if err := a.begin(ctx); err != nil {
		return nil, err
	}
	defer a.end()
	e, err := a.engine()
	if err != nil {
		return nil, err
	}
	r, _, err := a.call(ctx, e, "tools")
	if err != nil {
		return nil, jsFailure("the tools could not be read", err)
	}
	var list []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Input       json.RawMessage `json:"input"`
		Writes      bool            `json:"writes"` // true, or absent
	}
	if err := json.Unmarshal(r, &list); err != nil {
		return nil, failed("the tools are not a list: %w", err)
	}
	tools := make([]mcp.Tool, 0, len(list))
	for _, t := range list {
		if t.Name == "" {
			return nil, failed("a tool has no name")
		}
		input := t.Input
		if string(input) == "null" {
			input = nil
		}
		tools = append(tools, mcp.Tool{Name: t.Name, Description: t.Description, Input: input, Writes: t.Writes})
	}
	return tools, nil
}

// Answer gives the answer of the site's analysis to one call of a tool, as JSON. Only ctx's end cancels the
// calculation: the MCP server ends it only when it ends itself, because a cancel starts the engine again and loses the
// runs it keeps open.
func (a *Analysis) Answer(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
	if err := a.begin(ctx); err != nil {
		return nil, err
	}
	defer a.end()
	e, err := a.engine()
	if err != nil {
		return nil, err
	}
	a.folder.Store(a.runsFolder())
	defer a.folder.Store(nil)
	a.outOfMemory.Store(false)
	if w := mcp.Wanted(ctx); w != nil {
		a.wanted.Store(&w)
	}
	defer a.wanted.Store(nil)
	r, e, err := a.call(ctx, e, "ask", tool, string(args)) // e: the engine that answered, after a retry a new one
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var text string
	if err == nil && (json.Unmarshal(r, &text) != nil || !json.Valid([]byte(text))) {
		return nil, failed("the answer of %s is not JSON text", tool)
	}
	if e != nil && a.ranOutOfMemory(ctx, e, text, err) {
		return a.outOfMemoryAnswer(tool, e), nil
	}
	if err != nil {
		return nil, jsFailure("the calculation failed", err)
	}
	return json.RawMessage(text), nil
}

// ranOutOfMemory tells whether the question met the memory limit of e, the engine that answered it: JavaScript's
// "out of memory" came out of the call; or the call failed, or the site answered "internal", and either the site
// logged "out of memory" or a thrown null (QuickJS throws null when it cannot even make the error object), or e cannot
// even make 64 KB more (the memory is still held, and the site's log line could not be written). A log line beside a
// normal answer does not count.
func (a *Analysis) ranOutOfMemory(ctx context.Context, e *jsengine.Engine, text string, err error) bool {
	if jsengine.IsOutOfMemory(err) {
		return true
	}
	if err == nil && !strings.HasPrefix(text, `{"error":"internal"`) {
		return false
	}
	if a.outOfMemory.Load() {
		return true
	}
	_, perr := e.Call(ctx, entryModule, "probe")
	return jsengine.IsOutOfMemory(perr)
}

// outOfMemoryAnswer closes the engine, which may still hold the memory (the next question starts a new one), and
// gives the reason as the site's analysis gives its refusals.
func (a *Analysis) outOfMemoryAnswer(tool string, e *jsengine.Engine) json.RawMessage {
	limit := fmt.Sprintf("%d MB", a.memoryLimit>>20)
	if a.memoryLimit%(1<<30) == 0 {
		limit = fmt.Sprintf("%d GB", a.memoryLimit>>30)
	}
	if a.drop(e) {
		debug.FreeOSMemory()
	}
	a.logf("analysis: %s ran out of the engine's memory (%s); the engine was closed", tool, limit)
	b, _ := json.Marshal(struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}{"too-large", "There was not enough memory to answer this. Try asking about one run at a time."})
	return b
}

// jsFailure describes an error of the engine for the log: a JavaScript exception with the first lines of its stack.
func jsFailure(what string, err error) error {
	var je *jsengine.Error
	if !errors.As(err, &je) {
		return failed("%s: %w", what, err)
	}
	stack := strings.Fields(strings.Join(firstLines(je.Stack, 4), " | "))
	if len(stack) == 0 {
		return failed("%s: %w", what, err)
	}
	return failed("%s: %w (%s)", what, err, strings.Join(stack, " "))
}

func firstLines(s string, n int) []string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[:min(n, len(lines))]
}

// runsFolder is the runs folder for one question, from Host.RunsDir.
func (a *Analysis) runsFolder() *runs.Folder {
	if a.host.RunsDir == nil {
		return nil
	}
	dir := a.host.RunsDir()
	if dir == "" {
		return nil
	}
	f := runs.New(dir)
	f.Max = a.maxRunBytes
	return f
}

// Close ends the engine; a calculation that runs ends at once. Later calls are refused.
func (a *Analysis) Close() error {
	a.mu.Lock()
	e := a.eng
	a.eng, a.closed = nil, true
	if a.idle != nil {
		a.idle.Stop()
	}
	a.mu.Unlock()
	if e != nil {
		return e.Close()
	}
	return nil
}

// carsOf gives the slugs of the cars in setups-data: each has <slug>.json and <slug>.game.json.
func carsOf(files fs.FS) ([]string, error) {
	games, err := fs.Glob(files, "setups-data/*.game.json")
	if err != nil {
		return nil, failed("the cars could not be listed: %w", err)
	}
	var cars []string
	for _, g := range games {
		slug := strings.TrimSuffix(path.Base(g), ".game.json")
		if _, err := fs.Stat(files, "setups-data/"+slug+".json"); err == nil {
			cars = append(cars, slug)
		}
	}
	slices.Sort(cars)
	return cars, nil
}
