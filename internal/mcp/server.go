// Package mcp is the MCP server an AI program starts with --mcp: it lists the analysis's tools and answers their calls
// over a reader and a writer (standard input and output), one JSON message per line. It writes nothing else.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Analysis answers the tools' calls.
type Analysis interface {
	Tools() ([]Tool, error)
	// Answer gives the tool's answer as JSON. An answer {"error": ..., "message": ...} is passed on as an error. ctx
	// ends only when the server ends.
	Answer(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error)
}

// Tool is one tool of the analysis.
type Tool struct {
	Name, Description string
	Input             json.RawMessage // JSON Schema of the arguments; nil: no arguments
}

// Options of Serve.
type Options struct {
	Version  string
	Enabled  func() bool // read at every call; nil: always on
	Analysis Analysis
	Logf     func(string, ...any) // nil: no log
	// Wait is how long a call waits for its calculation before it answers stillText; 0: 40 s.
	Wait         time.Duration
	Instructions string
}

const (
	serverName  = "acr-setup-studio"
	defaultWait = 40 * time.Second

	offText    = `Turn on "Enable MCP (experimental)" in the menu of ACR Setup Studio Companion, next to the clock.`
	stillText  = "Still calculating. Call this tool again with the same arguments."
	failedText = "The calculation failed. The details are in mcp.log."
)

// errServerEnded is why a call ends that waited when the server ended.
var errServerEnded = errors.New("the server ended")

// Serve answers on in and out until in closes or ctx ends. Calculations still running then are cancelled, and not
// waited for. It returns nil when in closed.
func Serve(ctx context.Context, in io.Reader, out io.Writer, o Options) error {
	logf := o.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if o.Analysis == nil {
		return errors.New("mcp: no analysis")
	}
	tools, err := toolsOf(o.Analysis)
	if err != nil {
		logf("mcp could not start: the tools could not be read: %s", withoutFolders(err.Error()))
		return fmt.Errorf("mcp: the tools could not be read: %w", err)
	}

	srv := sdk.NewServer(&sdk.Implementation{Name: serverName, Version: o.Version}, &sdk.ServerOptions{
		Instructions: o.Instructions,
		// the list never changes; no logging capability: the log is a file
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
	})
	s := &server{ctx: ctx, logf: logf, enabled: o.Enabled, wait: o.Wait}
	if s.enabled == nil {
		s.enabled = func() bool { return true }
	}
	if s.wait <= 0 {
		s.wait = defaultWait
	}
	no := false
	for _, t := range tools {
		input := t.Input
		if len(bytes.TrimSpace(input)) == 0 {
			input = json.RawMessage(`{"type":"object"}`)
		}
		err := addTool(srv, &sdk.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: input,
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &no, OpenWorldHint: &no},
		}, s.call)
		if err != nil {
			logf("mcp could not start: tool %s: %s", t.Name, withoutFolders(err.Error()))
			return fmt.Errorf("mcp: tool %s: %w", t.Name, err)
		}
	}

	// The calculations end only with the server: a call that stops waiting leaves its calculation running.
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	defer stopWork()
	s.works = newWorkKeeper(workCtx, o.Analysis.Answer, s.calculated)

	w := &lockedWriter{w: out}
	pr, pw := io.Pipe()
	go readLines(in, pw, w, logf)

	logf("mcp started version=%s tools=%d", o.Version, len(tools))
	err = srv.Run(ctx, &sdk.IOTransport{Reader: pr, Writer: nopCloser{w}})
	switch {
	case ctx.Err() != nil:
		logf("mcp ended: stopped")
	case err != nil:
		logf("mcp ended: %s", withoutFolders(err.Error()))
	default:
		logf("mcp ended: the input closed")
	}
	return err
}

type server struct {
	ctx     context.Context // Serve's
	logf    func(string, ...any)
	enabled func() bool
	wait    time.Duration
	works   *works
}

// call answers one call of a tool.
func (s *server) call(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
	began := time.Now()
	tool, args := req.Params.Name, req.Params.Arguments
	what := tool + runNames(args)
	if !s.enabled() {
		s.logf("call %s took %s: off", what, since(began))
		return text(offText, true), nil
	}

	// The call ends when the AI program cancels it, the input closes (both through ctx) or the server ends.
	callCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(s.ctx, func() { cancel(errServerEnded) })()
	timer := time.NewTimer(s.wait)
	defer timer.Stop()

	r, ready := s.works.get(callCtx, timer.C, tool, args)
	took := since(began)
	switch {
	case !ready && callCtx.Err() != nil:
		s.logf("call %s took %s: no answer, %s", what, took, whyEnded(context.Cause(callCtx)))
		return text(stillText, false), nil // reaches no one
	case !ready:
		s.logf("call %s took %s: still calculating", what, took)
		return text(stillText, false), nil
	case r.err != nil:
		s.logf("call %s took %s: failed", what, took)
		return text(failedText, true), nil
	case isErrorAnswer(r.answer):
		s.logf("call %s took %s: error answer", what, took)
		return text(string(r.answer), true), nil
	default:
		s.logf("call %s took %s: answered", what, took)
		return text(string(r.answer), false), nil
	}
}

// calculated logs the end of a calculation, with a Go error's details.
func (s *server) calculated(tool string, args json.RawMessage, took time.Duration, r result) {
	what := tool + runNames(args)
	switch {
	case r.err != nil:
		s.logf("calculation %s took %s: failed: %s", what, took.Round(time.Millisecond), withoutFolders(r.err.Error()))
	case isErrorAnswer(r.answer):
		s.logf("calculation %s took %s: error answer", what, took.Round(time.Millisecond))
	default:
		s.logf("calculation %s took %s: answered", what, took.Round(time.Millisecond))
	}
}

// folders matches the folders of a Windows path, from the drive letter to the last separator.
var folders = regexp.MustCompile(`(?i)\b[a-z]:[\\/](?:[^\\/:*?"<>|\r\n]+[\\/])*`)

// withoutFolders keeps only the file names of the paths in s: the log holds no folder and no user name.
func withoutFolders(s string) string { return folders.ReplaceAllString(s, "") }

func whyEnded(cause error) string {
	switch {
	case errors.Is(cause, errServerEnded):
		return "the server ended"
	case errors.Is(cause, io.EOF):
		return "the input closed"
	case errors.Is(cause, context.Canceled):
		return "cancelled by the AI program"
	default:
		return cause.Error()
	}
}

func text(s string, isError bool) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: s}}, IsError: isError}
}

func since(t time.Time) time.Duration { return time.Since(t).Round(time.Millisecond) }

// isErrorAnswer tells an answer {"error": ..., "message": ...} of the analysis.
func isErrorAnswer(answer json.RawMessage) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(answer, &m) != nil {
		return false
	}
	_, e := m["error"]
	_, msg := m["message"]
	return e && msg
}

// runNames gives the run file names among the arguments, without their folders, as " (a.acrdrive, b.acrdrive)": the
// only part of the arguments the log may hold.
func runNames(args json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return ""
	}
	var names []string
	var add func(v any)
	add = func(v any) {
		switch v := v.(type) {
		case string:
			if strings.HasSuffix(strings.ToLower(v), ".acrdrive") {
				names = append(names, v[strings.LastIndexAny(v, `\/:`)+1:])
			}
		case []any:
			for _, e := range v {
				add(e)
			}
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		add(m[k])
	}
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// toolsOf reads the analysis's tools; a panic becomes an error.
func toolsOf(a Analysis) (tools []Tool, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = &panicError{value: v}
		}
	}()
	return a.Tools()
}

// addTool adds a tool; the library panics on a schema that is not an object.
func addTool(srv *sdk.Server, t *sdk.Tool, h sdk.ToolHandler) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%v", v)
		}
	}()
	srv.AddTool(t, h)
	return nil
}

// maxLine is the longest line passed on; a longer one is damaged. The library's own limit.
const maxLine = sdk.DefaultMaxLineLength

// readLines passes the lines of in to pw, the library's input. A line that is not a JSON-RPC message would end the
// library's session, so it is answered on out with a JSON-RPC error and skipped. Empty lines are skipped.
func readLines(in io.Reader, pw *io.PipeWriter, out io.Writer, logf func(string, ...any)) {
	r := bufio.NewReaderSize(in, 64<<10)
	for {
		line, size, err := readLine(r)
		if msg := bytes.TrimSpace(line); len(msg) > 0 || size > maxLine {
			if code := damaged(msg, size); code != 0 {
				logf("mcp: a damaged line on the input was skipped (%d bytes)", size)
				fmt.Fprintf(out, `{"jsonrpc":"2.0","id":null,"error":{"code":%d,"message":%q}}`+"\n", code, errorMessages[code])
			} else if _, werr := pw.Write(append(msg, '\n')); werr != nil {
				return // the session ended
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				pw.Close()
			} else {
				pw.CloseWithError(err)
			}
			return
		}
	}
}

// readLine reads up to the next line break. size counts all the line's bytes; past maxLine they are not kept.
func readLine(r *bufio.Reader) (line []byte, size int, err error) {
	for {
		part, err := r.ReadSlice('\n')
		size += len(part)
		if size <= maxLine {
			line = append(line, part...)
		} else {
			line = nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, size, err
		}
	}
}

var errorMessages = map[int64]string{
	jsonrpc.CodeParseError:     "Parse error",
	jsonrpc.CodeInvalidRequest: "Invalid Request",
}

// damaged gives the JSON-RPC error code of a line that is no message, or 0.
func damaged(msg []byte, size int) int64 {
	if size > maxLine || !json.Valid(msg) {
		return jsonrpc.CodeParseError
	}
	if msg[0] == '[' { // a batch: the library decides whether it takes one
		var batch []json.RawMessage
		if json.Unmarshal(msg, &batch) != nil || len(batch) == 0 {
			return jsonrpc.CodeInvalidRequest
		}
		for _, m := range batch {
			if _, err := jsonrpc.DecodeMessage(m); err != nil {
				return jsonrpc.CodeInvalidRequest
			}
		}
		return 0
	}
	if _, err := jsonrpc.DecodeMessage(msg); err != nil {
		return jsonrpc.CodeInvalidRequest
	}
	return 0
}

// lockedWriter writes whole messages: the library's and readLines' answers do not mix.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// nopCloser keeps the library from closing out: it is the caller's.
type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
