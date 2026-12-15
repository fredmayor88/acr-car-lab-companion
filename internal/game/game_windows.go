// Package game finds the game's folders and tells whether it is running.
package game

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processName = "acr.exe"

func localAppData() (string, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		return "", errors.New("the LOCALAPPDATA environment variable is not set")
	}
	return dir, nil
}

// SaveDir is the game's save folder.
func SaveDir() (string, error) {
	dir, err := localAppData()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "acr", "Saved", "SaveGames"), nil
}

// AppDir is the app's own folder: the log, and the Backups folder.
func AppDir() (string, error) {
	dir, err := localAppData()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ACR Setup Studio Companion"), nil
}

// BackupDir is the app's own backup folder.
func BackupDir() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Backups"), nil
}

// documentsFlags asks for the Documents folder without checking that it exists: on a network
// share or a drive that is not ready at sign-in, the check would fail.
const documentsFlags = windows.KF_FLAG_DONT_VERIFY

// DocumentsDir is the user's Documents folder (which Windows may keep elsewhere, in OneDrive for
// example). It may not be reachable yet.
func DocumentsDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Documents, documentsFlags)
}

// DefaultRunsDir is the runs folder when the player has not chosen one: ACR Setup Studio\Runs in
// the user's Documents folder. It does not make the folder.
func DefaultRunsDir() (string, error) {
	docs, err := DocumentsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(docs, "ACR Setup Studio", "Runs"), nil
}

// Running reports whether a process named acr.exe exists, in any letter case.
func Running() (bool, error) { return processNamed(processName) }

func processNamed(name string) (bool, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	err = windows.Process32First(snap, &entry)
	for err == nil {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), name) {
			return true, nil
		}
		err = windows.Process32Next(snap, &entry)
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}
