//go:build windows

// Command acr-car-lab-companion lets the ACR Car Lab web page read and write the game's setups save file.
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

	"github.com/fredmayor88/acr-car-lab-companion/internal/applog"
	"github.com/fredmayor88/acr-car-lab-companion/internal/bridge"
	"github.com/fredmayor88/acr-car-lab-companion/internal/drives"
	"github.com/fredmayor88/acr-car-lab-companion/internal/game"
	"github.com/fredmayor88/acr-car-lab-companion/internal/settings"
	"github.com/fredmayor88/acr-car-lab-companion/internal/telemetry"
)

var version = "dev"

const title = "ACR Car Lab Companion"

func main() {
	appDir, _ := game.AppDir() // on error "": the log does not open, and BackupDir below reports it
	lg := applog.Open(appDir, time.Now, hidden())
	defer lg.Close()

	// Before the single-instance check, so --help works while the app is running.
	dev, help, unknown := parseArgs(os.Args[1:])
	if len(unknown) > 0 {
		fail(lg, unrecognized(unknown), 2)
	}
	if help {
		lg.Printf("help shown")
		messageBox(helpText(version), false)
		os.Exit(0)
	}

	name, _ := windows.UTF16PtrFromString(`Local\acr-car-lab-companion`)
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			lg.Printf("second start: already running")
			messageBox(title+" is already running. Its icon is next to the clock. If you do not see it, click the small arrow (^) next to the clock.", false)
			os.Exit(0)
		}
		fail(lg, "Could not start: "+err.Error(), 1)
	}
	defer windows.CloseHandle(mutex)

	saveDir, err := game.SaveDir()
	if err != nil {
		fail(lg, "Could not find the game's save folder: "+err.Error(), 1)
	}
	backupDir, err := game.BackupDir()
	if err != nil {
		fail(lg, "Could not find the backups folder: "+err.Error(), 1)
	}

	ln, port := listen()
	if ln == nil {
		fail(lg, fmt.Sprintf("%s could not start: ports %d, %d and %d are all in use.",
			title, bridge.Ports[0], bridge.Ports[1], bridge.Ports[2]), 1)
	}
	set, err := settings.Load(appDir)
	if err != nil {
		lg.Printf("settings: %v", err) // the values in use follow: keep= in the started line, then the drives folder
	}
	lg.Printf("started version=%s port=%d dev=%t keep=%dm", version, port, dev, set.KeepMinutes)
	lg.Printf("save folder: %s", saveDir)
	lg.Printf("backups folder: %s", backupDir)

	// The drives folder: the setting, else the default. Without either, saving and opening drives
	// is off. Its path is never logged (a folder the player chose can hold the user name). It is
	// made on its own goroutine, so a network folder that does not answer holds up nothing; a
	// failure is a log line, and Save and "Open the drives folder" try again.
	defDrives, err := game.DefaultDrivesDir() // "" on error
	if err != nil {
		lg.Printf("drives folder: the default folder is not known: %s", failureReason(err))
	}
	var folder *drives.Folder
	switch {
	case set.DrivesDir != "":
		folder = drives.New(set.DrivesDir)
	case defDrives != "":
		folder = drives.New(defDrives)
	}
	if folder != nil {
		lg.Printf("%s", drivesLogLine(set.DrivesDir))
		go func() {
			if err := folder.Make(); err != nil {
				lg.Printf("drives folder: could not make it: %s", failureReason(err))
			}
		}()
	} else {
		lg.Printf("drives folder: none; saving and opening drives is off")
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
		Drives:      folder,
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(ln)

	playStartSound(lg) // only here: not for --help, a second start or a failure

	runTray(ctx, backupDir, lg, keeper{rec: rec, dir: appDir, set: set}, drivesTray{folder: folder, def: defDrives}, func() {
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
func unrecognized(unknown []string) string {
	word := "option"
	if len(unknown) > 1 {
		word = "options"
	}
	return fmt.Sprintf("Unrecognized %s: %s. Run acr-car-lab-companion.exe --help to see the supported options.",
		word, strings.Join(unknown, " "))
}

// helpText is the text of the --help box.
func helpText(version string) string {
	return title + " " + version + "\n" +
		"\n" +
		"Usage: acr-car-lab-companion.exe [options]\n" +
		"\n" +
		"Options:\n" +
		"  --dev     Also answer pages served from localhost.\n" +
		"  --help    Show this message."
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

// drivesLogLine is the start's log line for the drives folder, setting being the drivesDir in
// use: it says which kind of folder it is, never its path.
func drivesLogLine(setting string) string {
	if setting == "" {
		return "drives folder: default"
	}
	return "drives folder: chosen in the tray"
}

// fail shows and logs text, then exits with code.
func fail(lg *applog.Log, text string, code int) {
	showFailure(lg, text)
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
