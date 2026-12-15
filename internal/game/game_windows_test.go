package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestProcessNamedFindsThisTest(t *testing.T) {
	name := filepath.Base(os.Args[0])
	for _, n := range []string{name, strings.ToUpper(name)} {
		ok, err := processNamed(n)
		if err != nil || !ok {
			t.Fatalf("processNamed(%q) = %v, %v; want true, nil", n, ok, err)
		}
	}
}

func TestProcessNamedMissing(t *testing.T) {
	ok, err := processNamed("no-such-program-zz.exe")
	if err != nil || ok {
		t.Fatalf("got %v, %v; want false, nil", ok, err)
	}
}

// Only the returned text is checked: nothing is made in the Documents folder.
func TestDefaultDrivesDir(t *testing.T) {
	dir, err := DefaultDrivesDir()
	if err != nil {
		t.Fatalf("DefaultDrivesDir: %v", err)
	}
	if !filepath.IsAbs(dir) || !strings.HasSuffix(dir, `\ACR Car Lab\Drives`) {
		t.Fatalf("DefaultDrivesDir = %q; want an absolute path ending in \\ACR Car Lab\\Drives", dir)
	}
	docs, err := DocumentsDir()
	if err != nil || dir != filepath.Join(docs, "ACR Car Lab", "Drives") {
		t.Fatalf("DocumentsDir = %q, %v; DefaultDrivesDir = %q", docs, err, dir)
	}
}

// The Documents folder is asked for without the check that it exists: a folder that is not
// reachable at start must not turn the drives folder off for the session.
func TestDocumentsFlags(t *testing.T) {
	if documentsFlags&windows.KF_FLAG_DONT_VERIFY == 0 {
		t.Fatalf("documentsFlags = %#x; want KF_FLAG_DONT_VERIFY in it", documentsFlags)
	}
}

func TestDirs(t *testing.T) {
	t.Setenv("LOCALAPPDATA", `C:\X`)
	save, err := SaveDir()
	if err != nil || save != `C:\X\acr\Saved\SaveGames` {
		t.Fatalf("SaveDir = %q, %v", save, err)
	}
	app, err := AppDir()
	if err != nil || app != `C:\X\ACR Car Lab Companion` {
		t.Fatalf("AppDir = %q, %v", app, err)
	}
	backup, err := BackupDir()
	if err != nil || backup != `C:\X\ACR Car Lab Companion\Backups` {
		t.Fatalf("BackupDir = %q, %v", backup, err)
	}
}
