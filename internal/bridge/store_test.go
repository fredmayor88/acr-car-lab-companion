package bridge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func TestReplaceWithoutSaveFolder(t *testing.T) {
	s := newStore(t)
	if _, _, err := s.Replace(validSave("new"), ETag(validSave("x"))); !errors.Is(err, ErrNoSave) {
		t.Fatalf("err = %v, want ErrNoSave", err)
	}
	if _, err := os.Stat(s.SaveDir); !os.IsNotExist(err) {
		t.Fatalf("the save folder was made: %v", err)
	}
}

// otherStore is a second Store on s's folders, as the other process (the tray app, or an AI program's --mcp process)
// has it: its own mutex, the same files.
func otherStore(s *Store) *Store {
	return &Store{SaveDir: s.SaveDir, BackupDir: s.BackupDir, Now: s.Now}
}

// whileCompared makes every Replace wait d after it compared the etag, so two writers would both compare before
// either renames, if nothing kept them apart.
func whileCompared(t *testing.T, d time.Duration) {
	t.Helper()
	afterCompare = func() { time.Sleep(d) }
	t.Cleanup(func() { afterCompare = nil })
}

// Two Stores on one folder (two processes) replace the save built from the same file at the same moment: one wins,
// the other is told the file changed, and nothing is lost without a word.
func TestTwoStoresOnOneFolderNeverLoseAWrite(t *testing.T) {
	whileCompared(t, 150*time.Millisecond)
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	stores := []*Store{s, otherStore(s)}
	nexts := [][]byte{validSave("from the tray app"), validSave("from the AI program")}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range stores {
		wg.Go(func() { _, _, errs[i] = stores[i].Replace(nexts[i], ETag(old)) })
	}
	wg.Wait()
	won := -1
	for i, err := range errs {
		switch {
		case err == nil && won < 0:
			won = i
		case err == nil:
			t.Fatal("both writes were made from the same file: the first one is lost")
		case !errors.Is(err, ErrChanged):
			t.Fatalf("store %d: %v, want ErrChanged", i, err)
		}
	}
	if won < 0 {
		t.Fatalf("neither write was made: %v", errs)
	}
	if got := mustRead(t, p); string(got) != string(nexts[won]) {
		t.Fatalf("the save holds %q, want the winner's %q", got, nexts[won])
	}
	backups, _ := os.ReadDir(s.BackupDir)
	if len(backups) != 1 || string(mustRead(t, filepath.Join(s.BackupDir, backups[0].Name()))) != string(old) {
		t.Fatalf("backups %v, want one, of the old file", backups)
	}
	if entries, _ := os.ReadDir(s.SaveDir); len(entries) != 1 {
		t.Fatalf("SaveDir holds %d entries, want exactly the save", len(entries))
	}
}

// Many rounds of two Stores writing at once, each from the file it last read, as two programs that are told
// "changed" and read again: every write that was reported made is in the file's history, none was overwritten unseen.
func TestTwoStoresTakeTurns(t *testing.T) {
	s := newStore(t)
	writeSave(t, s, validSave("0"))
	stores := []*Store{s, otherStore(s)}
	var mu sync.Mutex
	made := map[string]bool{} // every file a Replace reported as written
	var wg sync.WaitGroup
	for i := range stores {
		wg.Go(func() {
			for n := range 25 {
				for {
					cur, etag, err := stores[i].Read()
					if err != nil {
						t.Error(err)
						return
					}
					// the new file holds the one it was built from: the history is a chain
					next := append(append([]byte{}, cur...), fmt.Sprintf("|%d.%d", i, n)...)
					if _, _, err := stores[i].Replace(next, etag); errors.Is(err, ErrChanged) {
						continue
					} else if err != nil {
						t.Error(err)
						return
					}
					mu.Lock()
					made[string(next)] = true
					mu.Unlock()
					break
				}
			}
		})
	}
	wg.Wait()
	final, _, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	for f := range made {
		if !strings.HasPrefix(string(final), f) {
			t.Fatalf("a write reported as made is not in the final file:\n%q\nfinal:\n%q", f, final)
		}
	}
	if len(made) != 50 {
		t.Fatalf("%d writes, want 50", len(made))
	}
}

func TestReplaceWaitsWhileAnotherStoreWrites(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	unlock, err := lockSave(s.SaveDir)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan time.Time, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		released <- time.Now()
		unlock()
	}()
	if _, _, err := s.Replace(validSave("new"), ETag(old)); err != nil {
		t.Fatalf("Replace after the other writer ended: %v", err)
	}
	ended := time.Now()
	if r := <-released; ended.Before(r) {
		t.Fatal("Replace did not wait for the other writer")
	}
	if string(mustRead(t, p)) != string(validSave("new")) {
		t.Fatal("the save was not replaced")
	}
	if entries, _ := os.ReadDir(s.SaveDir); len(entries) != 1 {
		t.Fatalf("SaveDir holds %d entries, want exactly the save", len(entries))
	}
}

func TestReplaceGivesUpWhenAnotherStoreWritesTooLong(t *testing.T) {
	saved := lockWait
	lockWait = 300 * time.Millisecond
	t.Cleanup(func() { lockWait = saved })
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	unlock, err := lockSave(s.SaveDir)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Replace(validSave("new"), ETag(old))
	unlock()
	if err == nil {
		t.Fatal("Replace wrote while another writer held the save")
	}
	for _, sentinel := range []error{ErrNoSave, ErrChanged, ErrNotSave} {
		if errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want none of the sentinels", err)
		}
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
	if _, err := os.Stat(s.BackupDir); !os.IsNotExist(err) {
		t.Fatal("a backup was written")
	}
	if entries, _ := os.ReadDir(s.SaveDir); len(entries) != 1 {
		t.Fatalf("SaveDir holds %d entries after the lock ended, want exactly the save", len(entries))
	}
}

// The check of ReplaceChecked runs while the lock is held, before the file is read: its error comes back as it is, with
// nothing written and no backup; without an error the write goes on.
func TestReplaceCheckedRunsTheCheckUnderTheLock(t *testing.T) {
	s := newStore(t)
	old := validSave("old")
	p := writeSave(t, s, old)
	refused := errors.New("not now")
	held := false
	_, _, err := s.ReplaceChecked(validSave("new"), ETag(old), func() error {
		_, err := os.Stat(filepath.Join(s.SaveDir, LockName))
		held = err == nil
		return refused
	})
	if err != refused {
		t.Fatalf("err = %v, want the check's own error", err)
	}
	if !held {
		t.Fatal("the check ran without the lock")
	}
	if string(mustRead(t, p)) != string(old) {
		t.Fatal("save changed")
	}
	if _, err := os.Stat(s.BackupDir); !os.IsNotExist(err) {
		t.Fatal("a backup was written")
	}
	if entries, _ := os.ReadDir(s.SaveDir); len(entries) != 1 {
		t.Fatalf("SaveDir holds %d entries, want exactly the save", len(entries))
	}
	// a check that lets it go on
	called := false
	if _, _, err := s.ReplaceChecked(validSave("new"), ETag(old), func() error { called = true; return nil }); err != nil || !called {
		t.Fatalf("err = %v, called %v", err, called)
	}
	if string(mustRead(t, p)) != string(validSave("new")) {
		t.Fatal("the save was not replaced")
	}
	// a file that is no save is refused before the check
	if _, _, err := s.ReplaceChecked([]byte("x"), ETag(old), func() error { t.Error("checked"); return nil }); !errors.Is(err, ErrNotSave) {
		t.Fatalf("err = %v", err)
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
