package bridge

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

const Protocol = 1
const AppName = "acr-setup-studio-companion"
const SiteOrigin = "https://acr-setup-studio.fredmayor.me"

// Ports are the ports the app tries, in order; the page tries the same ones.
var Ports = []int{48620, 48621, 48622}

type Config struct {
	Store       *Store
	Version     string
	Port        int
	Dev         bool
	GameRunning func() (bool, error)
	// Log, if set, gets one line per request, when the answer is sent. It never gets file
	// contents, an ETag or the runs folder's path; it gets a run file's name.
	Log func(format string, args ...any)
	// Telemetry is where the recorded packets come from. nil: /v1/telemetry and
	// /v1/telemetry/records answer 404 not-found, as an app without the feature.
	Telemetry TelemetrySource
	// Runs is the runs folder. nil: /v1/runs and /v1/runs/file answer 404 not-found and
	// /v1/status has no runs entry, as an app without the feature.
	Runs *runs.Folder
}

// TelemetrySource is what the telemetry paths need from the recorder.
type TelemetrySource interface {
	Index() (now int64, recording bool, stretches []telemetry.Stretch)
	KeepSeconds() int // the length of driving kept now, in seconds
	Records(dst []byte, id int, from, to int64, every int, graphics bool) ([]byte, bool)
}

// openAPIFile describes the addresses below; info.version is set to the app's version when it is served.
//
//go:embed openapi.json
var openAPIFile []byte

// OpenAPIPath is the address of the description: the one address that also answers a request without an Origin.
const OpenAPIPath = "/openapi.json"

// NewHandler serves the /v1/ API and its description. Origin and Host are checked before anything else.
func NewHandler(cfg Config) http.Handler {
	h := &handler{cfg: cfg, openAPI: openAPIWithVersion(cfg.Version)}
	return http.HandlerFunc(h.serve)
}

type handler struct {
	cfg     Config
	putMu   sync.Mutex // makes the game check and the replace one unit
	openAPI []byte     // openAPIFile with the app's version
}

// openAPIWithVersion is openAPIFile with info.version set to version.
func openAPIWithVersion(version string) []byte {
	var doc map[string]json.RawMessage
	var info map[string]json.RawMessage
	if json.Unmarshal(openAPIFile, &doc) != nil || json.Unmarshal(doc["info"], &info) != nil {
		panic("bridge: openapi.json is not a JSON object with info") // its test keeps it one
	}
	info["version"], _ = json.Marshal(version)
	doc["info"], _ = json.Marshal(info)
	b, _ := json.Marshal(doc)
	return b
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Log == nil {
		h.route(w, r)
		return
	}
	a := &answer{ResponseWriter: w}
	h.route(a, r)
	if a.status == 0 {
		a.status = http.StatusOK
	}
	h.cfg.Log("%s %s origin=%s host=%s -> %d%s", clean(r.Method), clean(r.URL.Path),
		clean(r.Header.Get("Origin")), clean(r.Host), a.status, a.note)
}

// answer remembers the status and the details of an answer, for the log line.
type answer struct {
	http.ResponseWriter
	status int
	note   string
}

func (a *answer) WriteHeader(code int) {
	if a.status == 0 {
		a.status = code
	}
	a.ResponseWriter.WriteHeader(code)
}

func (a *answer) Write(b []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
	}
	return a.ResponseWriter.Write(b)
}

func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// note adds text to the request's log line, if it is logged.
func note(w http.ResponseWriter, format string, args ...any) {
	if a, ok := w.(*answer); ok {
		a.note += fmt.Sprintf(format, args...)
	}
}

// unwrapped is the server's own writer, so http.MaxBytesReader can still close the
// connection after a body that is too large.
func unwrapped(w http.ResponseWriter) http.ResponseWriter {
	if a, ok := w.(*answer); ok {
		return a.ResponseWriter
	}
	return w
}

// clean makes text from the caller safe for one log line: no control, format (bidi,
// zero-width), line or paragraph separator characters, at most 200 characters, "-" when empty.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, c := range s {
		if unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp) {
			continue
		}
		if n == 200 {
			break
		}
		b.WriteRune(c)
		n++
	}
	if b.Len() == 0 {
		return "-"
	}
	return b.String()
}

func (h *handler) route(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("Vary", "Origin")

	origin := r.Header.Get("Origin")
	// the description holds nothing of the player: it also answers a request without an Origin
	noOriginOK := origin == "" && r.URL.Path == OpenAPIPath
	if !h.hostAllowed(r.Host) || !h.originAllowed(origin) && !noOriginOK {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	if origin != "" {
		hd.Set("Access-Control-Allow-Origin", origin)
		hd.Set("Access-Control-Expose-Headers", "ETag")
	}

	if r.Method == http.MethodOptions && origin != "" {
		hd.Set("Access-Control-Allow-Methods", "GET, PUT")
		hd.Set("Access-Control-Allow-Headers", "If-Match, Content-Type")
		hd.Set("Access-Control-Allow-Private-Network", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.URL.Path {
	case OpenAPIPath:
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
			return
		}
		hd.Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(h.openAPI)
	case "/v1/status":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
			return
		}
		h.status(w)
	case "/v1/save":
		switch r.Method {
		case http.MethodGet:
			h.getSave(w)
		case http.MethodPut:
			h.putSave(w, r)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
		}
	case "/v1/telemetry", "/v1/telemetry/records":
		if h.cfg.Telemetry == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not-found"})
			return
		}
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
			return
		}
		if r.URL.Path == "/v1/telemetry" {
			h.telemetryIndex(w)
		} else {
			h.telemetryRecords(w, r)
		}
	case "/v1/runs", "/v1/runs/file":
		if h.cfg.Runs == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not-found"})
			return
		}
		switch {
		case r.URL.Path == "/v1/runs" && r.Method == http.MethodGet:
			h.listRuns(w)
		case r.URL.Path == "/v1/runs/file" && r.Method == http.MethodGet:
			h.getRun(w, r)
		case r.URL.Path == "/v1/runs/file" && r.Method == http.MethodPut:
			h.putRun(w, r)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
		}
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not-found"})
	}
}

func (h *handler) hostAllowed(host string) bool {
	port := strconv.Itoa(h.cfg.Port)
	return host == "127.0.0.1:"+port || host == "localhost:"+port
}

func (h *handler) originAllowed(origin string) bool {
	if origin == SiteOrigin {
		return true
	}
	if !h.cfg.Dev || origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	return u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"
}

func (h *handler) gameRunning() (bool, error) {
	if h.cfg.GameRunning == nil {
		return false, nil
	}
	return h.cfg.GameRunning()
}

func (h *handler) status(w http.ResponseWriter) {
	running, err := h.gameRunning()
	if err != nil {
		writeFailed(w, err)
		return
	}
	info, err := h.cfg.Store.Info()
	if err != nil {
		writeFailed(w, err)
		return
	}
	save := map[string]any{"found": false}
	note(w, " game=%s save=%s", map[bool]string{true: "running", false: "not-running"}[running],
		map[bool]string{true: "found", false: "missing"}[info.Found])
	if info.Found {
		save = map[string]any{
			"found":    true,
			"etag":     info.ETag,
			"size":     info.Size,
			"modified": info.Modified.UTC().Format(time.RFC3339),
		}
	}
	out := map[string]any{
		"name":     AppName,
		"version":  h.cfg.Version,
		"protocol": Protocol,
		"game":     map[string]any{"running": running},
		"save":     save,
	}
	if h.cfg.Runs != nil {
		out["runs"] = map[string]any{"dir": h.cfg.Runs.Dir()}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) getSave(w http.ResponseWriter) {
	data, etag, err := h.cfg.Store.Read()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func (h *handler) putSave(w http.ResponseWriter, r *http.Request) {
	ifMatch := r.Header.Get("If-Match")
	if ifMatch == "" {
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{"error": "no-if-match"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(unwrapped(w), r.Body, MaxSaveBytes+1))
	if err != nil || CheckSave(body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": ErrNotSave.Error()})
		return
	}
	if h.cfg.GameRunning == nil {
		writeFailed(w, errors.New("no game check is configured"))
		return
	}
	h.putMu.Lock()
	defer h.putMu.Unlock()
	running, err := h.cfg.GameRunning()
	if err != nil {
		writeFailed(w, err)
		return
	}
	if running {
		writeJSON(w, http.StatusLocked, map[string]any{"error": "game-running"})
		return
	}
	etag, backup, err := h.cfg.Store.Replace(body, ifMatch)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	note(w, " backup=%s bytes=%d", filepath.Base(backup), len(body))
	writeJSON(w, http.StatusOK, map[string]any{"etag": etag, "backup": backup})
}

func (h *handler) telemetryIndex(w http.ResponseWriter) {
	now, recording, stretches := h.cfg.Telemetry.Index()
	list := make([]map[string]any, 0, len(stretches))
	for _, s := range stretches {
		list = append(list, map[string]any{
			"id":        s.ID,
			"firstTime": s.FirstTime,
			"lastTime":  s.LastTime,
			"records":   s.Records,
			"startedAt": s.StartedAt.UTC().Format(time.RFC3339),
			"static":    base64.StdEncoding.EncodeToString(s.Static),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"now":           now,
		"recordBytes":   telemetry.RecordBytes,
		"packetBytes":   telemetry.PacketBytes,
		"graphicsBytes": telemetry.GraphicsBytes,
		"keepSeconds":   h.cfg.Telemetry.KeepSeconds(),
		"recording":     recording,
		"stretches":     list,
	})
}

// telemetryRecords answers with the records of one stretch, built in memory first so the
// answer has a Content-Length. The log line gets the byte count and nothing of the data.
func (h *handler) telemetryRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, err := strconv.Atoi(q.Get("stretch"))
	from, to, every := int64(math.MinInt64), int64(math.MaxInt64), int64(1)
	bad := err != nil || !q.Has("stretch")
	if q.Has("from") {
		from, err = strconv.ParseInt(q.Get("from"), 10, 64)
		bad = bad || err != nil
	}
	if q.Has("to") {
		to, err = strconv.ParseInt(q.Get("to"), 10, 64)
		bad = bad || err != nil
	}
	if q.Has("every") {
		every, err = strconv.ParseInt(q.Get("every"), 10, 64)
		bad = bad || err != nil || every < 1 || every > 1000
	}
	graphics := false
	if q.Has("graphics") {
		switch q.Get("graphics") {
		case "1":
			graphics = true
		case "0":
		default:
			bad = true
		}
	}
	if bad {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad-request"})
		return
	}
	data, ok := h.cfg.Telemetry.Records(nil, id, from, to, int(every), graphics)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no-stretch"})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	w.Write(data)
	note(w, " bytes=%d", len(data))
}

func (h *handler) listRuns(w http.ResponseWriter) {
	files, err := h.cfg.Runs.List()
	if err != nil {
		writeRunError(w, err)
		return
	}
	list := make([]map[string]any, 0, len(files))
	for _, f := range files {
		list = append(list, map[string]any{
			"name":     f.Name,
			"size":     f.Size,
			"modified": f.Modified.UTC().Format(time.RFC3339),
		})
	}
	note(w, " files=%d", len(list))
	writeJSON(w, http.StatusOK, map[string]any{"dir": h.cfg.Runs.Dir(), "files": list})
}

// getRun streams one run file. The name is only judged by the runs package; the log
// line gets it as asked for, cleaned.
func (h *handler) getRun(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	note(w, " name=%s", clean(name))
	f, size, err := h.cfg.Runs.Open(name)
	if err != nil {
		writeRunError(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	io.Copy(w, io.LimitReader(f, size))
	note(w, " size=%d", size)
}

// countReader counts what Create takes from the body, for the log line.
type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// putRun writes the body to a new run file; it never replaces one. The body is streamed.
// The log line gets the name asked for and, when the file was saved under another one, that
// name too, both cleaned.
func (h *handler) putRun(w http.ResponseWriter, r *http.Request) {
	limit := h.cfg.Runs.Max
	if limit <= 0 {
		limit = runs.MaxBytes
	}
	body := &countReader{r: http.MaxBytesReader(unwrapped(w), r.Body, limit+1)}
	asked := r.URL.Query().Get("name")
	note(w, " name=%s", clean(asked))
	name, path, err := h.cfg.Runs.Create(asked, body)
	if err != nil {
		writeRunError(w, err)
		return
	}
	if name != asked {
		note(w, " saved=%s", clean(name))
	}
	note(w, " size=%d", body.n)
	writeJSON(w, http.StatusCreated, map[string]any{"name": name, "path": path})
}

// writeRunError answers a failure of the runs folder. The reason goes to the page only: an OS error
// carries the file's path, which holds the runs folder's path, and the log never holds that.
func writeRunError(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, runs.ErrBadName):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": runs.ErrBadName.Error()})
	case errors.Is(err, runs.ErrNoFile):
		writeJSON(w, http.StatusNotFound, map[string]any{"error": runs.ErrNoFile.Error()})
	case errors.Is(err, runs.ErrTooLarge) || errors.As(err, &tooBig):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": runs.ErrTooLarge.Error()})
	default:
		note(w, " error=failed")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"error": "failed", "reason": err.Error()})
	}
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNoSave):
		writeJSON(w, http.StatusNotFound, map[string]any{"error": ErrNoSave.Error()})
	case errors.Is(err, ErrChanged):
		writeJSON(w, http.StatusConflict, map[string]any{"error": ErrChanged.Error()})
	case errors.Is(err, ErrNotSave):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": ErrNotSave.Error()})
	default:
		writeFailed(w, err)
	}
}

func writeFailed(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed", "reason": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	if m, ok := v.(map[string]any); ok {
		if e, ok := m["error"].(string); ok {
			note(w, " error=%s", e)
		}
		if reason, ok := m["reason"].(string); ok {
			note(w, " reason=%s", reason)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
