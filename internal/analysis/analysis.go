// Package analysis answers the MCP's questions with the site's own JavaScript: js/analysis/tools.js, run by
// internal/jsengine, over the player's saved runs, the game's save file and the cars' data from the site's files.
// Everything is read-only.
package analysis

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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
	// MaxRunBytes is the largest run file read; 0: runs.MaxBytes.
	MaxRunBytes int64
	// SaveFile is the game's setups save file, "" for none.
	SaveFile string
}

// Analysis is the site's analysis in an engine of its own. It implements mcp.Analysis. Its methods may be called from
// any goroutine; questions are answered one at a time.
type Analysis struct {
	files fs.FS // the site's files, with companion/entry.js over them
	site  fs.FS // the site's files
	host  Host
	logf  func(string, ...any)
	cars  []string // the cars of setups-data, by slug

	turn chan struct{} // held while a question is answered

	mu     sync.Mutex // guards eng and closed
	eng    *jsengine.Engine
	closed bool

	folder atomic.Pointer[runs.Folder] // the runs folder of the question being answered; nil: none

	open   func(string) (*os.File, error) // opens the save file: openShared; tests count the openings
	now    func() time.Time               // the clock, for the moment the save file is read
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
	cars, err := carsOf(files)
	if err != nil {
		return nil, err
	}
	return &Analysis{
		files: layers{entryFS, files},
		site:  files,
		host:  h,
		logf:  logf,
		cars:  cars,
		turn:  make(chan struct{}, 1),
		open:  openShared,
		now:   time.Now,
	}, nil
}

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
	e, err := jsengine.New(a.files)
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

// call calls fn of the entry module in e. An engine that closed itself in an earlier call (a panic in it, or a restart
// after a cancel that failed) refuses every call with ErrClosed before running anything: it is forgotten, and the call
// goes to a new engine once.
func (a *Analysis) call(ctx context.Context, e *jsengine.Engine, fn string, args ...any) (json.RawMessage, error) {
	r, err := e.Call(ctx, entryModule, fn, args...)
	if !errors.Is(err, jsengine.ErrClosed) {
		return r, err
	}
	a.drop(e)
	if e, err = a.engine(); err != nil {
		return nil, err
	}
	r, err = e.Call(ctx, entryModule, fn, args...)
	if errors.Is(err, jsengine.ErrClosed) {
		a.drop(e)
	}
	return r, err
}

// drop forgets e, which closed itself: the next question gets a new engine.
func (a *Analysis) drop(e *jsengine.Engine) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.eng == e && !a.closed {
		a.eng = nil
		e.Close() // closed already: this returns at once
	}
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

func (a *Analysis) end() { <-a.turn }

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
	r, err := a.call(ctx, e, "tools")
	if err != nil {
		return nil, jsFailure("the tools could not be read", err)
	}
	var list []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Input       json.RawMessage `json:"input"`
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
		tools = append(tools, mcp.Tool{Name: t.Name, Description: t.Description, Input: input})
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
	r, err := a.call(ctx, e, "ask", tool, string(args))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, jsFailure("the calculation failed", err)
	}
	var text string
	if err := json.Unmarshal(r, &text); err != nil || !json.Valid([]byte(text)) {
		return nil, failed("the answer of %s is not JSON text", tool)
	}
	return json.RawMessage(text), nil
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
	f.Max = a.host.MaxRunBytes
	return f
}

// Close ends the engine; a calculation that runs ends at once. Later calls are refused.
func (a *Analysis) Close() error {
	a.mu.Lock()
	e := a.eng
	a.eng, a.closed = nil, true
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
