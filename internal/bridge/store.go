// Package bridge serves the game's setups save file to the ACR Setup Studio web page.
package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/renameover"
)

const SaveName = "CarSetupsDataSaveSlot.sav"
const MaxSaveBytes = 16 << 20

var ErrNoSave = errors.New("no-save")
var ErrChanged = errors.New("changed")
var ErrNotSave = errors.New("not-a-setups-save")

// ETag returns the HTTP form of the content hash: a quoted lower-case hex SHA-256.
func ETag(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// CheckSave returns ErrNotSave unless b looks like a setups save file.
func CheckSave(b []byte) error {
	if len(b) > MaxSaveBytes || !bytes.HasPrefix(b, []byte("GVAS")) ||
		!bytes.Contains(b, []byte("CarSetupsSaveGameData\x00")) {
		return ErrNotSave
	}
	return nil
}

// Store reads and replaces the save file in SaveDir, keeping backups in BackupDir.
type Store struct {
	SaveDir   string
	BackupDir string
	Now       func() time.Time // local time; names the backup

	mu sync.Mutex // one Replace at a time; use a *Store, never a copy
}

type Info struct {
	Found    bool
	ETag     string
	Size     int64
	Modified time.Time
}

func (s *Store) savePath() string { return filepath.Join(s.SaveDir, SaveName) }

// Info describes the save file. A missing folder or file is Found=false, not an error.
func (s *Store) Info() (Info, error) {
	data, _, err := s.Read()
	if errors.Is(err, ErrNoSave) {
		return Info{}, nil
	}
	if err != nil {
		return Info{}, err
	}
	st, err := os.Stat(s.savePath())
	if err != nil {
		return Info{}, fmt.Errorf("stat save file: %w", err)
	}
	return Info{Found: true, ETag: ETag(data), Size: int64(len(data)), Modified: st.ModTime()}, nil
}

// Read returns the save file's bytes and etag, or ErrNoSave.
func (s *Store) Read() ([]byte, string, error) {
	data, err := os.ReadFile(s.savePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", ErrNoSave
	}
	if err != nil {
		return nil, "", fmt.Errorf("read save file: %w", err)
	}
	return data, ETag(data), nil
}

// afterCompare, when set, runs in Replace right after the etag matched: tests make two writers meet there.
var afterCompare func()

// Replace swaps the save file for data after backing up the current one.
// It fails with ErrNotSave, ErrNoSave or ErrChanged (ifMatch differs from the
// current etag) before touching anything. On any other failure the save file
// is left as it was and no temporary file remains.
//
// From the compare to the rename it holds the save folder's lock (LockName), which every Store takes, in any
// process: a second writer waits, then finds the file changed. A writer that holds it longer than lockWait makes
// Replace fail with nothing written.
func (s *Store) Replace(data []byte, ifMatch string) (etag, backup string, err error) {
	return s.ReplaceChecked(data, ifMatch, nil)
}

// ReplaceChecked is Replace with check, called while the lock is held, after the etag matched and before the backup:
// the last moment before anything is written. An error of check is returned as it is, with nothing written. nil: no
// check.
func (s *Store) ReplaceChecked(data []byte, ifMatch string, check func() error) (etag, backup string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := CheckSave(data); err != nil {
		return "", "", err
	}
	unlock, err := lockSave(s.SaveDir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", ErrNoSave // no save folder
	}
	if err != nil {
		return "", "", fmt.Errorf("lock the save file (another write may still run): %w", err)
	}
	defer unlock()
	current, currentETag, err := s.Read()
	if err != nil {
		return "", "", err
	}
	if currentETag != ifMatch {
		return "", "", ErrChanged
	}
	if afterCompare != nil {
		afterCompare()
	}
	if check != nil {
		if err := check(); err != nil {
			return "", "", err
		}
	}
	backup, err = s.writeBackup(current)
	if err != nil {
		return "", "", err
	}
	tmp, err := os.CreateTemp(s.SaveDir, ".companion-*.tmp")
	if err != nil {
		return "", "", fmt.Errorf("create temporary file: %w", err)
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(data)
	if werr == nil {
		werr = tmp.Sync()
	}
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmpName)
		return "", "", fmt.Errorf("write temporary file: %w", werr)
	}
	// tried again for a moment while another program (the MCP server, the game) has the save open
	if err := renameover.Rename(tmpName, s.savePath()); err != nil {
		os.Remove(tmpName)
		return "", "", fmt.Errorf("replace save file: %w", err)
	}
	return ETag(data), backup, nil
}

// writeBackup stores current in BackupDir under a timestamped name that never
// overwrites an existing backup, and returns its full path.
func (s *Store) writeBackup(current []byte) (string, error) {
	if err := os.MkdirAll(s.BackupDir, 0o755); err != nil {
		return "", fmt.Errorf("create backup folder: %w", err)
	}
	stem := strings.TrimSuffix(SaveName, ".sav") + "_" + s.Now().Format("2006-01-02_15-04-05")
	for n := 1; ; n++ {
		name := stem + ".sav"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.sav", stem, n)
		}
		path := filepath.Join(s.BackupDir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("create backup: %w", err)
		}
		_, werr := f.Write(current)
		if werr == nil {
			werr = f.Sync()
		}
		cerr := f.Close()
		if werr == nil {
			werr = cerr
		}
		if werr != nil {
			os.Remove(path)
			return "", fmt.Errorf("write backup: %w", werr)
		}
		return path, nil
	}
}
