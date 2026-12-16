package bridge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validSave(extra string) []byte {
	return []byte("GVAS" + "....CarSetupsSaveGameData\x00" + extra)
}

func newStore(t *testing.T) *Store {
	t.Helper()
	root := t.TempDir()
	return &Store{
		SaveDir:   filepath.Join(root, "save"),
		BackupDir: filepath.Join(root, "backups"),
		Now: func() time.Time {
			return time.Date(2026, 12, 6, 23, 21, 46, 0, time.Local)
		},
	}
}

func writeSave(t *testing.T, s *Store, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(s.SaveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.SaveDir, SaveName)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestETagIsQuotedSha256(t *testing.T) {
	want := `"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"`
	if got := ETag([]byte("abc")); got != want {
		t.Fatalf("ETag = %s, want %s", got, want)
	}
}

func TestCheckSave(t *testing.T) {
	if err := CheckSave(validSave("x")); err != nil {
		t.Fatalf("valid save: %v", err)
	}
	bad := map[string][]byte{
		"wrong header": []byte("XXXX....CarSetupsSaveGameData\x00"),
		"no marker":    []byte("GVAS....nothing here"),
		"too big":      append(validSave(""), make([]byte, MaxSaveBytes)...),
	}
	for name, b := range bad {
		if err := CheckSave(b); !errors.Is(err, ErrNotSave) {
			t.Errorf("%s: err = %v, want ErrNotSave", name, err)
		}
	}
}

func TestInfoWithoutFolderOrFile(t *testing.T) {
	s := newStore(t)
	info, err := s.Info()
	if err != nil || info.Found {
		t.Fatalf("missing folder: %+v, %v", info, err)
	}
	if err := os.MkdirAll(s.SaveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err = s.Info()
	if err != nil || info.Found {
		t.Fatalf("missing file: %+v, %v", info, err)
	}
}

func TestInfoDescribesTheFile(t *testing.T) {
	s := newStore(t)
	data := validSave("info")
	writeSave(t, s, data)
	info, err := s.Info()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Found || info.ETag != ETag(data) || info.Size != int64(len(data)) || info.Modified.IsZero() {
		t.Fatalf("info = %+v", info)
	}
}

func TestReadReturnsBytesAndETag(t *testing.T) {
	s := newStore(t)
	if _, _, err := s.Read(); !errors.Is(err, ErrNoSave) {
		t.Fatalf("missing: err = %v, want ErrNoSave", err)
	}
	data := validSave("read")
	writeSave(t, s, data)
	got, etag, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) || etag != ETag(data) {
		t.Fatalf("got %q / %s", got, etag)
	}
}

func TestReplaceWritesAndBacksUp(t *testing.T) {
	s := newStore(t)
	old, next := validSave("old"), validSave("new")
	p := writeSave(t, s, old)
	etag, backup, err := s.Replace(next, ETag(old))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(s.BackupDir, "CarSetupsDataSaveSlot_2026-12-06_23-21-46.sav"); backup != want {
		t.Fatalf("backup = %s, want %s", backup, want)
	}
	if string(mustRead(t, p)) != string(next) {
		t.Fatal("save does not hold the new bytes")
	}
	if string(mustRead(t, backup)) != string(old) {
		t.Fatal("backup does not hold the old bytes")
	}
	if etag != ETag(next) {
		t.Fatalf("etag = %s", etag)
	}
	entries, _ := os.ReadDir(s.SaveDir)
	if len(entries) != 1 {
		t.Fatalf("SaveDir holds %d files, want 1", len(entries))
	}
}

func TestReplaceCreatesBackupDir(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	writeSave(t, s, old)
	if _, err := os.Stat(s.BackupDir); !os.IsNotExist(err) {
		t.Fatal("BackupDir exists beforehand")
	}
	if _, _, err := s.Replace(validSave("new"), ETag(old)); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(s.BackupDir); err != nil || !st.IsDir() {
		t.Fatalf("BackupDir not created: %v", err)
	}
}

func TestReplaceNeverOverwritesABackup(t *testing.T) {
	s := newStore(t)
	a, b, c := validSave("a"), validSave("b"), validSave("c")
	writeSave(t, s, a)
	_, first, err := s.Replace(b, ETag(a))
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := s.Replace(c, ETag(b))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(s.BackupDir, "CarSetupsDataSaveSlot_2026-12-06_23-21-46-2.sav"); second != want {
		t.Fatalf("second = %s, want %s", second, want)
	}
	if string(mustRead(t, first)) != string(a) {
		t.Fatal("first backup changed")
	}
	if string(mustRead(t, second)) != string(b) {
		t.Fatal("second backup wrong")
	}
}

func TestReplaceRefusesAChangedFile(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	_, _, err := s.Replace(validSave("new"), ETag([]byte("other")))
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v, want ErrChanged", err)
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
	if entries, _ := os.ReadDir(s.BackupDir); len(entries) != 0 {
		t.Fatal("BackupDir has files")
	}
}

func TestReplaceRefusesANonSave(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	_, _, err := s.Replace([]byte("not a save"), ETag(old))
	if !errors.Is(err, ErrNotSave) {
		t.Fatalf("err = %v, want ErrNotSave", err)
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
}

func TestReplaceWithoutSave(t *testing.T) {
	s := newStore(t)
	if err := os.MkdirAll(s.SaveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.Replace(validSave("new"), ETag(validSave("x")))
	if !errors.Is(err, ErrNoSave) {
		t.Fatalf("err = %v, want ErrNoSave", err)
	}
	if entries, _ := os.ReadDir(s.SaveDir); len(entries) != 0 {
		t.Fatal("SaveDir not empty")
	}
}

func TestReplaceLeavesEverythingWhenBackupFails(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	blocker := filepath.Join(filepath.Dir(s.SaveDir), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.BackupDir = filepath.Join(blocker, "backups")
	_, _, err := s.Replace(validSave("new"), ETag(old))
	if err == nil {
		t.Fatal("expected an error")
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
	if entries, _ := os.ReadDir(s.SaveDir); len(entries) != 1 {
		t.Fatalf("SaveDir holds %d files, want 1", len(entries))
	}
}

func TestReplaceLeavesEverythingWhenSaveCannotBeReplaced(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	if err := os.Chmod(p, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(p, 0o644) })
	_, _, err := s.Replace(validSave("new"), ETag(old))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, sentinel := range []error{ErrNoSave, ErrChanged, ErrNotSave} {
		if errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want none of the sentinels", err)
		}
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
	entries, _ := os.ReadDir(s.SaveDir)
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("SaveDir holds %s, want exactly the save", strings.Join(names, ", "))
	}
}

// holdSave opens the save as a program that reads it does, and closes it after d.
func holdSave(t *testing.T, p string, d time.Duration) chan struct{} {
	t.Helper()
	f, err := os.Open(p)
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

func TestReplaceWaitsForAShortReader(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	closed := holdSave(t, p, 60*time.Millisecond)
	if _, _, err := s.Replace(validSave("new"), ETag(old)); err != nil {
		t.Fatalf("Replace while a reader held the file for 60 ms: %v", err)
	}
	<-closed
	if string(mustRead(t, p)) != string(validSave("new")) {
		t.Fatal("the save was not replaced")
	}
}

func TestReplaceFailsAsBeforeWhileTheFileIsHeld(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	closed := holdSave(t, p, 500*time.Millisecond)
	_, _, err := s.Replace(validSave("new"), ETag(old))
	<-closed
	if err == nil {
		t.Fatal("no error while the save was held the whole time")
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
	entries, _ := os.ReadDir(s.SaveDir)
	if len(entries) != 1 {
		t.Fatalf("SaveDir holds %d entries, want exactly the save", len(entries))
	}
}
