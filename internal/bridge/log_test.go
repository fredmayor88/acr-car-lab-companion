package bridge

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fredmayor88/acr-car-lab-companion/internal/applog"
	"github.com/fredmayor88/acr-car-lab-companion/internal/drives"
)

const site = "origin=" + SiteOrigin + " host=127.0.0.1:48620"

func oneLine(t *testing.T, g *rig) string {
	t.Helper()
	lines := g.logged()
	if len(lines) != 1 {
		t.Fatalf("logged %d lines, want 1: %q", len(lines), lines)
	}
	return lines[0]
}

func TestLogStatus(t *testing.T) {
	g := newRig(t, false)
	writeSave(t, g.store, validSave("status"))
	g.do("GET", "/v1/status", nil, "")
	if got, want := oneLine(t, g), "GET /v1/status "+site+" -> 200 game=not-running save=found"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	g.running = true
	g.store.SaveDir = t.TempDir()
	g.do("GET", "/v1/status", nil, "")
	if got, want := oneLine(t, g), "GET /v1/status "+site+" -> 200 game=running save=missing"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLogHostileOrigin(t *testing.T) {
	g := newRig(t, false)
	g.req("GET", "/v1/status", "evil\r\nfake line", "127.0.0.1:48620", nil, "")
	want := "GET /v1/status origin=evilfake line host=127.0.0.1:48620 -> 403 error=forbidden"
	if got := oneLine(t, g); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	// NEL, line separator, paragraph separator, right-to-left override, zero-width space, DEL.
	g.req("GET", "/v1/status", "a\u0085b\u2028c\u2029d\u202ee\u200bf\x7f", "127.0.0.1:48620", nil, "")
	want = "GET /v1/status origin=abcdef host=127.0.0.1:48620 -> 403 error=forbidden"
	if got := oneLine(t, g); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	long := strings.Repeat("a", 500)
	g.req("GET", "/v1/status", long, "127.0.0.1:48620", nil, "")
	want = "GET /v1/status origin=" + strings.Repeat("a", 200) + " host=127.0.0.1:48620 -> 403 error=forbidden"
	if got := oneLine(t, g); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLogCleansEveryField(t *testing.T) {
	g := newRig(t, false)
	r := httptest.NewRequest("GET", "/v1/status", nil)
	r.Method = "G\x00ET\x7f"
	r.URL.Path = "/v1/\x1b[31m" + strings.Repeat("p", 300)
	r.Host = "h\tost" + strings.Repeat("h", 300)
	g.h.ServeHTTP(httptest.NewRecorder(), r)
	line := oneLine(t, g)
	for _, c := range line {
		if c < 0x20 || c == 0x7f {
			t.Fatalf("control character %#x in %q", c, line)
		}
	}
	want := fmt.Sprintf("GET /v1/[31m%s origin=- host=host%s -> 403 error=forbidden",
		strings.Repeat("p", 200-len("/v1/[31m")), strings.Repeat("h", 200-len("host")))
	if line != want {
		t.Fatalf("got  %q\nwant %q", line, want)
	}
}

func TestLogPutThatWrote(t *testing.T) {
	g := newRig(t, false)
	old := validSave("old")
	writeSave(t, g.store, old)
	fresh := validSave("fresh data")
	w := g.do("PUT", "/v1/save", fresh, ETag(old))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	want := fmt.Sprintf("PUT /v1/save %s -> 200 backup=CarSetupsDataSaveSlot_2026-12-06_23-21-46.sav bytes=%d",
		site, len(fresh))
	line := oneLine(t, g)
	if line != want {
		t.Fatalf("got  %q\nwant %q", line, want)
	}
	if strings.Contains(line, ETag(fresh)) || strings.Contains(line, ETag(old)) {
		t.Fatalf("the ETag is in the log: %q", line)
	}
}

func TestLogGetSaveHasNoContentsOrETag(t *testing.T) {
	g := newRig(t, false)
	data := validSave("secret-setup")
	writeSave(t, g.store, data)
	g.do("GET", "/v1/save", nil, "")
	line := oneLine(t, g)
	if line != "GET /v1/save "+site+" -> 200" {
		t.Fatalf("got %q", line)
	}
}

func TestLogGameRunning(t *testing.T) {
	g := newRig(t, false)
	old := validSave("old")
	writeSave(t, g.store, old)
	g.running = true
	g.do("PUT", "/v1/save", validSave("new"), ETag(old))
	if got, want := oneLine(t, g), "PUT /v1/save "+site+" -> 423 error=game-running"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLogFailureReason(t *testing.T) {
	g := newRig(t, false)
	g.gameErr = errors.New("snapshot\nbroke")
	g.do("GET", "/v1/status", nil, "")
	if got, want := oneLine(t, g), "GET /v1/status "+site+" -> 500 error=failed reason=snapshot\nbroke"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLogOptionsAndNotFound(t *testing.T) {
	g := newRig(t, false)
	g.do("OPTIONS", "/v1/save", nil, "")
	g.do("GET", "/nope", nil, "")
	lines := g.logged()
	want := []string{
		"OPTIONS /v1/save " + site + " -> 204",
		"GET /nope " + site + " -> 404 error=not-found",
	}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("got  %q\nwant %q", lines, want)
	}
}

func TestNilLogDoesNotPanic(t *testing.T) {
	s := newStore(t)
	h := NewHandler(Config{Store: s, Version: "0.1.0", Port: 48620,
		GameRunning: func() (bool, error) { return false, nil }})
	r := httptest.NewRequest("GET", "/v1/status", nil)
	r.Host = "127.0.0.1:48620"
	r.Header.Set("Origin", SiteOrigin)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
}

// The bridge logs the requested drive name as sent; the app's log writer, given the home
// folder to hide (as main.go does), puts its placeholder in place of the folder.
func TestLogHidesHomeFolderInDriveName(t *testing.T) {
	home := `C:\Users\someone`
	lg := applog.Open(t.TempDir(), func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) },
		map[string]string{home: "%USERPROFILE%", "C:/Users/someone": "%USERPROFILE%"})
	defer lg.Close()
	h := NewHandler(Config{
		Store: newStore(t), Drives: drives.New(t.TempDir()), Version: "0.1.0", Port: 48620,
		GameRunning: func() (bool, error) { return false, nil },
		Log:         lg.Printf,
	})
	for _, name := range []string{home + `\x.acrdrive`, `c:/users/SOMEONE/y.acrdrive`} {
		r := httptest.NewRequest("GET", driveURL(name), nil)
		r.Host = "127.0.0.1:48620"
		r.Header.Set("Origin", SiteOrigin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%q: status %d", name, w.Code)
		}
	}
	got := lg.Recent(10)
	want := "2026-12-15 10:00:00 GET /v1/drives/file " + site + ` -> 400 name=%USERPROFILE%\x.acrdrive error=bad-name` + "\n" +
		"2026-12-15 10:00:00 GET /v1/drives/file " + site + " -> 400 name=%USERPROFILE%/y.acrdrive error=bad-name\n"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if strings.Contains(strings.ToLower(got), "someone") {
		t.Fatalf("the home folder is in the log: %q", got)
	}
}
