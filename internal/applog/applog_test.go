package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixedClock() time.Time { return time.Date(2026, 12, 7, 9, 5, 3, 0, time.Local) }

func readLog(t *testing.T, l *Log) string {
	t.Helper()
	b, err := os.ReadFile(l.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLineFormat(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "app")
	l := Open(dir, fixedClock, nil)
	defer l.Close()
	if l.Path() != filepath.Join(dir, "companion.log") {
		t.Fatalf("Path = %q", l.Path())
	}
	l.Printf("started version=%s port=%d", "0.1.0", 48620)
	l.Printf("quit")
	want := "2026-12-07 09:05:03 started version=0.1.0 port=48620\n2026-12-07 09:05:03 quit\n"
	if got := readLog(t, l); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestNewlineInsideMessage(t *testing.T) {
	l := Open(t.TempDir(), fixedClock, nil)
	defer l.Close()
	l.Printf("a\nb\r\nc\rd")
	want := "2026-12-07 09:05:03 a b c d\n"
	if got := readLog(t, l); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestHiding(t *testing.T) {
	hide := map[string]string{
		`C:\Users\Somebody`:               "%USERPROFILE%",
		`C:\Users\Somebody\AppData\Local`: "%LOCALAPPDATA%",
		"":                                "never used",
	}
	l := Open(t.TempDir(), fixedClock, hide)
	defer l.Close()
	l.Printf(`save folder: c:\users\SOMEBODY\appdata\local\acr and C:\USERS\somebody\Desktop`)
	want := "2026-12-07 09:05:03 save folder: %LOCALAPPDATA%\\acr and %USERPROFILE%\\Desktop\n"
	if got := readLog(t, l); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestRotation(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, fixedClock, nil)
	defer l.Close()
	old := filepath.Join(dir, "companion-old.log")
	if err := os.WriteFile(old, []byte("earlier\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 1<<20) + "\n" // 1048577 bytes: larger than 1 MiB
	if err := os.WriteFile(l.Path(), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	l.Printf("new line")
	if got := readLog(t, l); got != "2026-12-07 09:05:03 new line\n" {
		t.Fatalf("new file holds %d bytes, want only the new line", len(got))
	}
	b, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != big {
		t.Fatalf("old file holds %d bytes, want the %d of the full file", len(b), len(big))
	}
}

func TestOtherName(t *testing.T) {
	dir := t.TempDir()
	hide := map[string]string{`C:\Users\Somebody`: "%USERPROFILE%"}
	l := OpenNamed(dir, "mcp", fixedClock, hide)
	defer l.Close()
	if l.Path() != filepath.Join(dir, "mcp.log") {
		t.Fatalf("Path = %q", l.Path())
	}
	big := strings.Repeat("x", 1<<20) + "\n"
	if err := os.WriteFile(l.Path(), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	l.Printf(`failed: open C:\Users\Somebody\Documents\x.acrdrive`)
	if got := readLog(t, l); got != "2026-12-07 09:05:03 failed: open %USERPROFILE%\\Documents\\x.acrdrive\n" {
		t.Fatalf("got %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "mcp-old.log")); err != nil || string(b) != big {
		t.Fatalf("old file: %d bytes, %v", len(b), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "companion.log")); !os.IsNotExist(err) {
		t.Fatalf("companion.log exists or stat failed: %v", err)
	}
}

// Words are hidden only as whole words: a letter or digit right before or after the match means it is not the name.
// Any letter case; the folders of the hide map are hidden anywhere, as before, and first.
func TestHidingWholeWords(t *testing.T) {
	hide := map[string]string{`C:\Users\Al`: "%USERPROFILE%"}
	words := map[string]string{"Al": "%USERNAME%", "Some Body": "%USERNAME%"}
	dir := t.TempDir()
	l := OpenHiding(dir, "mcp", fixedClock, hide, words)
	defer l.Close()
	for _, c := range []struct{ in, want string }{
		{"Also a total of 2 calls", "Also a total of 2 calls"}, // inside words
		{"Al", "%USERNAME%"},           // alone
		{"by al.", "by %USERNAME%."},   // any letter case
		{"AL said", "%USERNAME% said"}, //
		{`open D:\Data\al\x.acrdrive`, `open D:\Data\%USERNAME%\x.acrdrive`}, // in a path
		{"Al's run", "%USERNAME%'s run"},                                     // beside an apostrophe
		{"al_x and x_al", "%USERNAME%_x and x_%USERNAME%"},                   // beside an underscore: hidden
		{"al2 2al Ñal alé", "al2 2al Ñal alé"},                               // digits and other letters
		{"talal al", "talal %USERNAME%"},                                     // a whole word after parts of words
		{`C:\Users\Al\x`, `%USERPROFILE%\x`},                                 // the folder first
		{"Some Body and somebody", "%USERNAME% and somebody"},                //
	} {
		if got := l.hidden(c.in); got != c.want {
			t.Errorf("hidden(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	l.Printf("al: Also")
	if got := readLog(t, l); got != "2026-12-07 09:05:03 %USERNAME%: Also\n" {
		t.Errorf("the line: %q", got)
	}
	// OpenNamed hides no words
	n := OpenNamed(dir, "other", fixedClock, hide)
	defer n.Close()
	if got := n.hidden("Al"); got != "Al" {
		t.Errorf("OpenNamed: %q", got)
	}
}

// Where the longer key matches but is not a whole word, a shorter key at the same start still can be.
func TestHidingTheShorterKeyAtTheSameStart(t *testing.T) {
	words := map[string]string{"somebody": "%USERNAME%", "somebody.DESKTOP-12AB": "%USERNAME%.%COMPUTERNAME%"}
	l := OpenHiding(t.TempDir(), "mcp", fixedClock, nil, words)
	defer l.Close()
	for _, c := range []struct{ in, want string }{
		{"somebody.DESKTOP-12AB", "%USERNAME%.%COMPUTERNAME%"},                             // the longer key, whole
		{"somebody.desktop-12ab said", "%USERNAME%.%COMPUTERNAME% said"},                   // any letter case
		{"somebody.DESKTOP-12ABc", "%USERNAME%.DESKTOP-12ABc"},                             // the longer one is part of a word: the shorter is whole
		{"Somebody.DESKTOP-12AB7 and somebody", "%USERNAME%.DESKTOP-12AB7 and %USERNAME%"}, //
		{"xsomebody.DESKTOP-12ABc somebodyx", "xsomebody.DESKTOP-12ABc somebodyx"},         // neither is whole
		{"somebody.DESKTOP-12ABc.somebody.DESKTOP-12AB", "%USERNAME%.DESKTOP-12ABc.%USERNAME%.%COMPUTERNAME%"},
	} {
		if got := l.hidden(c.in); got != c.want {
			t.Errorf("hidden(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNoRotationAtExactly1MiB(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, fixedClock, nil)
	defer l.Close()
	full := strings.Repeat("x", 1<<20-1) + "\n" // exactly 1048576 bytes
	if err := os.WriteFile(l.Path(), []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	l.Printf("one more")
	if _, err := os.Stat(filepath.Join(dir, "companion-old.log")); !os.IsNotExist(err) {
		t.Fatalf("old file exists or stat failed: %v", err)
	}
}

func TestRecent(t *testing.T) {
	l := Open(t.TempDir(), fixedClock, nil)
	defer l.Close()
	if got := l.Recent(3); got != "" {
		t.Fatalf("Recent of no file = %q", got)
	}
	l.Printf("one")
	l.Printf("two")
	if got, want := l.Recent(3), "2026-12-07 09:05:03 one\n2026-12-07 09:05:03 two\n"; got != want {
		t.Fatalf("fewer: got %q want %q", got, want)
	}
	l.Printf("three")
	l.Printf("four")
	want := "2026-12-07 09:05:03 two\n2026-12-07 09:05:03 three\n2026-12-07 09:05:03 four\n"
	if got := l.Recent(3); got != want {
		t.Fatalf("more: got %q want %q", got, want)
	}
}

func TestConcurrentPrintf(t *testing.T) {
	l := Open(t.TempDir(), fixedClock, nil)
	defer l.Close()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				l.Printf("writer %d line %d", i, j)
			}
		}()
	}
	wg.Wait()
	lines := strings.Split(strings.TrimSuffix(readLog(t, l), "\n"), "\n")
	if len(lines) != 1000 {
		t.Fatalf("%d lines, want 1000", len(lines))
	}
	seen := map[string]bool{}
	for _, line := range lines {
		var i, j int
		if _, err := fmt.Sscanf(line, "2026-12-07 09:05:03 writer %d line %d", &i, &j); err != nil {
			t.Fatalf("broken line %q: %v", line, err)
		}
		seen[line] = true
	}
	if len(seen) != 1000 {
		t.Fatalf("%d different lines, want 1000", len(seen))
	}
}

func TestCannotOpen(t *testing.T) {
	base := t.TempDir()
	file := filepath.Join(base, "a-file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l := Open(filepath.Join(file, "app"), fixedClock, map[string]string{base: "%BASE%"})
	defer l.Close()
	l.Printf("goes nowhere")
	got := l.Recent(200)
	if !strings.HasPrefix(got, "The log could not be opened: ") || !strings.HasSuffix(got, "\n") ||
		strings.Count(got, "\n") != 1 {
		t.Fatalf("Recent = %q", got)
	}
	if strings.Contains(strings.ToLower(got), strings.ToLower(base)) || !strings.Contains(got, "%BASE%") {
		t.Fatalf("Recent does not hide the folder: %q", got)
	}
}

func TestEmptyDirCannotOpen(t *testing.T) {
	l := Open("", fixedClock, nil)
	defer l.Close()
	l.Printf("goes nowhere")
	if got := l.Recent(200); !strings.HasPrefix(got, "The log could not be opened: ") {
		t.Fatalf("Recent = %q", got)
	}
}

// blockRename puts a folder where companion-old.log goes, so the rename fails until it is removed.
func blockRename(t *testing.T, dir string) string {
	t.Helper()
	old := filepath.Join(dir, "companion-old.log")
	if err := os.Mkdir(old, 0o755); err != nil {
		t.Fatal(err)
	}
	return old
}

func TestRotationWhenRenameFails(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, fixedClock, nil)
	defer l.Close()
	old := blockRename(t, dir)
	big := strings.Repeat("x", 1<<20) + "\n" // just over 1 MiB
	if err := os.WriteFile(l.Path(), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	l.Printf("new line")
	want := big + "2026-12-07 09:05:03 new line\n"
	if got := readLog(t, l); got != want {
		t.Fatalf("file holds %d bytes, want %d: nothing lost, the new line appended", len(got), len(want))
	}

	// The rename works again: the next write rotates.
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	l.Printf("later")
	if got := readLog(t, l); got != "2026-12-07 09:05:03 later\n" {
		t.Fatalf("new file holds %d bytes, want only the later line", len(got))
	}
	b, err := os.ReadFile(old)
	if err != nil || string(b) != want {
		t.Fatalf("old file holds %d bytes (%v), want %d", len(b), err, len(want))
	}
}

func TestRenameFailsAtExactly2MiB(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, fixedClock, nil)
	defer l.Close()
	blockRename(t, dir)
	full := strings.Repeat("x", 2<<20-1) + "\n" // exactly 2097152 bytes: not larger than 2 MiB
	if err := os.WriteFile(l.Path(), []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	l.Printf("one more")
	if got := readLog(t, l); len(got) != len(full)+len("2026-12-07 09:05:03 one more\n") {
		t.Fatalf("file holds %d bytes, want the full file plus the new line", len(got))
	}
}

func TestRenameFailsOver2MiB(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, fixedClock, nil)
	defer l.Close()
	blockRename(t, dir)
	huge := strings.Repeat("x", 2<<20) + "\n" // 2097153 bytes: larger than 2 MiB
	if err := os.WriteFile(l.Path(), []byte(huge), 0o644); err != nil {
		t.Fatal(err)
	}
	l.Printf("new line")
	if got := readLog(t, l); got != "2026-12-07 09:05:03 new line\n" {
		t.Fatalf("file holds %d bytes, want only the new line", len(got))
	}
}

func TestRecentDropsNUL(t *testing.T) {
	l := Open(t.TempDir(), fixedClock, nil)
	defer l.Close()
	l.Printf("before")
	f, err := os.OpenFile(l.Path(), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("\x00\x00\x00\x00"))
	f.Close()
	l.Printf("after")
	want := "2026-12-07 09:05:03 before\n2026-12-07 09:05:03 after\n"
	if got := l.Recent(200); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
