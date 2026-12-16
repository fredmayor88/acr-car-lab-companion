// Package applog writes the app's log file: one line per entry, straight to disk, with
// private paths hidden.
package applog

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxSize = 1 << 20 // a write that finds the file larger than this starts a new one
	hardMax = 2 << 20 // if that rename fails, a file larger than this is emptied
)

// Log appends lines to <dir>\<name>.log. Safe for concurrent use.
type Log struct {
	mu      sync.Mutex
	path    string
	oldPath string // where a full file goes: <dir>\<name>-old.log
	now     func() time.Time
	hide    *regexp.Regexp // any key, longest first, any letter case
	keys    []string
	with    map[string]string // key -> replacement
	openErr error
	closed  bool
}

// Open the app's log, companion.log, in dir (created if missing). now: the clock. hide: text
// to hide, mapped to its replacement, matched in any letter case. Open never fails: if the
// file cannot be opened, Printf does nothing and Recent says why.
func Open(dir string, now func() time.Time, hide map[string]string) *Log {
	return OpenNamed(dir, "companion", now, hide)
}

// OpenNamed opens the log <name>.log in dir, as Open does; a full one becomes <name>-old.log.
func OpenNamed(dir, name string, now func() time.Time, hide map[string]string) *Log {
	l := &Log{path: filepath.Join(dir, name+".log"), oldPath: filepath.Join(dir, name+"-old.log"), now: now, with: maps.Clone(hide)}
	for k := range hide {
		if k != "" {
			l.keys = append(l.keys, k)
		}
	}
	if len(l.keys) > 0 {
		sort.Slice(l.keys, func(i, j int) bool { return len(l.keys[i]) > len(l.keys[j]) })
		quoted := make([]string, len(l.keys))
		for i, k := range l.keys {
			quoted[i] = regexp.QuoteMeta(k)
		}
		l.hide = regexp.MustCompile("(?i)" + strings.Join(quoted, "|"))
	}

	if dir == "" {
		l.openErr = errors.New("no folder is set")
		return l
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		l.openErr = err
		return l
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		l.openErr = err
		return l
	}
	f.Close()
	return l
}

// Path is the full path of the current log file.
func (l *Log) Path() string { return l.path }

// Printf writes one line: the local time, a space, the message. Line breaks in the
// message become spaces.
func (l *Log) Printf(format string, args ...any) {
	msg := strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(fmt.Sprintf(format, args...))
	line := l.now().Format("2006-01-02 15:04:05") + " " + l.hidden(msg) + "\n"

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.openErr != nil || l.closed {
		return
	}
	flags := os.O_APPEND | os.O_CREATE | os.O_WRONLY
	if info, err := os.Stat(l.path); err == nil && info.Size() > maxSize {
		// If the rename fails (the old file is held open, for example), keep appending and try
		// again on the next write; start over only past hardMax, so the size cap still holds.
		if os.Rename(l.path, l.oldPath) != nil && info.Size() > hardMax {
			flags |= os.O_TRUNC
		}
	}
	// Open for each line: another process may append too, and nothing waits in a buffer.
	f, err := os.OpenFile(l.path, flags, 0o644)
	if err != nil {
		return
	}
	f.WriteString(line)
	f.Close()
}

// Recent returns the last n lines of the current file, oldest first, each ending in \n.
func (l *Log) Recent(n int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.openErr != nil {
		return l.hidden("The log could not be opened: "+l.openErr.Error()) + "\n"
	}
	data, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		return l.hidden("The log could not be read: "+err.Error()) + "\n"
	}
	// A power cut can leave zero bytes in the file; the clipboard takes no NUL.
	data = bytes.ReplaceAll(data, []byte{0}, nil)
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.Join(lines, "")
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

// Close stops the log; later lines are not written.
func (l *Log) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
}

func (l *Log) hidden(s string) string {
	if l.hide == nil {
		return s
	}
	return l.hide.ReplaceAllStringFunc(s, func(m string) string {
		for _, k := range l.keys {
			if strings.EqualFold(k, m) {
				return l.with[k]
			}
		}
		return m
	})
}
