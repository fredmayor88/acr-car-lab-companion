//go:build windows

// Command acr-setup-studio-companion lets the ACR Setup Studio web page read and write the game's setups save file.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/applog"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/bridge"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/game"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/settings"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

var version = "dev"

const title = "ACR Setup Studio Companion"

func main() {
	// Started by an AI program as its MCP server: before everything else, so it runs beside the tray app and without
	// it, and shows no window and no message, also with other arguments.
	if wantsMCP(os.Args[1:]) {
		os.Exit(serveMCP(os.Stdin, os.Stdout, os.Args[1:], realMCPPlaces(), siteFiles(), mcpHidden(), mcpWords()))
	}

	appDir, _ := game.AppDir() // on error "": the log does not open, and BackupDir below reports it
	lg := applog.Open(appDir, time.Now, hidden())
	defer lg.Close()
	// First of all, for the language of every text below; what is wrong with the file is logged
	// just before the started line.
	set, setErr := settings.Load(appDir)
	setTexts(set.Language)

	// Before the single-instance check, so --help works while the app is running.
	dev, help, unknown := parseArgs(os.Args[1:])
	if len(unknown) > 0 {
		fail(lg, func(t lang.Texts) string { return unrecognized(t, unknown) }, 2)
	}
	if help {
		lg.Printf("help shown")
		messageBox(helpText(texts(), version), false)
		os.Exit(0)
	}

	name, _ := windows.UTF16PtrFromString(`Local\acr-setup-studio-companion`)
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			lg.Printf("second start: already running")
			messageBox(fmt.Sprintf(texts().AlreadyRunning, title), false)
			os.Exit(0)
		}
		fail(lg, func(t lang.Texts) string { return fmt.Sprintf(t.NotStarted, err) }, 1)
	}
	defer windows.CloseHandle(mutex)

	saveDir, err := game.SaveDir()
	if err != nil {
		fail(lg, func(t lang.Texts) string { return fmt.Sprintf(t.NoSaveFolder, err) }, 1)
	}
	backupDir, err := game.BackupDir()
	if err != nil {
		fail(lg, func(t lang.Texts) string { return fmt.Sprintf(t.NoBackupsFolder, err) }, 1)
	}

	ln, port := listen()
	if ln == nil {
		fail(lg, func(t lang.Texts) string {
			return fmt.Sprintf(t.PortsInUse, title, bridge.Ports[0], bridge.Ports[1], bridge.Ports[2])
		}, 1)
	}
	if setErr != nil {
		lg.Printf("settings: %v", setErr) // the values in use follow: keep=, lang= and mcp= in the started line, then the runs folder
	}
	lg.Printf("started version=%s port=%d dev=%t keep=%dm lang=%s mcp=%t", version, port, dev, set.KeepMinutes, langLogWord(set.Language), set.MCP)
	lg.Printf("save folder: %s", saveDir)
	lg.Printf("backups folder: %s", backupDir)

	// The runs folder: the setting, else the default. Without either, saving and opening runs
	// is off. Its path is never logged (a folder the player chose can hold the user name). It is
	// made on its own goroutine, so a network folder that does not answer holds up nothing; a
	// failure is a log line, and Save and "Open the runs folder" try again.
	defRuns, err := game.DefaultRunsDir() // "" on error
	if err != nil {
		lg.Printf("runs folder: the default folder is not known: %s", failureReason(err))
	}
	var folder *runs.Folder
	switch {
	case set.RunsDir != "":
		folder = runs.New(set.RunsDir)
	case defRuns != "":
		folder = runs.New(defRuns)
	}
	if folder != nil {
		lg.Printf("%s", runsLogLine(set.RunsDir))
		go func() {
			if err := folder.Make(); err != nil {
				lg.Printf("runs folder: could not make it: %s", failureReason(err))
			}
		}()
	} else {
		lg.Printf("runs folder: none; saving and opening runs is off")
	}

	ctx, stop := context.WithCancel(context.Background())
	rec := telemetry.New(telemetry.Config{GameRunning: game.Running, Log: lg.Printf, KeepMinutes: set.KeepMinutes})
	go rec.Run(ctx)

	handler := bridge.NewHandler(bridge.Config{
		Store:       &bridge.Store{SaveDir: saveDir, BackupDir: backupDir, Now: time.Now},
		Version:     version,
		Port:        port,
		Dev:         dev,
		GameRunning: game.Running,
		Log:         lg.Printf,
		Telemetry:   rec,
		Runs:        folder,
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(ln)

	playStartSound(lg) // only here: not for --help, a second start or a failure

	runTray(ctx, backupDir, lg, keeper{rec: rec, dir: appDir, set: set}, runsLines{folder: folder, def: defRuns}, func() {
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	})
}

// parseArgs sorts the arguments: --dev and -dev set dev; --help, -help and -h set help;
// everything else goes to unknown, in order. Repeats are fine.
func parseArgs(args []string) (dev, help bool, unknown []string) {
	for _, a := range args {
		switch a {
		case "--dev", "-dev":
			dev = true
		case "--help", "-help", "-h":
			help = true
		default:
			unknown = append(unknown, a)
		}
	}
	return dev, help, unknown
}

// unrecognized is the failure text for the arguments parseArgs does not recognize.
func unrecognized(t lang.Texts, unknown []string) string {
	text := t.UnrecognizedOne
	if len(unknown) > 1 {
		text = t.UnrecognizedMore
	}
	return fmt.Sprintf(text, strings.Join(unknown, " "))
}

// helpText is the text of the --help box.
func helpText(t lang.Texts, version string) string {
	return title + " " + version + "\n\n" + t.Help
}

// hidden maps the user's own folders to their variable names, so the log carries no user name:
// %LOCALAPPDATA%, %USERPROFILE% and the Documents folder as %DOCUMENTS% (skipped when it cannot
// be found).
func hidden() map[string]string {
	docs, _ := game.DocumentsDir() // "" on error
	return hiddenFolders(docs)
}

// hiddenFolders is hidden with documents as the Documents folder ("" for none). Each folder is
// also hidden in its forward-slash form.
func hiddenFolders(documents string) map[string]string {
	hide := map[string]string{}
	add := func(dir, name string) {
		if dir != "" {
			hide[dir] = "%" + name + "%"
			hide[strings.ReplaceAll(dir, `\`, "/")] = "%" + name + "%"
		}
	}
	for _, v := range []string{"LOCALAPPDATA", "USERPROFILE"} {
		add(os.Getenv(v), v)
	}
	add(documents, "DOCUMENTS")
	return hide
}

// runsLogLine is the start's log line for the runs folder, setting being the runsDir in
// use: it says which kind of folder it is, never its path.
func runsLogLine(setting string) string {
	if setting == "" {
		return "runs folder: default"
	}
	return "runs folder: chosen in the tray"
}

// fail shows and logs a failure as showFailure does, then exits with code.
func fail(lg *applog.Log, say func(t lang.Texts) string, code int) {
	showFailure(lg, say)
	os.Exit(code)
}

// listen binds the first free port of bridge.Ports on 127.0.0.1, or returns nil.
func listen() (net.Listener, int) {
	for _, port := range bridge.Ports {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			return ln, port
		}
	}
	return nil, 0
}
