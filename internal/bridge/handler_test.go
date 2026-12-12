package bridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fredmayor88/acr-car-lab-companion/internal/telemetry"
)

type rig struct {
	t       *testing.T
	store   *Store
	h       http.Handler
	running bool
	gameErr error
	dev     bool

	logMu sync.Mutex
	lines []string // what the handler logged
}

func newRig(t *testing.T, dev bool) *rig {
	t.Helper()
	g := &rig{t: t, store: newStore(t), dev: dev}
	g.h = NewHandler(Config{
		Store:   g.store,
		Version: "0.1.0",
		Port:    48620,
		Dev:     dev,
		GameRunning: func() (bool, error) {
			return g.running, g.gameErr
		},
		Log: func(format string, args ...any) {
			g.logMu.Lock()
			defer g.logMu.Unlock()
			g.lines = append(g.lines, fmt.Sprintf(format, args...))
		},
	})
	return g
}

// logged returns the lines logged so far and forgets them.
func (g *rig) logged() []string {
	g.logMu.Lock()
	defer g.logMu.Unlock()
	lines := g.lines
	g.lines = nil
	return lines
}

func (g *rig) req(method, path, origin, host string, body []byte, ifMatch string) *httptest.ResponseRecorder {
	g.t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if ifMatch != "" {
		r.Header.Set("If-Match", ifMatch)
	}
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, r)
	return w
}

// do sends a request as the site's page, to the first port on 127.0.0.1.
func (g *rig) do(method, path string, body []byte, ifMatch string) *httptest.ResponseRecorder {
	g.t.Helper()
	return g.req(method, path, SiteOrigin, "127.0.0.1:48620", body, ifMatch)
}

func jsonBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body is not JSON: %q: %v", w.Body.String(), err)
	}
	return m
}

func backupCount(t *testing.T, s *Store) int {
	t.Helper()
	entries, err := os.ReadDir(s.BackupDir)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestStatus(t *testing.T) {
	g := newRig(t, false)
	data := validSave("status")
	p := writeSave(t, g.store, data)
	mod := time.Date(2026, 12, 6, 23, 21, 46, 0, time.UTC)
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	w := g.do("GET", "/v1/status", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	want := map[string]any{
		"name":     "acr-car-lab-companion",
		"version":  "0.1.0",
		"protocol": float64(1),
		"game":     map[string]any{"running": false},
		"save": map[string]any{
			"found":    true,
			"etag":     ETag(data),
			"size":     float64(len(data)),
			"modified": "2026-12-06T23:21:46Z",
		},
	}
	if got := jsonBody(t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestStatusReportsRunningGame(t *testing.T) {
	g := newRig(t, false)
	g.running = true
	got := jsonBody(t, g.do("GET", "/v1/status", nil, ""))
	if !reflect.DeepEqual(got["game"], map[string]any{"running": true}) {
		t.Fatalf("game = %v", got["game"])
	}
}

func TestStatusWithoutSaveFolder(t *testing.T) {
	g := newRig(t, false) // SaveDir does not exist
	w := g.do("GET", "/v1/status", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if got := jsonBody(t, w)["save"]; !reflect.DeepEqual(got, map[string]any{"found": false}) {
		t.Fatalf("save = %v", got)
	}
	w = g.do("GET", "/v1/save", nil, "")
	if w.Code != 404 || !reflect.DeepEqual(jsonBody(t, w), map[string]any{"error": "no-save"}) {
		t.Fatalf("GET save: %d %s", w.Code, w.Body)
	}
}

func TestGetSave(t *testing.T) {
	g := newRig(t, false)
	data := validSave("get")
	writeSave(t, g.store, data)
	w := g.do("GET", "/v1/save", nil, "")
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatalf("status %d, body %q", w.Code, w.Body)
	}
	if got := w.Header().Get("ETag"); got != ETag(data) {
		t.Fatalf("ETag = %s", got)
	}
	if got := w.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %s", got)
	}
}

func TestPutSave(t *testing.T) {
	g := newRig(t, false)
	old, fresh := validSave("old"), validSave("new")
	p := writeSave(t, g.store, old)
	w := g.do("PUT", "/v1/save", fresh, ETag(old))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	m := jsonBody(t, w)
	if m["etag"] != ETag(fresh) {
		t.Fatalf("etag = %v", m["etag"])
	}
	backup, _ := m["backup"].(string)
	if !bytes.Equal(mustRead(t, backup), old) {
		t.Fatalf("backup %q does not hold the old bytes", backup)
	}
	if !bytes.Equal(mustRead(t, p), fresh) {
		t.Fatal("save does not hold the new bytes")
	}
}

func TestPutRefusals(t *testing.T) {
	old := validSave("old")
	fresh := validSave("new")
	tests := []struct {
		name    string
		running bool
		save    bool
		body    []byte
		ifMatch string
		status  int
		code    string
	}{
		{"game running", true, true, fresh, ETag(old), 423, "game-running"},
		{"wrong If-Match", false, true, fresh, `"abc"`, 409, "changed"},
		{"no If-Match", false, true, fresh, "", 428, "no-if-match"},
		{"If-Match without quotes", false, true, fresh, strings.Trim(ETag(old), `"`), 409, "changed"},
		{"not a save", false, true, []byte("nope"), ETag(old), 400, "not-a-setups-save"},
		{"no save file", false, false, fresh, ETag(old), 404, "no-save"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t, false)
			g.running = tc.running
			var p string
			if tc.save {
				p = writeSave(t, g.store, old)
			}
			w := g.do("PUT", "/v1/save", tc.body, tc.ifMatch)
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body)
			}
			if got := jsonBody(t, w); !reflect.DeepEqual(got, map[string]any{"error": tc.code}) {
				t.Fatalf("body %v", got)
			}
			if tc.save && !bytes.Equal(mustRead(t, p), old) {
				t.Fatal("save changed")
			}
			if n := backupCount(t, g.store); n != 0 {
				t.Fatalf("%d backups", n)
			}
		})
	}
}

func TestPutBodyOverLimit(t *testing.T) {
	g := newRig(t, false)
	old := validSave("old")
	p := writeSave(t, g.store, old)
	for _, size := range []int{MaxSaveBytes + 1, MaxSaveBytes + 4096} {
		body := append(validSave(""), bytes.Repeat([]byte("x"), size)...)[:size]
		w := g.do("PUT", "/v1/save", body, ETag(old))
		if w.Code != 400 || jsonBody(t, w)["error"] != "not-a-setups-save" {
			t.Fatalf("size %d: %d %s", size, w.Code, w.Body)
		}
	}
	if !bytes.Equal(mustRead(t, p), old) || backupCount(t, g.store) != 0 {
		t.Fatal("something changed")
	}
}

func TestGameCheckFailureRefusesTheWrite(t *testing.T) {
	g := newRig(t, false)
	g.gameErr = errors.New("cannot list processes")
	old := validSave("old")
	p := writeSave(t, g.store, old)
	w := g.do("PUT", "/v1/save", validSave("new"), ETag(old))
	if w.Code != 500 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	m := jsonBody(t, w)
	if m["error"] != "failed" || m["reason"] != "cannot list processes" {
		t.Fatalf("body %v", m)
	}
	if !bytes.Equal(mustRead(t, p), old) || backupCount(t, g.store) != 0 {
		t.Fatal("something changed")
	}
}

func TestOriginAndHost(t *testing.T) {
	tests := []struct {
		name   string
		dev    bool
		origin string
		host   string
		want   int
	}{
		{"site", false, SiteOrigin, "127.0.0.1:48620", 200},
		{"site on localhost host", false, SiteOrigin, "localhost:48620", 200},
		{"no origin", false, "", "127.0.0.1:48620", 403},
		{"null origin", false, "null", "127.0.0.1:48620", 403},
		{"dev null origin", true, "null", "127.0.0.1:48620", 403},
		{"evil origin", false, "https://evil.example", "127.0.0.1:48620", 403},
		{"suffix origin", false, SiteOrigin + ".evil.example", "127.0.0.1:48620", 403},
		{"http site", false, "http://acr-car-lab.fredmayor.me", "127.0.0.1:48620", 403},
		{"evil host", false, SiteOrigin, "evil.example:48620", 403},
		{"wrong port host", false, SiteOrigin, "127.0.0.1:9999", 403},
		{"localhost origin without dev", false, "http://localhost:8123", "127.0.0.1:48620", 403},
		{"dev localhost", true, "http://localhost:8123", "127.0.0.1:48620", 200},
		{"dev 127.0.0.1", true, "http://127.0.0.1:8000", "127.0.0.1:48620", 200},
		{"dev lookalike", true, "http://localhost.evil.example", "127.0.0.1:48620", 403},
		{"dev https localhost", true, "https://localhost:8123", "127.0.0.1:48620", 403},
		{"dev with credentials", true, "http://localhost@evil.example", "127.0.0.1:48620", 403},
		{"dev evil still refused", true, "https://evil.example", "127.0.0.1:48620", 403},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t, tc.dev)
			w := g.req("GET", "/v1/status", tc.origin, tc.host, nil, "")
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestPreflight(t *testing.T) {
	g := newRig(t, false)
	w := g.req("OPTIONS", "/v1/save", SiteOrigin, "127.0.0.1:48620", nil, "")
	if w.Code != 204 {
		t.Fatalf("status %d", w.Code)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":          SiteOrigin,
		"Access-Control-Allow-Methods":         "GET, PUT",
		"Access-Control-Allow-Headers":         "If-Match, Content-Type",
		"Access-Control-Allow-Private-Network": "true",
	}
	for k, v := range want {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	w = g.req("OPTIONS", "/v1/save", "https://evil.example", "127.0.0.1:48620", nil, "")
	if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("foreign preflight: %d, ACAO %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestEveryAnswerHeaders(t *testing.T) {
	g := newRig(t, false)
	old := validSave("old")
	writeSave(t, g.store, old)
	answers := map[string]*httptest.ResponseRecorder{
		"status":    g.do("GET", "/v1/status", nil, ""),
		"get":       g.do("GET", "/v1/save", nil, ""),
		"put ok":    g.do("PUT", "/v1/save", validSave("new"), ETag(old)),
		"put 428":   g.do("PUT", "/v1/save", validSave("x"), ""),
		"put 400":   g.do("PUT", "/v1/save", []byte("nope"), ETag(old)),
		"404":       g.do("GET", "/v1/nope", nil, ""),
		"405":       g.do("DELETE", "/v1/save", nil, ""),
		"preflight": g.req("OPTIONS", "/v1/save", SiteOrigin, "127.0.0.1:48620", nil, ""),
	}
	for name, w := range answers {
		h := w.Header()
		if h.Get("Cache-Control") != "no-store" || h.Get("Vary") != "Origin" ||
			h.Get("Access-Control-Allow-Origin") != SiteOrigin ||
			h.Get("Access-Control-Expose-Headers") != "ETag" {
			t.Errorf("%s (%d): headers %v", name, w.Code, h)
		}
	}
	// a refusal of the origin carries no CORS header but is still uncached
	w := g.req("GET", "/v1/status", "https://evil.example", "127.0.0.1:48620", nil, "")
	h := w.Header()
	if w.Code != 403 || h.Get("Cache-Control") != "no-store" || h.Get("Vary") != "Origin" ||
		h.Get("Access-Control-Allow-Origin") != "" || h.Get("Access-Control-Expose-Headers") != "" {
		t.Fatalf("403 answer: %d %v", w.Code, h)
	}
}

func TestUnknownPathAndMethod(t *testing.T) {
	g := newRig(t, false)
	writeSave(t, g.store, validSave("x"))
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/v1/nope", 404},
		{"GET", "/", 404},
		{"DELETE", "/v1/save", 405},
		{"POST", "/v1/status", 405},
	} {
		if w := g.do(tc.method, tc.path, nil, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(g.store.SaveDir, SaveName)); err != nil {
		t.Fatal(err)
	}
}

func TestNoGameCheckRefusesTheWrite(t *testing.T) {
	store := newStore(t)
	h := NewHandler(Config{Store: store, Version: "0.1.0", Port: 48620}) // GameRunning is nil
	old := validSave("old")
	p := writeSave(t, store, old)
	r := httptest.NewRequest("PUT", "/v1/save", bytes.NewReader(validSave("new")))
	r.Host = "127.0.0.1:48620"
	r.Header.Set("Origin", SiteOrigin)
	r.Header.Set("If-Match", ETag(old))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	m := jsonBody(t, w)
	if m["error"] != "failed" || m["reason"] == "" || m["reason"] == nil {
		t.Fatalf("body %v", m)
	}
	if !bytes.Equal(mustRead(t, p), old) || backupCount(t, store) != 0 {
		t.Fatal("something changed")
	}
}

func TestConcurrentPutsSameIfMatch(t *testing.T) {
	g := newRig(t, false)
	old := validSave("old")
	p := writeSave(t, g.store, old)
	const n = 8
	bodies := make([][]byte, n)
	codes := make([]int, n)
	var ready, wg sync.WaitGroup
	start := make(chan struct{})
	ready.Add(n)
	wg.Add(n)
	for i := range bodies {
		bodies[i] = validSave("new" + string(rune('a'+i)))
		go func() {
			defer wg.Done()
			ready.Done()
			<-start
			codes[i] = g.do("PUT", "/v1/save", bodies[i], ETag(old)).Code
		}()
	}
	ready.Wait()
	close(start)
	wg.Wait()
	winner := -1
	for i, c := range codes {
		switch c {
		case 200:
			if winner >= 0 {
				t.Fatalf("two PUTs answered 200: %v", codes)
			}
			winner = i
		case 409:
		default:
			t.Fatalf("unexpected status in %v", codes)
		}
	}
	if winner < 0 {
		t.Fatalf("no PUT answered 200: %v", codes)
	}
	if !bytes.Equal(mustRead(t, p), bodies[winner]) {
		t.Fatal("the file is not the winner's body")
	}
	entries, err := os.ReadDir(g.store.BackupDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("backups: %v, %v", entries, err)
	}
	if !bytes.Equal(mustRead(t, filepath.Join(g.store.BackupDir, entries[0].Name())), old) {
		t.Fatal("the backup is not the file before")
	}
}

// fakeTelemetry stands in for the recorder.
type fakeTelemetry struct {
	now        int64
	recording  bool
	stretches  []telemetry.Stretch
	keep       int    // what KeepSeconds answers
	data       []byte // what Records appends for stretch 7
	gotID      int
	gotFrom    int64
	gotTo      int64
	gotEvery   int
	gotGfx     bool
	recordsHit int
}

func (f *fakeTelemetry) Index() (int64, bool, []telemetry.Stretch) {
	return f.now, f.recording, f.stretches
}

func (f *fakeTelemetry) KeepSeconds() int { return f.keep }

func (f *fakeTelemetry) Records(dst []byte, id int, from, to int64, every int, graphics bool) ([]byte, bool) {
	f.recordsHit++
	f.gotID, f.gotFrom, f.gotTo, f.gotEvery, f.gotGfx = id, from, to, every, graphics
	if id != 7 {
		return dst, false
	}
	return append(dst, f.data...), true
}

func newTelemetryRig(t *testing.T, f *fakeTelemetry) *rig {
	t.Helper()
	g := newRig(t, false)
	var tel TelemetrySource
	if f != nil {
		tel = f
	}
	g.h = NewHandler(Config{
		Store:     g.store,
		Version:   "0.2.0",
		Port:      48620,
		Telemetry: tel,
		Log: func(format string, args ...any) {
			g.logMu.Lock()
			defer g.logMu.Unlock()
			g.lines = append(g.lines, fmt.Sprintf(format, args...))
		},
	})
	return g
}

func TestTelemetryIndex(t *testing.T) {
	static := bytes.Repeat([]byte{0xAB}, telemetry.StaticBytes)
	f := &fakeTelemetry{now: 123456, recording: true, keep: 1500, stretches: []telemetry.Stretch{{
		ID: 3, FirstTime: 1000, LastTime: 5000, Records: 42,
		StartedAt: time.Date(2026, 12, 7, 13, 5, 9, 0, time.UTC), Static: static,
	}}}
	g := newTelemetryRig(t, f)
	w := g.do("GET", "/v1/telemetry", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
	m := jsonBody(t, w)
	for k, want := range map[string]any{"now": 123456.0, "recordBytes": 808.0, "packetBytes": 800.0, "graphicsBytes": 42.0, "keepSeconds": 1500.0, "recording": true} {
		if m[k] != want {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
	list, ok := m["stretches"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("stretches = %v", m["stretches"])
	}
	s := list[0].(map[string]any)
	want := map[string]any{"id": 3.0, "firstTime": 1000.0, "lastTime": 5000.0, "records": 42.0,
		"startedAt": "2026-12-07T13:05:09Z", "static": base64.StdEncoding.EncodeToString(static)}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("stretch = %v, want %v", s, want)
	}
}

// keepSeconds is the recorder's current length, asked at each answer.
func TestTelemetryIndexKeepSecondsFollowsTheSource(t *testing.T) {
	f := &fakeTelemetry{keep: 900}
	g := newTelemetryRig(t, f)
	for _, keep := range []int{900, 3600, 2400} {
		f.keep = keep
		w := g.do("GET", "/v1/telemetry", nil, "")
		if w.Code != 200 {
			t.Fatalf("status %d", w.Code)
		}
		if got := jsonBody(t, w)["keepSeconds"]; got != float64(keep) {
			t.Errorf("keepSeconds = %v, want %d", got, keep)
		}
	}
}

func TestTelemetryIndexEmptyIsList(t *testing.T) {
	g := newTelemetryRig(t, &fakeTelemetry{})
	w := g.do("GET", "/v1/telemetry", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"stretches":[]`) {
		t.Errorf("body %s", w.Body)
	}
	if jsonBody(t, w)["recording"] != false {
		t.Errorf("recording should be false")
	}
}

func TestTelemetryRecords(t *testing.T) {
	data := bytes.Repeat([]byte{1, 2, 3, 4}, 404) // 1616 bytes: two records
	f := &fakeTelemetry{data: data}
	g := newTelemetryRig(t, f)
	w := g.do("GET", "/v1/telemetry/records?stretch=7&from=-5&to=900&every=3", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("Content-Type %q", ct)
	}
	if cl := w.Header().Get("Content-Length"); cl != "1616" {
		t.Errorf("Content-Length %q", cl)
	}
	if !bytes.Equal(w.Body.Bytes(), data) {
		t.Errorf("body differs")
	}
	if f.gotID != 7 || f.gotFrom != -5 || f.gotTo != 900 || f.gotEvery != 3 {
		t.Errorf("got %d %d %d %d", f.gotID, f.gotFrom, f.gotTo, f.gotEvery)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != SiteOrigin {
		t.Errorf("no CORS header")
	}
}

func TestTelemetryRecordsDefaults(t *testing.T) {
	f := &fakeTelemetry{data: make([]byte, 808)}
	g := newTelemetryRig(t, f)
	w := g.do("GET", "/v1/telemetry/records?stretch=7", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if f.gotFrom != math.MinInt64 || f.gotTo != math.MaxInt64 || f.gotEvery != 1 {
		t.Errorf("defaults: from=%d to=%d every=%d", f.gotFrom, f.gotTo, f.gotEvery)
	}
	g.do("GET", "/v1/telemetry/records?stretch=7&every=1000", nil, "")
	if f.gotEvery != 1000 {
		t.Errorf("every=1000 gave %d", f.gotEvery)
	}
}

func TestTelemetryRecordsEmptyAnswer(t *testing.T) {
	g := newTelemetryRig(t, &fakeTelemetry{})
	w := g.do("GET", "/v1/telemetry/records?stretch=7", nil, "")
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "0" {
		t.Errorf("status %d, length %q, body %d bytes", w.Code, w.Header().Get("Content-Length"), w.Body.Len())
	}
}

func TestTelemetryRecordsBadRequests(t *testing.T) {
	for _, q := range []string{
		"stretch=7&every=0", "stretch=7&every=1001", "stretch=7&every=-1", "stretch=7&every=x",
		"stretch=x", "", "stretch=", "stretch=7&from=1.5", "stretch=7&to=abc", "stretch=7&from=",
		"stretch=1.0", "stretch=7&graphics=2", "stretch=7&graphics=x", "stretch=7&graphics=", "stretch=7&graphics=true",
	} {
		f := &fakeTelemetry{}
		g := newTelemetryRig(t, f)
		w := g.do("GET", "/v1/telemetry/records?"+q, nil, "")
		if w.Code != 400 || jsonBody(t, w)["error"] != "bad-request" {
			t.Errorf("%q: status %d body %s", q, w.Code, w.Body)
		}
		if f.recordsHit != 0 {
			t.Errorf("%q: the recorder was asked", q)
		}
	}
}

func TestTelemetryRecordsUnknownStretch(t *testing.T) {
	g := newTelemetryRig(t, &fakeTelemetry{})
	w := g.do("GET", "/v1/telemetry/records?stretch=8", nil, "")
	if w.Code != 404 || jsonBody(t, w)["error"] != "no-stretch" {
		t.Errorf("status %d body %s", w.Code, w.Body)
	}
}

func TestTelemetryOff(t *testing.T) {
	g := newTelemetryRig(t, nil)
	for _, p := range []string{"/v1/telemetry", "/v1/telemetry/records?stretch=7"} {
		w := g.do("GET", p, nil, "")
		if w.Code != 404 || jsonBody(t, w)["error"] != "not-found" {
			t.Errorf("%s: status %d body %s", p, w.Code, w.Body)
		}
	}
}

func TestTelemetryChecksAndMethods(t *testing.T) {
	g := newTelemetryRig(t, &fakeTelemetry{data: make([]byte, 808)})
	for _, p := range []string{"/v1/telemetry", "/v1/telemetry/records?stretch=7"} {
		if w := g.req("GET", p, "https://evil.example", "127.0.0.1:48620", nil, ""); w.Code != 403 {
			t.Errorf("%s wrong origin: %d", p, w.Code)
		}
		if w := g.req("GET", p, "", "127.0.0.1:48620", nil, ""); w.Code != 403 {
			t.Errorf("%s no origin: %d", p, w.Code)
		}
		if w := g.req("GET", p, SiteOrigin, "evil.example:48620", nil, ""); w.Code != 403 {
			t.Errorf("%s wrong host: %d", p, w.Code)
		}
		for _, m := range []string{"PUT", "POST", "DELETE"} {
			w := g.do(m, p, []byte("x"), "")
			if w.Code != 405 || jsonBody(t, w)["error"] != "method-not-allowed" {
				t.Errorf("%s %s: %d %s", m, p, w.Code, w.Body)
			}
		}
	}
}

func TestTelemetryLogLine(t *testing.T) {
	data := bytes.Repeat([]byte("SECRETDATA"), 80) // 800 bytes
	g := newTelemetryRig(t, &fakeTelemetry{data: data})
	g.do("GET", "/v1/telemetry/records?stretch=7", nil, "")
	lines := g.logged()
	if len(lines) != 1 {
		t.Fatalf("lines: %q", lines)
	}
	if !strings.Contains(lines[0], "-> 200 bytes=800") || strings.Contains(lines[0], "SECRET") {
		t.Errorf("line: %q", lines[0])
	}
	g.do("GET", "/v1/telemetry", nil, "")
	if l := g.logged(); len(l) != 1 || !strings.Contains(l[0], "-> 200") {
		t.Errorf("index line: %q", l)
	}
}

func TestTelemetryRecordsGraphics(t *testing.T) {
	data := bytes.Repeat([]byte{5}, 850*2)
	for _, c := range []struct {
		query string
		want  bool
	}{
		{"stretch=7", false}, {"stretch=7&graphics=0", false}, {"stretch=7&graphics=1", true},
	} {
		f := &fakeTelemetry{data: data}
		g := newTelemetryRig(t, f)
		w := g.do("GET", "/v1/telemetry/records?"+c.query, nil, "")
		if w.Code != 200 {
			t.Fatalf("%s: status %d: %s", c.query, w.Code, w.Body)
		}
		if f.gotGfx != c.want {
			t.Errorf("%s: graphics asked %v, want %v", c.query, f.gotGfx, c.want)
		}
		if cl := w.Header().Get("Content-Length"); cl != strconv.Itoa(len(data)) {
			t.Errorf("%s: Content-Length %q, want %d", c.query, cl, len(data))
		}
		if l := g.logged(); len(l) != 1 || !strings.Contains(l[0], fmt.Sprintf("bytes=%d", len(data))) {
			t.Errorf("%s: log %q", c.query, l)
		}
	}
}
