package bridge

import (
	"path/filepath"
	"time"
)

// LockName is the file a write holds beside the save, from before it compares the etag until after it renames: the
// tray app and an AI program's --mcp process are two processes, each with its own Store, and both can write. Without
// it, both could compare the same old file and both rename over it, and the first write would be gone without a word.
const LockName = ".companion-save.lock"

// lockWait is how long a write waits for another one to end; lockPause how often it looks again.
var lockWait = 5 * time.Second

const lockPause = 10 * time.Millisecond

// lockSave takes the lock of the save folder dir, waiting up to lockWait while another writer holds it, and gives
// the function that lets it go. A missing folder gives an error for which errors.Is(err, fs.ErrNotExist) holds.
func lockSave(dir string) (unlock func(), err error) {
	path := filepath.Join(dir, LockName)
	deadline := time.Now().Add(lockWait)
	for {
		unlock, err := tryLock(path)
		if err == nil {
			return unlock, nil
		}
		if !lockBusy(err) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(lockPause)
	}
}
