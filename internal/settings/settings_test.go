package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDefaults(t *testing.T) {
	if FileName != "settings.json" {
		t.Fatalf("FileName = %q", FileName)
	}
	if d := Defaults(); d.KeepMinutes != 25 {
		t.Fatalf("Defaults() = %+v", d)
	}
}

func TestLoadNoFile(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil || s != Defaults() {
		t.Fatalf("no file: %+v, %v; want the defaults, no error", s, err)
	}
	s, err = Load(filepath.Join(t.TempDir(), "not-made-yet"))
	if err != nil || s != Defaults() {
		t.Fatalf("no folder: %+v, %v; want the defaults, no error", s, err)
	}
}

func TestLoadGoodFile(t *testing.T) {
	for content, want := range map[string]int{
		"{\n  \"keepMinutes\": 40\n}\n":          40,
		`{"keepMinutes": 15}`:                    15,
		`{"keepMinutes": 60}`:                    60,
		`{"keepMinutes": 30.0}`:                  30,
		`{"other": [1, 2], "keepMinutes": 25}`:   25, // unknown keys are ignored
		`{"keepMinutes": 50, "keepMinutes": 20}`: 20,
	} {
		dir := t.TempDir()
		write(t, dir, content)
		s, err := Load(dir)
		if err != nil || s.KeepMinutes != want {
			t.Errorf("%q: %+v, %v; want %d", content, s, err, want)
		}
	}
}

func TestLoadBadFile(t *testing.T) {
	cases := map[string]string{ // content: a word the error must hold
		"not json":                  "settings.json",
		"":                          "settings.json",
		`[25]`:                      "settings.json",
		`{"keepMinutes": "25"}`:     "whole number",
		`{"keepMinutes": 14}`:       "15 to 60",
		`{"keepMinutes": 61}`:       "15 to 60",
		`{"keepMinutes": 25.5}`:     "whole number",
		`{"keepMinutes": null}`:     "whole number",
		`{"keepMinutes": true}`:     "whole number",
		`{}`:                        "keepMinutes",
		`{"keep": 30}`:              "keepMinutes",
		`{"keepMinutes": 30} extra`: "settings.json",
	}
	for content, word := range cases {
		dir := t.TempDir()
		write(t, dir, content)
		s, err := Load(dir)
		if s != Defaults() {
			t.Errorf("%q: %+v, want the defaults", content, s)
		}
		if err == nil || !strings.Contains(err.Error(), word) {
			t.Errorf("%q: error %v, want one that says %q", content, err, word)
		}
	}
}

func jsonPath(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }

func TestLoadGoodRunsDir(t *testing.T) {
	d := filepath.Join(t.TempDir(), "d")
	for content, want := range map[string]Settings{
		`{"keepMinutes": 30, "runsDir": "` + jsonPath(d) + `"}`: {KeepMinutes: 30, RunsDir: d},
		`{"keepMinutes": 30, "runsDir": ""}`:                    {KeepMinutes: 30},
		`{"keepMinutes": 30, "runsDir": null}`:                  {KeepMinutes: 30},
		`{"keepMinutes": 30}`:                                   {KeepMinutes: 30},
	} {
		dir := t.TempDir()
		write(t, dir, content)
		s, err := Load(dir)
		if err != nil || s != want {
			t.Errorf("%q: %+v, %v; want %+v, no error", content, s, err, want)
		}
	}
}

// The key of earlier versions, drivesDir, is not read: it is ignored like any unknown key, and the
// runs folder is the default one.
func TestLoadOldDrivesDirKeyIsIgnored(t *testing.T) {
	d := jsonPath(filepath.Join(t.TempDir(), "d"))
	dir := t.TempDir()
	write(t, dir, `{"keepMinutes": 30, "drivesDir": "`+d+`"}`)
	if s, err := Load(dir); err != nil || s != (Settings{KeepMinutes: 30}) {
		t.Fatalf("got %+v, %v; want {30, \"\"}, no error", s, err)
	}
	// Only the old key: the missing keepMinutes is reported, the old key is not.
	write(t, dir, `{"drivesDir": "`+d+`"}`)
	s, err := Load(dir)
	if s != Defaults() || err == nil || strings.Contains(err.Error(), "drivesDir") {
		t.Fatalf("got %+v, %v; want the defaults and an error about keepMinutes only", s, err)
	}
}

// The error says what is wrong, never the value: a path can hold the Windows user name, and the
// doubled backslashes of JSON would not be hidden in the log.
func TestLoadBadRunsDir(t *testing.T) {
	notPath := FileName + ": runsDir is not an absolute path"
	notText := FileName + ": runsDir is not text"
	cases := map[string]string{
		`"runs"`:              notPath,
		`"\\foo"`:             notPath, // rooted, but without a drive
		`"C:foo"`:             notPath, // a drive, but not rooted
		`"Users\\Name\\Docs"`: notPath,
		`5`:                   notText,
		`true`:                notText,
		`["x"]`:               notText,
		`{}`:                  notText,
	}
	for bad, want := range cases {
		dir := t.TempDir()
		write(t, dir, `{"keepMinutes": 30, "runsDir": `+bad+`}`)
		s, err := Load(dir)
		if s != (Settings{KeepMinutes: 30}) {
			t.Errorf("runsDir %s: %+v, want {30, \"\"}", bad, s)
		}
		if err == nil || err.Error() != want {
			t.Errorf("runsDir %s: error %v, want %q", bad, err, want)
		}
	}
}

func TestLoadBadKeepMinutesGoodRunsDir(t *testing.T) {
	d := filepath.Join(t.TempDir(), "d")
	dir := t.TempDir()
	write(t, dir, `{"keepMinutes": 99, "runsDir": "`+jsonPath(d)+`"}`)
	s, err := Load(dir)
	if s != (Settings{KeepMinutes: Defaults().KeepMinutes, RunsDir: d}) {
		t.Errorf("%+v, want the default minutes and %q", s, d)
	}
	if err == nil || !strings.Contains(err.Error(), "keepMinutes") || strings.Contains(err.Error(), "runsDir") {
		t.Errorf("error %v, want one that names keepMinutes only", err)
	}
	// No keepMinutes at all, a good runsDir: still reported.
	write(t, dir, `{"runsDir": "`+jsonPath(d)+`"}`)
	s, err = Load(dir)
	if s.RunsDir != d || err == nil || !strings.Contains(err.Error(), "keepMinutes") {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestLoadBothKeysBad(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, `{"keepMinutes": "x", "runsDir": 5}`)
	s, err := Load(dir)
	if s != Defaults() {
		t.Errorf("%+v, want the defaults", s)
	}
	if err == nil || !strings.Contains(err.Error(), "keepMinutes") || !strings.Contains(err.Error(), "runsDir") || !strings.Contains(err.Error(), "; ") {
		t.Errorf("error %v, want both keys joined with \"; \"", err)
	}
}

func TestLoadLanguage(t *testing.T) {
	for value, want := range map[string]string{`"de"`: "de", `"zh"`: "zh", `"en"`: "en", `""`: "", `null`: ""} {
		dir := t.TempDir()
		write(t, dir, `{"keepMinutes": 30, "language": `+value+`}`)
		if s, err := Load(dir); err != nil || s != (Settings{KeepMinutes: 30, Language: want}) {
			t.Errorf("language %s: %+v, %v; want %q, no error", value, s, err, want)
		}
	}
	// One the program does not have, or no text: the system's language; the other keys keep their values.
	for value, want := range map[string]string{
		`"pt"`:    FileName + ": language is not one the program has",
		`"DE"`:    FileName + ": language is not one the program has",
		`"de-DE"`: FileName + ": language is not one the program has",
		`5`:       FileName + ": language is not text",
		`["de"]`:  FileName + ": language is not text",
	} {
		dir := t.TempDir()
		write(t, dir, `{"keepMinutes": 30, "language": `+value+`}`)
		s, err := Load(dir)
		if s != (Settings{KeepMinutes: 30}) || err == nil || err.Error() != want {
			t.Errorf("language %s: %+v, %v; want none and %q", value, s, err, want)
		}
	}
	// A bad minutes value leaves the language as it is.
	dir := t.TempDir()
	write(t, dir, `{"keepMinutes": 99, "language": "it"}`)
	if s, err := Load(dir); s.Language != "it" || err == nil {
		t.Errorf("%+v, %v; want it and an error", s, err)
	}
}

func TestSaveThenLoadLanguage(t *testing.T) {
	dir := t.TempDir()
	want := Settings{KeepMinutes: 40, RunsDir: filepath.Join(t.TempDir(), "d"), Language: "fr"}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(dir); err != nil || s != want {
		t.Fatalf("%+v, %v; want %+v", s, err, want)
	}
	// The system's language has no key.
	if err := Save(dir, Settings{KeepMinutes: 40}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, FileName)); strings.Contains(string(b), "language") {
		t.Fatalf("file %q has a language key", b)
	}
}

func TestSaveThenLoadRunsDir(t *testing.T) {
	dir := t.TempDir()
	want := Settings{KeepMinutes: 40, RunsDir: filepath.Join(t.TempDir(), "d")}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(dir); err != nil || s != want {
		t.Fatalf("%+v, %v; want %+v", s, err, want)
	}
}

func TestSaveWithoutRunsDirHasNoKey(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Settings{KeepMinutes: 40}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, FileName))
	if strings.Contains(string(b), "runsDir") {
		t.Fatalf("file %q has a runsDir key", b)
	}
}

func TestLoadUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, FileName), 0o755); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	s, err := Load(dir)
	if s != Defaults() || err == nil {
		t.Fatalf("%+v, %v; want the defaults and an error", s, err)
	}
}

func TestNoFolder(t *testing.T) {
	if s, err := Load(""); s != Defaults() || err == nil {
		t.Fatalf("Load(\"\"): %+v, %v; want the defaults and an error", s, err)
	}
	if err := Save("", Settings{KeepMinutes: 30}); err == nil {
		t.Fatal("Save(\"\"): no error")
	}
}

func TestSaveThenLoad(t *testing.T) {
	dir := t.TempDir()
	for _, m := range []int{40, 15, 60, 25} {
		if err := Save(dir, Settings{KeepMinutes: m}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		want := "{\n  \"keepMinutes\": " + map[int]string{40: "40", 15: "15", 60: "60", 25: "25"}[m] + "\n}\n"
		if string(b) != want {
			t.Fatalf("file %q, want %q", b, want)
		}
		s, err := Load(dir)
		if err != nil || s.KeepMinutes != m {
			t.Fatalf("Load after Save(%d): %+v, %v", m, s, err)
		}
	}
}

func TestSaveDropsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, `{"keepMinutes": 30, "other": 1}`)
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, s); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, FileName))
	if string(b) != "{\n  \"keepMinutes\": 30\n}\n" {
		t.Fatalf("file %q", b)
	}
}

func TestSaveLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	for range 3 {
		if err := Save(dir, Settings{KeepMinutes: 35}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("the folder holds %q, want only %s", names, FileName)
	}
}

func TestSaveMakesTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := Save(dir, Settings{KeepMinutes: 45}); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(dir); err != nil || s.KeepMinutes != 45 {
		t.Fatalf("%+v, %v", s, err)
	}
}

func TestSaveFailureLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	// A folder with files in it where the file goes: the rename over it fails.
	if err := os.MkdirAll(filepath.Join(dir, FileName, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, Settings{KeepMinutes: 30}); err == nil {
		t.Fatal("no error")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("%d entries in the folder, want only the one that was there", len(entries))
	}
}

// Save syncs the temporary file before the rename: after a power loss settings.json is the old
// file or the new one, never empty.
func TestSaveSyncsBeforeTheRename(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "{\n  \"keepMinutes\": 20\n}\n")
	synced := 0
	defer func(old func(*os.File) error) { syncFile = old }(syncFile)
	syncFile = func(f *os.File) error {
		synced++
		if filepath.Base(f.Name()) == FileName || filepath.Dir(f.Name()) != dir {
			t.Errorf("synced %s, want the temporary file beside %s", f.Name(), FileName)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, FileName)); string(b) != "{\n  \"keepMinutes\": 20\n}\n" {
			t.Errorf("settings.json is %q before the sync, want the old file", b)
		}
		if err := f.Sync(); err != nil {
			t.Errorf("sync: %v", err)
		}
		return nil
	}
	if err := Save(dir, Settings{KeepMinutes: 40}); err != nil {
		t.Fatal(err)
	}
	if synced != 1 {
		t.Fatalf("synced %d times, want 1", synced)
	}
	if s, err := Load(dir); err != nil || s.KeepMinutes != 40 {
		t.Fatalf("%+v, %v", s, err)
	}
}

func TestSaveSyncFailure(t *testing.T) {
	dir := t.TempDir()
	old := "{\n  \"keepMinutes\": 20\n}\n"
	write(t, dir, old)
	defer func(old func(*os.File) error) { syncFile = old }(syncFile)
	syncFile = func(*os.File) error { return errors.New("sync failed") }
	if err := Save(dir, Settings{KeepMinutes: 40}); err == nil || err.Error() != "sync failed" {
		t.Fatalf("error %v, want the sync's", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("%d entries in the folder, want only %s", len(entries), FileName)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, FileName)); string(b) != old {
		t.Fatalf("settings.json is %q, want the old file", b)
	}
}

func TestLoadMCP(t *testing.T) {
	for value, want := range map[string]bool{`true`: true, `false`: false} {
		dir := t.TempDir()
		write(t, dir, `{"keepMinutes": 30, "mcp": `+value+`}`)
		if s, err := Load(dir); err != nil || s != (Settings{KeepMinutes: 30, MCP: want}) {
			t.Errorf("mcp %s: %+v, %v; want %v, no error", value, s, err, want)
		}
	}
	// Missing: off, no error (a file written by 0.6.0).
	dir := t.TempDir()
	write(t, dir, `{"keepMinutes": 30, "language": "de"}`)
	if s, err := Load(dir); err != nil || s != (Settings{KeepMinutes: 30, Language: "de"}) {
		t.Errorf("missing: %+v, %v", s, err)
	}
	// Not true or false: off and named; the other keys keep their values.
	for _, value := range []string{`"true"`, `1`, `0`, `null`, `[true]`, `{}`} {
		dir := t.TempDir()
		write(t, dir, `{"keepMinutes": 30, "language": "de", "mcp": `+value+`}`)
		s, err := Load(dir)
		if s != (Settings{KeepMinutes: 30, Language: "de"}) || err == nil || err.Error() != FileName+": mcp is not true or false" {
			t.Errorf("mcp %s: %+v, %v; want off and the key named", value, s, err)
		}
	}
}

func TestSaveKeepsMCPAndOtherSettings(t *testing.T) {
	dir := t.TempDir()
	want := Settings{KeepMinutes: 40, RunsDir: filepath.Join(t.TempDir(), "d"), Language: "fr", MCP: true}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(dir); err != nil || s != want {
		t.Fatalf("%+v, %v; want %+v", s, err, want)
	}
	// Saving another setting with the same struct keeps mcp.
	want.KeepMinutes = 20
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(dir); err != nil || s != want {
		t.Fatalf("%+v, %v; want %+v", s, err, want)
	}
	// Off has no key.
	if err := Save(dir, Settings{KeepMinutes: 40}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, FileName)); strings.Contains(string(b), "mcp") {
		t.Fatalf("file %q has an mcp key", b)
	}
}

func TestLoad060FileKeepsItsKeys(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(t.TempDir(), "runs")
	b, _ := json.Marshal(map[string]any{"keepMinutes": 45, "runsDir": d, "language": "ja"})
	write(t, dir, string(b))
	if s, err := Load(dir); err != nil || s != (Settings{KeepMinutes: 45, RunsDir: d, Language: "ja"}) {
		t.Fatalf("%+v, %v", s, err)
	}
}

// holdSettings opens settings.json as a program that reads it does, and closes it after d.
func holdSettings(t *testing.T, dir string, d time.Duration) chan struct{} {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		time.Sleep(d)
		f.Close()
		close(closed)
	}()
	return closed
}

func TestSaveWaitsForAShortReader(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Settings{KeepMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	closed := holdSettings(t, dir, 60*time.Millisecond)
	if err := Save(dir, Settings{KeepMinutes: 45}); err != nil {
		t.Fatalf("Save while a reader held the file for 60 ms: %v", err)
	}
	<-closed
	if s, err := Load(dir); err != nil || s.KeepMinutes != 45 {
		t.Fatalf("%+v, %v", s, err)
	}
}

func TestSaveFailsAsBeforeWhileTheFileIsHeld(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Settings{KeepMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	closed := holdSettings(t, dir, 500*time.Millisecond)
	err := Save(dir, Settings{KeepMinutes: 45})
	<-closed
	if err == nil {
		t.Fatal("no error while the file was held the whole time")
	}
	if s, _ := Load(dir); s.KeepMinutes != 30 {
		t.Errorf("the file changed: %+v", s)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("%d entries in the folder, want only %s", len(entries), FileName)
	}
}
