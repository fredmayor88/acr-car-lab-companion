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
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Analysis answers the tools' calls.
type Analysis interface {
	Tools() ([]Tool, error)
	// Answer gives the tool's answer as JSON, or as plain text for a tool that answers in text (the guide's Markdown).
	// An answer {"error": ..., "message": ...} is passed on as an error. ctx ends only when the server ends.
	Answer(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error)
}

// Tool is one tool of the analysis.
type Tool struct {
	Name, Description string
	Input             json.RawMessage // JSON Schema of the arguments; nil: no arguments
	// Writes marks a tool that changes the player's files (it can save over a setup): it is not listed as read-only.
	Writes bool
}

// annotations are the hints the tool is listed with: read-only, or for a tool that writes, destructive and not
// idempotent. Neither reaches outside this PC.
func annotations(t Tool) *sdk.ToolAnnotations {
	no, yes := false, true
	if t.Writes {
		return &sdk.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &yes, IdempotentHint: false, OpenWorldHint: &no}
	}
	return &sdk.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &no, OpenWorldHint: &no}
}

// Options of Serve.
type Options struct {
	Version string
	Enabled func() bool // read at every call, and again before a result is given; required
	// MenuName is the name of the "Enable MCP" line in the tray menu as the player sees it now, in the menu's
	// language. Read at every call that answers with the off text. nil, or "" from it: "Enable MCP".
	MenuName func() string
	Analysis Analysis
	Logf     func(string, ...any) // nil: no log
	// Wait is how long a call waits for its calculation before it answers stillText; 0: 40 s.
	Wait         time.Duration
	Instructions string
	Skills       []Skill // offered through the skills extension; none: no extension and no resources
}

const (
	serverName  = "acr-setup-studio"
	defaultWait = 40 * time.Second

	defaultMenuName = "Enable MCP"
	stillText       = "Still calculating. Call this tool again with the same arguments."
	failedText      = "The calculation failed. The details are in mcp.log."

	listRuns = "list_runs" // the tool whose answer changes when a run is saved
)

// offText is what a call answers while the MCP is off. It stays English, for the AI program, but the quoted name is the
// menu line's, as the player sees it.
func offText(name string) string {
	if name == "" {
		name = defaultMenuName
	}
	return `Turn on "` + name + `" in the menu of ACR Setup Studio Companion, next to the clock.`
}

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
	if o.Enabled == nil {
		return errors.New("mcp: no Enabled")
	}
	tools, err := toolsOf(o.Analysis)
	if err != nil {
		logf("mcp could not start: the tools could not be read: %s", logText(err))
		return fmt.Errorf("mcp: the tools could not be read: %w", err)
	}

	skills, err := skillEntries(o.Skills)
	if err != nil {
		logf("mcp could not start: %s", logText(err))
		return err
	}
	// the lists never change; no logging capability: the log is a file
	caps := &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}}
	if len(skills) > 0 {
		caps.Resources = &sdk.ResourceCapabilities{}
		caps.AddExtension(skillsExtension, map[string]any{})
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: serverName, Version: o.Version}, &sdk.ServerOptions{
		Instructions: o.Instructions,
		Capabilities: caps,
	})
	if len(skills) > 0 {
		if err := addSkills(srv, o.Skills, skills); err != nil {
			logf("mcp could not start: %s", logText(err))
			return err
		}
	}
	s := &server{ctx: ctx, logf: logf, enabled: o.Enabled, menuName: o.MenuName, wait: o.Wait}
	s.writes = map[string]bool{}
	for _, t := range tools {
		if t.Writes {
			s.writes[t.Name] = true
		}
	}
	if s.wait <= 0 {
		s.wait = defaultWait
	}
	for _, t := range tools {
		input := t.Input
		if len(bytes.TrimSpace(input)) == 0 {
			input = json.RawMessage(`{"type":"object"}`)
		}
		err := addTool(srv, &sdk.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: input,
			Annotations: annotations(t),
		}, s.call)
		if err != nil {
			logf("mcp could not start: tool %s: %s", t.Name, logText(err))
			return fmt.Errorf("mcp: tool %s: %w", t.Name, err)
		}
	}

	// The calculations end only with the server: a call that stops waiting leaves its calculation running.
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	defer stopWork()
	s.works = newWorkKeeper(workCtx, o.Analysis.Answer, s.calculated)
	s.works.enabled = s.enabled
	s.works.writes = func(tool string) bool { return s.writes[tool] }

	w := &lockedWriter{w: out}
	pr, pw := io.Pipe()
	go readLines(in, pw, w, logf)

	logf("mcp started version=%s tools=%d", o.Version, len(tools))
	err = srv.Run(ctx, &sdk.IOTransport{Reader: pr, Writer: nopCloser{w}})
	switch {
	case ctx.Err() != nil:
		logf("mcp ended: stopped")
	case err != nil:
		logf("mcp ended: %s", logText(err))
	default:
		logf("mcp ended: the input closed")
	}
	return err
}

type server struct {
	ctx      context.Context // Serve's
	logf     func(string, ...any)
	enabled  func() bool
	menuName func() string // may be nil
	wait     time.Duration
	works    *works
	writes   map[string]bool // the tools that write; read only after Serve made it
}

// offText is the off text with the menu line's name now.
func (s *server) offText() string {
	if s.menuName == nil {
		return offText("")
	}
	return offText(s.menuName())
}

// call answers one call of a tool.
func (s *server) call(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
	began := time.Now()
	tool, args := req.Params.Name, req.Params.Arguments
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("{}")
	}
	what := s.logName(tool, args)
	if !s.enabled() {
		s.logf("call %s took %s: off", what, since(began))
		return text(s.offText(), true), nil
	}

	// The call ends when the AI program cancels it, the input closes (both through ctx) or the server ends.
	callCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(s.ctx, func() { cancel(errServerEnded) })()
	timer := time.NewTimer(s.wait)
	defer timer.Stop()

	w, got := s.works.wait(callCtx, timer.C, tool, args)
	if got == ready && !s.enabled() {
		// switched off while the call waited: no run data goes out. The result stays kept for a call when on, but
		// not list_runs': it must show a run saved since.
		if tool == listRuns {
			s.works.take(w)
		} else {
			s.works.promise(w)
		}
		s.logf("call %s took %s: off", what, since(began))
		return text(s.offText(), true), nil
	}
	var r result
	if got == ready {
		r = s.works.take(w)
	}
	took := since(began)
	switch {
	case got == gaveUp:
		s.logf("call %s took %s: no answer, %s", what, took, whyEnded(context.Cause(callCtx)))
		// The library still sends this answer; the client cancelled the call and ignores it.
		return text(stillText, false), nil
	case got == later:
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
	what := s.logName(tool, args)
	switch {
	case r.err != nil:
		s.logf("calculation %s took %s: failed: %s", what, took.Round(time.Millisecond), logText(r.err))
		var p *panicError
		if errors.As(r.err, &p) {
			// the stack's function names help; its lines with the build's paths are cut, and its argument values
			// (raw memory words, which can hold pieces of text) are left out
			for _, line := range strings.Split(cutPaths(string(p.stack)), "\n") {
				line = strings.TrimSpace(line)
				if i := strings.LastIndexByte(line, '('); i >= 0 && strings.HasSuffix(line, ")") && strings.Contains(line[i:], "0x") {
					line = line[:i] + "(...)"
				}
				if line != "" && line != "[path removed]" { // a file line says nothing more then
					s.logf("  %s", line)
				}
			}
		}
	case isErrorAnswer(r.answer):
		s.logf("calculation %s took %s: error answer", what, took.Round(time.Millisecond))
	default:
		s.logf("calculation %s took %s: answered", what, took.Round(time.Millisecond))
	}
}

// LogText is logText, for the analysis's own log lines.
func LogText(err error) string { return logText(err) }

// CutPaths is cutPaths, for text of the analysis that goes to the log.
func CutPaths(s string) string { return cutPaths(s) }

// logText is err's text for the log, with no folder and no user name in it. Errors with a known structure are taken
// apart: of a file's path only a run file's name stays, any other is "a file". Then cutPaths treats the whole text.
func logText(err error) string {
	msg := err.Error()
	var pe *fs.PathError
	if errors.As(err, &pe) {
		msg = strings.Replace(msg, pe.Error(), pe.Op+" "+fileOf(pe.Path)+": "+errText(pe.Err), 1)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		msg = strings.Replace(msg, le.Error(), le.Op+" "+fileOf(le.Old)+" "+fileOf(le.New)+": "+errText(le.Err), 1)
	}
	var se *os.SyscallError
	if errors.As(err, &se) {
		msg = strings.Replace(msg, se.Error(), se.Syscall+": "+errText(se.Err), 1)
	}
	return cutPaths(msg)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// fileOf gives a run file's name without its folders, and "a file" for any other path.
func fileOf(path string) string {
	name := path[strings.LastIndexAny(path, `\/`)+1:]
	if len(name) > len(runs.Ext) && strings.EqualFold(name[len(name)-len(runs.Ext):], runs.Ext) {
		return name
	}
	return "a file"
}

// cutPaths replaces, in each line of s, everything from the first place where a path starts to the end of the line
// with "[path removed]". A path starts at a drive letter followed by ':' and a separator, at two separators in a row
// (so an address such as https://... is cut too), or at a separator followed by "Users" in any letter case. Where a
// path ends cannot be told safely in free text, so nothing after its start is kept.
func cutPaths(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if k := pathStart(line); k >= 0 {
			lines[i] = line[:k] + "[path removed]"
		}
	}
	return strings.Join(lines, "\n")
}

// pathStart gives where the first path in line starts, or -1.
func pathStart(line string) int {
	for k := 0; k+1 < len(line); k++ {
		c, next := line[k], line[k+1]
		switch {
		case isLetter(c) && next == ':' && k+2 < len(line) && isSeparator(line[k+2]),
			isSeparator(c) && isSeparator(next),
			isSeparator(c) && len(line) >= k+6 && strings.EqualFold(line[k+1:k+6], "users"):
			return k
		}
	}
	return -1
}

func isSeparator(c byte) bool { return c == '\\' || c == '/' }
func isLetter(c byte) bool    { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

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
			if len(v) > len(runs.Ext) && strings.EqualFold(v[len(v)-len(runs.Ext):], runs.Ext) {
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
// library's session, so it is answered on out with a JSON-RPC error and skipped; one without a method (a response,
// or shaped like one) is skipped without an answer. Empty lines are skipped. So is a batch, answered with an error,
// unless the session speaks 2025-03-26, the one protocol version with batches: the library ends the session on a
// batch in a later version.
func readLines(in io.Reader, pw *io.PipeWriter, out io.Writer, logf func(string, ...any)) {
	r := bufio.NewReaderSize(in, 64<<10)
	initialized, batches := false, false
	for {
		line, size, err := readLine(r)
		if msg := bytes.TrimSpace(line); len(msg) > 0 || size > maxLine {
			code := damaged(msg, size)
			if code == 0 && msg[0] == '[' && !batches {
				code = jsonrpc.CodeInvalidRequest
				logf("mcp: a batch on the input was refused: the session's protocol version has none")
			} else if code != 0 && code != noMethod {
				logf("mcp: a damaged line on the input was skipped (%d bytes)", size)
			}
			if code == 0 && !initialized {
				// the session speaks 2025-03-26 when its first initialize asks for it: the library takes that version
				if version, ok := initializeVersion(msg); ok {
					initialized, batches = true, version == batchVersion
				}
			}
			if code == noMethod {
				// shaped like a response, and a response is never answered
				logf("mcp: a line without a method on the input was skipped (%d bytes)", size)
			} else if code != 0 {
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

// batchVersion is the one protocol version with batches.
const batchVersion = "2025-03-26"

// initializeVersion gives the protocol version an initialize request asks for; ok is false for any other message.
func initializeVersion(msg []byte) (version string, ok bool) {
	var m struct {
		Method string `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"params"`
	}
	if msg[0] != '{' || json.Unmarshal(msg, &m) != nil || m.Method != "initialize" {
		return "", false
	}
	return m.Params.ProtocolVersion, true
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

// noMethod is what damaged gives for a line that is no message and has no method: it is not answered.
const noMethod = 1

// damaged gives the JSON-RPC error code of a line that is no message, noMethod, or 0 for a message.
func damaged(msg []byte, size int) int64 {
	if size > maxLine || !json.Valid(msg) {
		return jsonrpc.CodeParseError
	}
	if msg[0] == '[' { // a batch: the library decides whether it takes one
		var batch []json.RawMessage
		if json.Unmarshal(msg, &batch) != nil || len(batch) == 0 {
			return jsonrpc.CodeInvalidRequest
		}
		code := int64(0)
		for _, m := range batch {
			switch c := damagedOne(m); {
			case c == jsonrpc.CodeInvalidRequest:
				return c
			case c != 0:
				code = c
			}
		}
		return code
	}
	return damagedOne(msg)
}

// damagedOne is damaged for one message of valid JSON.
func damagedOne(msg []byte) int64 {
	if _, err := jsonrpc.DecodeMessage(msg); err == nil {
		return 0
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(msg, &m) != nil {
		return jsonrpc.CodeInvalidRequest // not an object
	}
	if _, ok := m["method"]; !ok {
		return noMethod
	}
	return jsonrpc.CodeInvalidRequest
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

// logName is the tool with the run files among its arguments, for the log; a tool that writes without any argument:
// its arguments are the player's (a setup's name can end in ".acrdrive" too).
func (s *server) logName(tool string, args json.RawMessage) string {
	if s.writes[tool] {
		return tool
	}
	return tool + runNames(args)
}
