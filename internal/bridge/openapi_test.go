package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

// doc is the embedded description, read as JSON.
func doc(t *testing.T) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(openAPIFile, &d); err != nil {
		t.Fatalf("openapi.json: %v", err)
	}
	return d
}

// resolve follows a "$ref" inside the description; other values come back as they are.
func resolve(t *testing.T, d map[string]any, v any) map[string]any {
	t.Helper()
	m, _ := v.(map[string]any)
	ref, ok := m["$ref"].(string)
	if !ok {
		return m
	}
	var at any = d
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		next, ok := at.(map[string]any)[part]
		if !ok {
			t.Fatalf("$ref %s does not resolve", ref)
		}
		at = next
	}
	target, ok := at.(map[string]any)
	if !ok {
		t.Fatalf("$ref %s is not an object", ref)
	}
	return target
}

var methods = []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"}

// The parts of the description a small test can check: the version of OpenAPI, info, the servers, every $ref
// resolves, every operation has an id, answers and a description of each answer.
func TestOpenAPIIsValid(t *testing.T) {
	d := doc(t)
	if d["openapi"] != "3.1.0" {
		t.Fatalf("openapi = %v", d["openapi"])
	}
	info := d["info"].(map[string]any)
	if info["title"] == "" || info["version"] == nil {
		t.Fatalf("info = %v", info)
	}
	var servers []string
	for _, s := range d["servers"].([]any) {
		servers = append(servers, s.(map[string]any)["url"].(string))
	}
	var want []string
	for _, p := range Ports {
		want = append(want, fmt.Sprintf("http://127.0.0.1:%d", p))
	}
	if !slices.Equal(servers, want) {
		t.Fatalf("servers %v, want %v", servers, want)
	}
	// every $ref anywhere resolves
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if _, ok := v["$ref"]; ok {
				resolve(t, d, v)
			}
			for _, e := range v {
				walk(e)
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		}
	}
	walk(d)
	ids := map[string]bool{}
	for path, item := range d["paths"].(map[string]any) {
		for method, op := range item.(map[string]any) {
			if !slices.Contains(methods, method) {
				t.Errorf("%s: %q is not a method", path, method)
				continue
			}
			o := op.(map[string]any)
			id, _ := o["operationId"].(string)
			if id == "" || ids[id] {
				t.Errorf("%s %s: operationId %q missing or twice", method, path, id)
			}
			ids[id] = true
			answers, _ := o["responses"].(map[string]any)
			if len(answers) == 0 {
				t.Errorf("%s %s: no responses", method, path)
			}
			for code, a := range answers {
				if r := resolve(t, d, a); r["description"] == nil || r["description"] == "" {
					t.Errorf("%s %s %s: no description", method, path, code)
				}
			}
			for _, p := range o["parameters"].([]any) {
				p := resolve(t, d, p)
				if p["name"] == nil || p["schema"] == nil || !slices.Contains([]any{"query", "header"}, p["in"]) {
					t.Errorf("%s %s: parameter %v", method, path, p)
				}
			}
		}
	}
}

// fullRig is a handler with every part: the save, live data with stretch 7 and a runs folder.
func fullRig(t *testing.T) *rig {
	t.Helper()
	g := newRig(t, false)
	f := &fakeTelemetry{now: 9000000, recording: true, keep: 1500, data: make([]byte, 2*telemetry.RecordBytes),
		stretches: []telemetry.Stretch{{ID: 7, FirstTime: 1000, LastTime: 5000, Records: 2,
			StartedAt: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), Static: make([]byte, telemetry.StaticBytes)}}}
	g.h = NewHandler(Config{Store: g.store, Runs: g.folder, Version: "1.2.3", Port: 48620, Telemetry: f,
		GameRunning: func() (bool, error) { return g.running, g.gameErr }})
	return g
}

// handlerPaths are the paths of every case of the route function's switches in handler.go: a path it serves that the
// description lacks is found too. A case written with a constant must be one this test knows.
func handlerPaths(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("handler.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	from := strings.Index(text, "func (h *handler) route(")
	if from < 0 {
		t.Fatal("no route function in handler.go")
	}
	body := text[from:]
	body = body[:strings.Index(body, "\n}\n")]
	consts := map[string]string{"OpenAPIPath": OpenAPIPath}
	var out []string
	for _, c := range regexp.MustCompile(`(?m)^\s*case\s+(.+):\s*$`).FindAllStringSubmatch(body, -1) {
		for _, v := range strings.Split(c[1], ",") {
			v = strings.TrimSpace(v)
			switch {
			case strings.HasPrefix(v, `"/`):
				out = append(out, strings.Trim(v, `"`))
			case consts[v] != "":
				out = append(out, consts[v])
			case strings.Contains(v, "r.URL.Path =="):
				for _, m := range regexp.MustCompile(`"(/[^"]*)"`).FindAllStringSubmatch(v, -1) {
					out = append(out, m[1])
				}
			case strings.HasPrefix(v, "http.Method"):
				// a case of an inner switch on the method
			default:
				t.Fatalf("a case of route this test cannot read: %q", c[1])
			}
		}
	}
	if len(out) < 7 {
		t.Fatalf("only %d paths found in route: %v", len(out), out)
	}
	return out
}

// Every path and method the handler serves is in the description, and nothing else.
func TestOpenAPIHasEveryPathAndMethod(t *testing.T) {
	d := doc(t)
	documented := map[string]bool{}
	probe := map[string]bool{"/": true, "/v1/nope": true, "/openapi.yaml": true, "/v1": true}
	for path, item := range d["paths"].(map[string]any) {
		probe[path] = true
		for method := range item.(map[string]any) {
			documented[strings.ToUpper(method)+" "+path] = true
		}
	}
	for _, p := range handlerPaths(t) {
		probe[p] = true
	}
	g := fullRig(t)
	writeSave(t, g.store, validSave("x"))
	served := map[string]bool{}
	for path := range probe {
		for _, method := range []string{"GET", "PUT", "POST", "DELETE", "PATCH", "HEAD"} {
			w := g.do(method, path, nil, "")
			notFound := w.Code == 404 && strings.Contains(w.Body.String(), `"not-found"`)
			if w.Code != http.StatusMethodNotAllowed && !notFound {
				served[method+" "+path] = true
			}
		}
	}
	for k := range served {
		if !documented[k] {
			t.Errorf("served, not in openapi.json: %s", k)
		}
	}
	for k := range documented {
		if !served[k] {
			t.Errorf("in openapi.json, not served: %s", k)
		}
	}
}

// Every error id the code gives is in the description, and the description has no other.
func TestOpenAPIHasEveryErrorID(t *testing.T) {
	src, err := os.ReadFile("handler.go")
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]error{"ErrNoSave": ErrNoSave, "ErrChanged": ErrChanged, "ErrNotSave": ErrNotSave,
		"ErrBadName": runs.ErrBadName, "ErrNoFile": runs.ErrNoFile, "ErrTooLarge": runs.ErrTooLarge}
	code := map[string]bool{}
	for _, m := range regexp.MustCompile(`"error":\s*"([a-z-]+)"`).FindAllStringSubmatch(string(src), -1) {
		code[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`"error":\s*(?:runs\.)?(Err\w+)\.Error\(\)`).FindAllStringSubmatch(string(src), -1) {
		e, ok := vars[m[1]]
		if !ok {
			t.Fatalf("handler.go answers with %s: add it to this test", m[1])
		}
		code[e.Error()] = true
	}
	d := doc(t)
	described := map[string]bool{}
	for _, s := range d["components"].(map[string]any)["schemas"].(map[string]any) {
		props, _ := s.(map[string]any)["properties"].(map[string]any)
		e, _ := props["error"].(map[string]any)
		if c, ok := e["const"].(string); ok {
			described[c] = true
		}
		for _, v := range asSlice(e["enum"]) {
			described[v.(string)] = true
		}
	}
	if len(code) < 10 {
		t.Fatalf("only %d error ids found in handler.go: %v", len(code), code)
	}
	for id := range code {
		if !described[id] {
			t.Errorf("error %q is not in openapi.json", id)
		}
	}
	for id := range described {
		if !code[id] {
			t.Errorf("openapi.json names error %q, which the code never gives", id)
		}
	}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// check reports where value does not fit schema: type, const, enum, required, properties, additionalProperties
// false, items, and date-time. A $ref is followed, and the keywords beside it count too.
func check(t *testing.T, d map[string]any, schema map[string]any, value any, where string) {
	t.Helper()
	if _, ok := schema["$ref"]; ok {
		check(t, d, resolve(t, d, schema), value, where)
	}
	if typ, ok := schema["type"].(string); ok && !isType(typ, value) {
		t.Errorf("%s: %v is not %s", where, value, typ)
		return
	}
	if c, ok := schema["const"]; ok && fmt.Sprint(c) != fmt.Sprint(value) {
		t.Errorf("%s: %v, want %v", where, value, c)
	}
	if e, ok := schema["enum"].([]any); ok && !slices.ContainsFunc(e, func(x any) bool { return fmt.Sprint(x) == fmt.Sprint(value) }) {
		t.Errorf("%s: %v is not one of %v", where, value, e)
	}
	if schema["format"] == "date-time" {
		if _, err := time.Parse(time.RFC3339, value.(string)); err != nil {
			t.Errorf("%s: %v", where, err)
		}
	}
	if obj, ok := value.(map[string]any); ok {
		props, _ := schema["properties"].(map[string]any)
		for _, r := range asSlice(schema["required"]) {
			if _, ok := obj[r.(string)]; !ok {
				t.Errorf("%s: no %s", where, r)
			}
		}
		for k, v := range obj {
			p, ok := props[k].(map[string]any)
			if !ok {
				if schema["additionalProperties"] == false {
					t.Errorf("%s: %s is not in openapi.json", where, k)
				}
				continue
			}
			check(t, d, p, v, where+"."+k)
		}
	}
	if list, ok := value.([]any); ok {
		if items, ok := schema["items"].(map[string]any); ok {
			for i, v := range list {
				check(t, d, items, v, fmt.Sprintf("%s[%d]", where, i))
			}
		}
	}
}

func isType(typ string, v any) bool {
	switch typ {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == math.Trunc(f)
	case "number":
		_, ok := v.(float64)
		return ok
	}
	return false
}

// fits checks a real answer against the description: its path and method, its status, its content type, and for
// JSON the body against the schema.
func fits(t *testing.T, method, path string, w *httptest.ResponseRecorder) {
	t.Helper()
	d := doc(t)
	where := fmt.Sprintf("%s %s %d", method, path, w.Code)
	item, ok := d["paths"].(map[string]any)[path].(map[string]any)
	if !ok {
		t.Errorf("%s: no such path", where)
		return
	}
	var a any
	if op, ok := item[strings.ToLower(method)].(map[string]any); ok {
		a, ok = op["responses"].(map[string]any)[fmt.Sprint(w.Code)]
	} else if w.Code == http.StatusMethodNotAllowed {
		// a method the path does not take: the answer the description gives for it in words
		a = map[string]any{"$ref": "#/components/responses/MethodNotAllowed"}
	} else {
		t.Errorf("%s: no such method", where)
		return
	}
	if a == nil {
		t.Errorf("%s: the status is not in openapi.json: %s", where, w.Body)
		return
	}
	content, _ := resolve(t, d, a)["content"].(map[string]any)
	ct := w.Header().Get("Content-Type")
	media, ok := content[ct].(map[string]any)
	if !ok {
		t.Errorf("%s: content type %q is not in openapi.json", where, ct)
		return
	}
	if ct != "application/json" {
		return
	}
	var body any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Errorf("%s: %v", where, err)
		return
	}
	check(t, d, media["schema"].(map[string]any), body, where)
	t.Logf("%s fits", where)
}

// Real answers of the handler have the fields the description names, and no other.
func TestOpenAPIFitsRealAnswers(t *testing.T) {
	g := fullRig(t)
	ask := func(method, path string, body []byte, ifMatch string, want int) {
		t.Helper()
		w := g.do(method, path, body, ifMatch)
		if w.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		fits(t, method, strings.Split(path, "?")[0], w)
	}
	ask("GET", "/v1/status", nil, "", 200) // no save yet
	ask("GET", "/v1/save", nil, "", 404)
	ask("PUT", "/v1/save", validSave("new"), `"x"`, 404)
	old := validSave("old")
	writeSave(t, g.store, old)
	ask("GET", "/v1/status", nil, "", 200)
	ask("GET", "/v1/save", nil, "", 200)
	if g.do("GET", "/v1/save", nil, "").Header().Get("ETag") != ETag(old) {
		t.Error("GET /v1/save: no ETag")
	}
	ask("PUT", "/v1/save", validSave("new"), "", 428)
	ask("PUT", "/v1/save", []byte("nope"), ETag(old), 400)
	ask("PUT", "/v1/save", validSave("new"), `"other"`, 409)
	g.running = true
	ask("PUT", "/v1/save", validSave("new"), ETag(old), 423)
	g.running = false
	ask("PUT", "/v1/save", validSave("new"), ETag(old), 200)
	g.gameErr = errors.New("the game check failed")
	ask("GET", "/v1/status", nil, "", 500)
	g.gameErr = nil
	ask("DELETE", "/v1/save", nil, "", 405)

	ask("GET", "/v1/telemetry", nil, "", 200)
	ask("GET", "/v1/telemetry/records?stretch=7&graphics=1", nil, "", 200)
	ask("GET", "/v1/telemetry/records?stretch=x", nil, "", 400)
	ask("GET", "/v1/telemetry/records?stretch=8", nil, "", 404)

	ask("PUT", runURL("a.acrdrive"), []byte("a run"), "", 201)
	ask("GET", "/v1/runs", nil, "", 200)
	ask("GET", runURL("a.acrdrive"), nil, "", 200)
	ask("GET", runURL("bad"), nil, "", 400)
	ask("PUT", runURL("bad"), []byte("x"), "", 400)
	ask("GET", runURL("missing.acrdrive"), nil, "", 404)
	g.folder.Max = 3
	ask("PUT", runURL("big.acrdrive"), []byte("too long"), "", 413)
	ask("POST", "/v1/runs", nil, "", 405)

	ask("GET", OpenAPIPath, nil, "", 200)
	ask("PUT", OpenAPIPath, nil, "", 405)
	w := g.req("GET", "/v1/status", "https://evil.example", "127.0.0.1:48620", nil, "")
	fits(t, "GET", "/v1/status", w)

	// without live data and without a runs folder
	bare := newRigWith(t, false, nil)
	for _, path := range []string{"/v1/telemetry", "/v1/telemetry/records", "/v1/runs", "/v1/runs/file"} {
		w := bare.do("GET", path, nil, "")
		if w.Code != 404 {
			t.Fatalf("%s = %d", path, w.Code)
		}
		fits(t, "GET", path, w)
	}
	w = bare.do("PUT", runURL("a.acrdrive"), []byte("x"), "")
	fits(t, "PUT", "/v1/runs/file", w)
}

// /openapi.json answers without an Origin, and then without Access-Control-Allow-Origin; with the site's Origin as
// every address; another Origin or Host is refused. The /v1/ addresses still need the Origin.
func TestOpenAPIOriginAndHost(t *testing.T) {
	g := newRig(t, false)
	for _, tc := range []struct {
		name, path, origin, host string
		want                     int
		acao                     string
	}{
		{"no origin", OpenAPIPath, "", "127.0.0.1:48620", 200, ""},
		{"no origin, localhost", OpenAPIPath, "", "localhost:48620", 200, ""},
		{"site", OpenAPIPath, SiteOrigin, "127.0.0.1:48620", 200, SiteOrigin},
		{"other origin", OpenAPIPath, "https://evil.example", "127.0.0.1:48620", 403, ""},
		{"null origin", OpenAPIPath, "null", "127.0.0.1:48620", 403, ""},
		{"other host", OpenAPIPath, "", "evil.example:48620", 403, ""},
		{"other port", OpenAPIPath, "", "127.0.0.1:9999", 403, ""},
		{"status without origin", "/v1/status", "", "127.0.0.1:48620", 403, ""},
		{"save without origin", "/v1/save", "", "127.0.0.1:48620", 403, ""},
		{"runs without origin", "/v1/runs", "", "127.0.0.1:48620", 403, ""},
	} {
		w := g.req("GET", tc.path, tc.origin, tc.host, nil, "")
		_, has := w.Header()["Access-Control-Allow-Origin"]
		if w.Code != tc.want || has != (tc.acao != "") || w.Header().Get("Access-Control-Allow-Origin") != tc.acao {
			t.Errorf("%s: %d, Access-Control-Allow-Origin %q; want %d, %q", tc.name, w.Code,
				w.Header().Get("Access-Control-Allow-Origin"), tc.want, tc.acao)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", tc.name, w.Header().Get("Cache-Control"))
		}
	}
	// a preflight needs an Origin; without one, OPTIONS is a method the description does not take
	if w := g.req("OPTIONS", OpenAPIPath, "", "127.0.0.1:48620", nil, ""); w.Code != 405 {
		t.Errorf("OPTIONS without origin: %d", w.Code)
	}
	if w := g.req("OPTIONS", OpenAPIPath, SiteOrigin, "127.0.0.1:48620", nil, ""); w.Code != 204 {
		t.Errorf("preflight: %d", w.Code)
	}
}

// The served description is the file with the app's version.
func TestOpenAPIServedWithTheVersion(t *testing.T) {
	g := newRig(t, false) // Version 0.1.0
	w := g.req("GET", OpenAPIPath, "", "127.0.0.1:48620", nil, "")
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type %q", ct)
	}
	var served, file map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &served); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(openAPIFile, &file)
	if v := served["info"].(map[string]any)["version"]; v != "0.1.0" {
		t.Fatalf("info.version = %v", v)
	}
	file["info"].(map[string]any)["version"] = "0.1.0"
	a, _ := json.Marshal(served)
	b, _ := json.Marshal(file)
	if !bytes.Equal(a, b) {
		t.Fatal("the served description differs from the file in more than info.version")
	}
}
