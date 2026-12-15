package drives

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCheckName(t *testing.T) {
	legal := []string{
		"a.acrdrive",
		"A b - c 2026-12-07 17-05 2m40.127s.ACRDRIVE",
		strings.Repeat("é", 200-len(Ext)) + Ext,
	}
	for _, n := range legal {
		if err := CheckName(n); err != nil {
			t.Errorf("CheckName(%q) = %v, want nil", n, err)
		}
	}
	bad := []string{
		"", ".acrdrive", "a.txt", "a", "../a.acrdrive", "a/b.acrdrive", `a\b.acrdrive`,
		"C:a.acrdrive", "a?.acrdrive", "a\x00.acrdrive", "a .acrdrive", "a..acrdrive",
		"NUL.acrdrive", "com1.acrdrive", "con.x.acrdrive", "a\x7f.acrdrive", "a\n.acrdrive",
		"a<b.acrdrive", "a>b.acrdrive", `a"b.acrdrive`, "a|b.acrdrive", "a*b.acrdrive",
		"LPT9.acrdrive", "Aux.acrdrive", "Prn.acrdrive",
		strings.Repeat("é", 201-len(Ext)) + Ext,
	}
	for _, n := range bad {
		if err := CheckName(n); !errors.Is(err, ErrBadName) {
			t.Errorf("CheckName(%q) = %v, want ErrBadName", n, err)
		}
	}
	if err := CheckName("console.acrdrive"); err != nil {
		t.Errorf("console is not a device name: %v", err)
	}
}

func put(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func names(files []File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

func TestListMissingFolder(t *testing.T) {
	f := New(filepath.Join(t.TempDir(), "nope"))
	files, err := f.List()
	if err != nil || len(files) != 0 {
		t.Fatalf("List = %v, %v; want empty, nil", files, err)
	}
}

func TestListFiltersAndOrders(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	set := func(name string, age time.Duration) {
		p := put(t, dir, name, "x")
		if err := os.Chtimes(p, base.Add(age), base.Add(age)); err != nil {
			t.Fatal(err)
		}
	}
	set("old.acrdrive", 0)
	set("new.ACRDRIVE", time.Hour)
	set("b.acrdrive", 30*time.Minute)
	set("a.acrdrive", 30*time.Minute)
	set("note.txt", 2*time.Hour)
	set(".drive-123.tmp", 3*time.Hour)
	if err := os.Mkdir(filepath.Join(dir, "x.acrdrive"), 0o755); err != nil {
		t.Fatal(err)
	}
	files, err := New(dir).List()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(files), "|")
	want := "new.ACRDRIVE|a.acrdrive|b.acrdrive|old.acrdrive"
	if got != want {
		t.Fatalf("List = %s, want %s", got, want)
	}
	if files[0].Size != 1 || !files[0].Modified.Equal(base.Add(time.Hour)) {
		t.Fatalf("bad size or time: %+v", files[0])
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a.acrdrive", "hello")
	if err := os.Mkdir(filepath.Join(dir, "d.acrdrive"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := New(dir)
	fh, size, err := f.Open("a.acrdrive")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	b, _ := io.ReadAll(fh)
	if string(b) != "hello" || size != 5 {
		t.Fatalf("got %q, %d", b, size)
	}
	if _, _, err := f.Open("missing.acrdrive"); !errors.Is(err, ErrNoFile) {
		t.Fatalf("missing: %v", err)
	}
	if _, _, err := f.Open("d.acrdrive"); !errors.Is(err, ErrNoFile) {
		t.Fatalf("folder: %v", err)
	}
	if _, _, err := f.Open("../a.acrdrive"); !errors.Is(err, ErrBadName) {
		t.Fatalf("bad name: %v", err)
	}
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestCreateNeverReplaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub", "drives")
	f := New(dir)
	want := []string{"x.acrdrive", "x (2).acrdrive", "x (3).acrdrive"}
	for i, w := range want {
		written, path, err := f.Create("x.acrdrive", strings.NewReader(fmt.Sprint("body", i)))
		if err != nil || written != w {
			t.Fatalf("create %d: %q, %v", i, written, err)
		}
		if !filepath.IsAbs(path) || filepath.Base(path) != w {
			t.Fatalf("path %q", path)
		}
		b, _ := os.ReadFile(path)
		if string(b) != fmt.Sprint("body", i) {
			t.Fatalf("%s holds %q", w, b)
		}
	}
	if got := len(entries(t, dir)); got != 3 {
		t.Fatalf("%d entries", got)
	}
}

func TestCreateCaseCountsAsTaken(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "X.ACRDRIVE", "other program")
	written, _, err := New(dir).Create("x.acrdrive", strings.NewReader("new"))
	if err != nil {
		t.Fatal(err)
	}
	if written != "x (2).acrdrive" {
		t.Skipf("file system is case sensitive (got %q)", written)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "X.ACRDRIVE"))
	if string(b) != "other program" {
		t.Fatalf("existing file changed: %q", b)
	}
}

func TestCreateBadNameTouchesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	_, _, err := New(dir).Create("../a.acrdrive", strings.NewReader("x"))
	if !errors.Is(err, ErrBadName) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder was made: %v", err)
	}
}

func TestCreateTooLarge(t *testing.T) {
	dir := t.TempDir()
	f := New(dir)
	f.Max = 10
	if _, _, err := f.Create("ok.acrdrive", strings.NewReader("0123456789")); err != nil {
		t.Fatalf("exactly at the limit: %v", err)
	}
	_, _, err := f.Create("big.acrdrive", strings.NewReader("0123456789A"))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	if got := entries(t, dir); len(got) != 1 || got[0] != "ok.acrdrive" {
		t.Fatalf("entries: %v", got)
	}
}

type failing struct{ sent bool }

func (r *failing) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "half"), nil
	}
	return 0, errors.New("link dropped")
}

func TestCreateReadFailure(t *testing.T) {
	dir := t.TempDir()
	_, _, err := New(dir).Create("a.acrdrive", &failing{})
	if err == nil || !strings.Contains(err.Error(), "link dropped") ||
		errors.Is(err, ErrTooLarge) || errors.Is(err, ErrBadName) {
		t.Fatalf("got %v", err)
	}
	if got := entries(t, dir); len(got) != 0 {
		t.Fatalf("entries: %v", got)
	}
}

func TestCreateConcurrent(t *testing.T) {
	dir := t.TempDir()
	f := New(dir)
	const n = 20
	var wg sync.WaitGroup
	var mu sync.Mutex
	used := map[string]string{}
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf("body-%d-%s", i, bytes.Repeat([]byte("z"), 1000))
			w, _, err := f.Create("same.acrdrive", strings.NewReader(body))
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			used[w] = body
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if len(used) != n {
		t.Fatalf("%d distinct names, want %d", len(used), n)
	}
	if got := len(entries(t, dir)); got != n {
		t.Fatalf("%d entries, want %d", got, n)
	}
	for name, body := range used {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != body {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestCreateLongNameStaysLegal(t *testing.T) {
	dir := t.TempDir()
	f := New(dir)
	name := strings.Repeat("é", 200-len(Ext)) + Ext
	if _, _, err := f.Create(name, strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}
	written, _, err := f.Create(name, strings.NewReader("second"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(written)); n > 200 || CheckName(written) != nil || written == name {
		t.Fatalf("written %q (%d runes)", written, n)
	}
	fh, _, err := f.Open(written)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	b, _ := io.ReadAll(fh)
	if string(b) != "second" {
		t.Fatalf("got %q", b)
	}
}

func TestListSkipsIllegalNames(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "ok.acrdrive", "x")
	put(t, dir, "a .acrdrive", "x")
	put(t, dir, strings.Repeat("a", 201)+Ext, "x")
	files, err := New(dir).List()
	if err != nil || len(files) != 1 || files[0].Name != "ok.acrdrive" {
		t.Fatalf("List = %v, %v", files, err)
	}
}
