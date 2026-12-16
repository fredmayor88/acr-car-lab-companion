//go:build windows

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/game"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		args      []string
		dev, help bool
		unknown   []string
	}{
		{nil, false, false, nil},
		{[]string{"--dev"}, true, false, nil},
		{[]string{"-dev"}, true, false, nil},
		{[]string{"--dev", "--dev"}, true, false, nil},
		{[]string{"--help"}, false, true, nil},
		{[]string{"-h"}, false, true, nil},
		{[]string{"-help"}, false, true, nil},
		{[]string{"--dev", "--help"}, true, true, nil},
		{[]string{"--dev=false"}, false, false, []string{"--dev=false"}},
		{[]string{"--nope"}, false, false, []string{"--nope"}},
		{[]string{"dev"}, false, false, []string{"dev"}},
		{[]string{"--dev", "x"}, true, false, []string{"x"}},
		{[]string{"--nope", "--dev", "--other"}, true, false, []string{"--nope", "--other"}},
	}
	for _, c := range cases {
		dev, help, unknown := parseArgs(c.args)
		if dev != c.dev || help != c.help || !reflect.DeepEqual(unknown, c.unknown) {
			t.Errorf("parseArgs(%q) = %v, %v, %q; want %v, %v, %q",
				c.args, dev, help, unknown, c.dev, c.help, c.unknown)
		}
	}
}

func TestUnrecognizedText(t *testing.T) {
	got := unrecognized(lang.English, []string{"--nope"})
	want := "Unrecognized option: --nope. Run acr-setup-studio-companion.exe --help to see the supported options."
	if got != want {
		t.Fatalf("one:\ngot  %q\nwant %q", got, want)
	}
	got = unrecognized(lang.English, []string{"--nope", "--other"})
	want = "Unrecognized options: --nope --other. Run acr-setup-studio-companion.exe --help to see the supported options."
	if got != want {
		t.Fatalf("several:\ngot  %q\nwant %q", got, want)
	}
}

func TestHelpText(t *testing.T) {
	got := helpText(lang.English, "0.2.0")
	want := "ACR Setup Studio Companion 0.2.0\n" +
		"\n" +
		"Usage: acr-setup-studio-companion.exe [options]\n" +
		"\n" +
		"Options:\n" +
		"  --dev     Also answer pages served from localhost.\n" +
		"  --help    Show this message.\n" +
		"  --mcp     Answer an AI program's questions about your saved runs (MCP)."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestHidden(t *testing.T) {
	t.Setenv("LOCALAPPDATA", `C:\Users\Name\AppData\Local`)
	t.Setenv("USERPROFILE", `C:\Users\Name`)
	want := map[string]string{
		`C:\Users\Name\AppData\Local`: "%LOCALAPPDATA%",
		`C:/Users/Name/AppData/Local`: "%LOCALAPPDATA%",
		`C:\Users\Name`:               "%USERPROFILE%",
		`C:/Users/Name`:               "%USERPROFILE%",
		`D:\Name\Documents`:           "%DOCUMENTS%",
		`D:/Name/Documents`:           "%DOCUMENTS%",
	}
	if got := hiddenFolders(`D:\Name\Documents`); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	// The Documents folder not found: skipped.
	if got := hiddenFolders(""); len(got) != 4 || got[`C:\Users\Name`] != "%USERPROFILE%" {
		t.Fatalf("no Documents folder: %q", got)
	}

	t.Setenv("USERPROFILE", "")
	if got := hiddenFolders(""); len(got) != 2 {
		t.Fatalf("an empty value must be skipped: %q", got)
	}

	// The real one hides at least the Documents folder of this user.
	if docs, err := game.DocumentsDir(); err == nil {
		if got := hidden(); got[docs] != "%DOCUMENTS%" {
			t.Fatalf("hidden() does not hide %q: %q", docs, got)
		}
	}
}

func TestRunsLogLine(t *testing.T) {
	if got := runsLogLine(""); got != "runs folder: default" {
		t.Fatalf("default: got %q", got)
	}
	if got := runsLogLine(`E:\Name\Runs`); got != "runs folder: chosen in the tray" {
		t.Fatalf("chosen: got %q", got)
	}
}

func TestOpenRunsFailureText(t *testing.T) {
	denied := strings.TrimSuffix(windows.ERROR_ACCESS_DENIED.Error(), ".")
	err := &fs.PathError{Op: "mkdir", Path: `E:\Name\Runs`, Err: windows.ERROR_ACCESS_DENIED}
	if got, want := openRunsFailure(lang.English, err), "Could not open the runs folder: "+denied+"."; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestClipText(t *testing.T) {
	recent := "2026-12-07 09:05:03 started version=0.2.0 port=48620 dev=false\n2026-12-07 09:05:04 quit\n"
	got := clipText("0.2.0", "10.0.26200", recent)
	want := "ACR Setup Studio Companion 0.2.0 on Windows 10.0.26200\n" + recent
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if !strings.HasSuffix(clipText("dev", "10.0.1", ""), "Windows 10.0.1\n") {
		t.Fatal("no lines: the header must still end in a newline")
	}
}

func TestExplorerTarget(t *testing.T) {
	p := `C:\X\ACR Setup Studio Companion\companion.log`
	file, params := explorerTarget(p, true)
	if file != "explorer.exe" || params != `/select,"C:\X\ACR Setup Studio Companion\companion.log"` {
		t.Fatalf("file exists: got %q, %q", file, params)
	}
	file, params = explorerTarget(p, false)
	if file != `C:\X\ACR Setup Studio Companion` || params != "" {
		t.Fatalf("no file: got %q, %q", file, params)
	}
}

func TestSaveFailureText(t *testing.T) {
	got := saveFailure(lang.English, errors.New("the disk is full."), 40) // Windows texts end in a full stop
	want := "Could not save the setting: the disk is full. The program keeps 40 minutes of driving until it is closed."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got := saveFailure(lang.English, errors.New("no folder"), 15); !strings.HasPrefix(got, "Could not save the setting: no folder. ") {
		t.Fatalf("got %q", got)
	}
}

// The box gives only the underlying cause: no paths, no step.
func TestSaveFailureTextWrapped(t *testing.T) {
	denied := strings.TrimSuffix(windows.ERROR_ACCESS_DENIED.Error(), ".")
	want := "Could not save the setting: " + denied + ". The program keeps 30 minutes of driving until it is closed."
	link := &os.LinkError{Op: "rename", Old: `C:\X\.settings-1.tmp`, New: `C:\X\settings.json`, Err: windows.ERROR_ACCESS_DENIED}
	path := &fs.PathError{Op: "open", Path: `C:\X\.settings-1.tmp`, Err: windows.ERROR_ACCESS_DENIED}
	double := fmt.Errorf("save: %w", fmt.Errorf("write %s: %w", `C:\X\settings.json`, link))
	for _, err := range []error{link, path, double} {
		if got := saveFailure(lang.English, err, 30); got != want {
			t.Errorf("%v:\ngot  %q\nwant %q", err, got, want)
		}
	}
	// Windows set no error: what winReason gives.
	got := saveFailure(lang.English, &os.LinkError{Op: "rename", Old: "a", New: "b", Err: windows.Errno(0)}, 30)
	if got != "Could not save the setting: unknown error. The program keeps 30 minutes of driving until it is closed." {
		t.Errorf("Errno(0): got %q", got)
	}
	// A wrapped cause that ends in a full stop.
	got = saveFailure(lang.English, fmt.Errorf("x: %w", errors.New("the disk is full.")), 25)
	if got != "Could not save the setting: the disk is full. The program keeps 25 minutes of driving until it is closed." {
		t.Errorf("full stop: got %q", got)
	}
}

func TestStartFailureText(t *testing.T) {
	got := startFailure(lang.English, errors.New("access is denied."))
	if want := "Could not change the start with Windows setting: access is denied."; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	denied := strings.TrimSuffix(windows.ERROR_ACCESS_DENIED.Error(), ".")
	wrapped := fmt.Errorf("set: %w", &fs.PathError{Op: "open", Path: "x", Err: windows.ERROR_ACCESS_DENIED})
	if got, want := startFailure(lang.English, wrapped), "Could not change the start with Windows setting: "+denied+"."; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestCheckStart(t *testing.T) {
	failed := errors.New("access is denied")
	cases := []struct {
		name               string
		shown, failing, on bool
		err                error
		want               startCheck
	}{
		{"turned off in Windows", true, false, false, nil, startCheck{mark: false, change: true}},
		{"turned on in Windows", false, false, true, nil, startCheck{mark: true, change: true}},
		{"still on", true, false, true, nil, startCheck{mark: true}},
		{"still off", false, false, false, nil, startCheck{mark: false}},
		{"first failed read keeps the mark, logged", true, false, false, failed,
			startCheck{mark: true, logErr: true, failing: true}},
		{"next failed read keeps the mark, not logged", false, true, true, failed,
			startCheck{mark: false, failing: true}},
		{"read works again", true, true, false, nil, startCheck{mark: false, change: true}},
	}
	for _, c := range cases {
		if got := checkStart(c.shown, c.failing, c.on, c.err); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestMCPNext(t *testing.T) {
	if !mcpNext(false) || mcpNext(true) {
		t.Fatal("a click must give the opposite value")
	}
}

func TestMCPClick(t *testing.T) {
	// Saved: the mark takes the new value, the log says on or off, no box.
	for _, on := range []bool{true, false} {
		want := "MCP: off"
		if on {
			want = "MCP: on"
		}
		got := mcpClick(!on, on, nil)
		if got.mark != on || !got.saved || got.log != want || got.box {
			t.Errorf("saved %v: %+v", on, got)
		}
	}
	// Not saved: the mark stays what it was, the log has the whole error, a box is shown.
	failed := fmt.Errorf("save: %w", errors.New("the disk is full."))
	for _, shown := range []bool{true, false} {
		got := mcpClick(shown, !shown, failed)
		if got.mark != shown || got.saved || !got.box || !strings.Contains(got.log, "save: the disk is full.") {
			t.Errorf("not saved, shown %v: %+v", shown, got)
		}
	}
}

func TestMCPSaveFailureText(t *testing.T) {
	got := mcpSaveFailure(lang.English, errors.New("the disk is full."))
	want := "Could not save the setting: the disk is full. Nothing was changed."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestHowToFailureText(t *testing.T) {
	got := howToFailure(lang.English, fmt.Errorf("start: %w", errors.New("the disk is full.")))
	if want := "Could not open the instructions: the disk is full."; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestHowToLogLineHasNoPath(t *testing.T) {
	link := &os.PathError{Op: "open", Path: `C:\Users\Somebody\How to connect the MCP.txt`, Err: windows.ERROR_ACCESS_DENIED}
	got := howToLog(fmt.Errorf("write: %w", link))
	if strings.Contains(got, "Somebody") || strings.Contains(got, `\`) || !strings.Contains(got, "instructions") {
		t.Fatalf("log line %q", got)
	}
}

func TestRunsSaveFailureText(t *testing.T) {
	got := runsSaveFailure(lang.English, errors.New("the disk is full."))
	want := "Could not save the setting: the disk is full. The program uses the new runs folder until it is closed."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	denied := strings.TrimSuffix(windows.ERROR_ACCESS_DENIED.Error(), ".")
	link := &os.LinkError{Op: "rename", Old: `C:\X\.settings-1.tmp`, New: `C:\X\settings.json`, Err: windows.ERROR_ACCESS_DENIED}
	want = "Could not save the setting: " + denied + ". The program uses the new runs folder until it is closed."
	if got := runsSaveFailure(lang.English, fmt.Errorf("save: %w", link)); got != want {
		t.Fatalf("wrapped:\ngot  %q\nwant %q", got, want)
	}
}

func TestPickFailureText(t *testing.T) {
	got := pickFailure(lang.English, fmt.Errorf("show the folder picker: %w", windows.Errno(0)))
	if want := "Could not open the folder picker: unknown error."; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLangSaveFailureText(t *testing.T) {
	got := langSaveFailure(lang.English, errors.New("the disk is full."))
	want := "Could not save the setting: the disk is full. The program uses the new language until it is closed."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// Every text with a value in it, in every language: each value is in it, and no % is left over.
func TestTextsWithValuesInEveryLanguage(t *testing.T) {
	reason := errors.New("the disk is full.")
	for _, l := range lang.All() {
		x := l.Texts
		for _, c := range []struct {
			text string
			has  []string
		}{
			{keepLineText(x, 25), []string{"25", "…"}},
			{saveFailure(x, reason, 40), []string{"the disk is full", "40"}},
			{runsSaveFailure(x, reason), []string{"the disk is full"}},
			{langSaveFailure(x, reason), []string{"the disk is full"}},
			{howToFailure(x, reason), []string{"the disk is full"}},
			{mcpSaveFailure(x, reason), []string{"the disk is full"}},
			{startFailure(x, reason), []string{"the disk is full"}},
			{pickFailure(x, reason), []string{"the disk is full"}},
			{openRunsFailure(x, reason), []string{"the disk is full"}},
			{unrecognized(x, []string{"--nope"}), []string{"--nope", "--help"}},
			{unrecognized(x, []string{"--nope", "--other"}), []string{"--nope --other", "--help"}},
			{helpText(x, "0.2.0"), []string{title + " 0.2.0\n\n", "--dev", "--help", "--mcp", "MCP"}},
			{fmt.Sprintf(x.AlreadyRunning, title), []string{title, "^"}},
			{fmt.Sprintf(x.PortsInUse, title, 1, 2, 3), []string{title, "1", "2", "3"}},
			{fmt.Sprintf(x.NotCopied, "full", `C:\X.log`), []string{"full", `C:\X.log`}},
			{fmt.Sprintf(x.NoExplorer, "full", `C:\X.log`), []string{"full", `C:\X.log`}},
			{fmt.Sprintf(x.NotStarted, reason), []string{"the disk is full"}},
			{fmt.Sprintf(x.NoSaveFolder, reason), []string{"the disk is full"}},
			{fmt.Sprintf(x.NoBackupsFolder, reason), []string{"the disk is full"}},
		} {
			for _, part := range c.has {
				if !strings.Contains(c.text, part) {
					t.Errorf("%s: no %q in %q", l.Code, part, c.text)
				}
			}
			if strings.Contains(c.text, "%") {
				t.Errorf("%s: a %% is left in %q", l.Code, c.text)
			}
		}
	}
}

func TestGameLine(t *testing.T) {
	for _, l := range lang.All() {
		unknown, running, closed := gameLine(l.Texts, false, errors.New("x")), gameLine(l.Texts, true, nil), gameLine(l.Texts, false, nil)
		if unknown != l.Texts.GameUnknown || running != l.Texts.GameRunning || closed != l.Texts.GameClosed {
			t.Errorf("%s: %q, %q, %q", l.Code, unknown, running, closed)
		}
	}
}

// The language chosen is in force for every text after it; "" is the system's.
func TestSetTexts(t *testing.T) {
	defer inUse.Store(inUse.Load())
	for _, l := range lang.All() {
		setTexts(l.Code)
		if texts() != l.Texts {
			t.Errorf("setTexts(%q): Quit is %q", l.Code, texts().Quit)
		}
		if got := langLogWord(l.Code); got != l.Code {
			t.Errorf("langLogWord(%q) = %q", l.Code, got)
		}
	}
	setTexts("")
	want := lang.Pick("", systemLanguages())
	if texts() != want.Texts {
		t.Errorf("setTexts(\"\"): Quit is %q, want %q", texts().Quit, want.Texts.Quit)
	}
	if got := langLogWord(""); got != want.Code+"(system)" {
		t.Errorf("langLogWord(\"\") = %q", got)
	}
}

func TestSameDir(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{`C:\D\Runs`, `C:\D\Runs`, true},
		{`C:\D\Runs`, `c:\d\runs`, true},
		{`C:\D\Runs\`, `C:\D\Runs`, true},
		{`C:\D\.\Runs`, `C:\D\Runs`, true},
		{`C:\D\Runs`, `C:\D\Runs2`, false},
		{`C:\D\Runs`, `D:\D\Runs`, false},
	}
	for _, c := range cases {
		if got := sameDir(c.a, c.b); got != c.same {
			t.Errorf("sameDir(%q, %q) = %v; want %v", c.a, c.b, got, c.same)
		}
	}
}

// The setting is empty when the chosen folder is the default one, so a later change of the
// default (Documents moved to OneDrive, for example) is followed.
func TestStoredRunsDir(t *testing.T) {
	def := `C:\U\Documents\ACR Setup Studio\Runs`
	cases := []struct{ chosen, def, want string }{
		{def, def, ""},
		{`c:\u\documents\acr setup studio\runs\`, def, ""},
		{`E:\Runs`, def, `E:\Runs`},
		{`E:\Runs`, "", `E:\Runs`}, // the default is not known
	}
	for _, c := range cases {
		if got := storedRunsDir(c.chosen, c.def); got != c.want {
			t.Errorf("storedRunsDir(%q, %q) = %q; want %q", c.chosen, c.def, got, c.want)
		}
	}
}

// A second pick while the picker is open does nothing; once the first has ended, a pick shows
// the picker again.
func TestFolderPickerOneAtATime(t *testing.T) {
	shown := make(chan [2]string, 2)
	release := make(chan struct{})
	p := &folderPicker{show: func(title, start string) (string, bool, error) {
		shown <- [2]string{title, start}
		<-release
		return `E:\Runs`, true, nil
	}}
	type result struct {
		dir string
		ok  bool
		err error
	}
	done := make(chan result, 2)
	report := func(dir string, ok bool, err error) { done <- result{dir, ok, err} }

	p.pick("Choose the runs folder", `C:\D`, report)
	if got := <-shown; got != [2]string{"Choose the runs folder", `C:\D`} {
		t.Fatalf("shown with %q", got)
	}
	p.pick("Choose the runs folder", `C:\D`, report) // while open: nothing
	close(release)
	if r := <-done; r.dir != `E:\Runs` || !r.ok || r.err != nil {
		t.Fatalf("first: got %+v", r)
	}
	select {
	case got := <-shown:
		t.Fatalf("the second pick showed a picker: %q", got)
	case r := <-done:
		t.Fatalf("the second pick gave a result: %+v", r)
	default:
	}

	p.pick("Choose the runs folder", `E:\Runs`, report)
	if got := <-shown; got[1] != `E:\Runs` {
		t.Fatalf("after the first ended: shown with %q", got)
	}
	if r := <-done; !r.ok {
		t.Fatalf("again: got %+v", r)
	}
}

func TestWinReason(t *testing.T) {
	if got := winReason(windows.Errno(0)).Error(); got != "unknown error" {
		t.Fatalf("Errno(0): got %q", got)
	}
	if got := winReason(windows.ERROR_ACCESS_DENIED); got != windows.ERROR_ACCESS_DENIED {
		t.Fatalf("a real error must pass through: got %v", got)
	}
}
