// Package renameover puts a new file in place of an old one by renaming it over the old one. Windows refuses that
// while another program has the old file open (to read it, for example), so a refusal is tried again for a moment.
package renameover

import (
	"os"
	"time"
)

const (
	tries = 5
	pause = 40 * time.Millisecond
)

var rename = os.Rename // tests count the tries

// Rename renames tmp to target, replacing target. A refusal because target (or tmp) is open elsewhere is tried again,
// up to 5 times in all, 40 ms apart; any other error is returned at once. On an error nothing was renamed: tmp is
// still there, and the caller removes it.
func Rename(tmp, target string) error {
	var err error
	for i := range tries {
		if i > 0 {
			time.Sleep(pause)
		}
		if err = rename(tmp, target); err == nil || !busy(err) {
			return err
		}
	}
	return err
}
