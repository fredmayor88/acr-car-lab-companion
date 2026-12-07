package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
