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
	"unicode"
	"unicode/utf8"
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
	words   *regexp.Regexp    // any word key, longest first, any letter case
	wkeys   []string
	wone    []*regexp.Regexp  // each word key alone, anchored at the start, any letter case; the order of wkeys
	wwith   map[string]string // word key -> replacement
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
	return OpenHiding(dir, name, now, hide, nil)
}

// OpenHiding is OpenNamed that also hides words: each key of words, in any letter case, mapped to its replacement,
// but only as a whole word: where a letter or a digit stands right before or after it, it is part of another word
// and stays; then a shorter key at the same start is tried, longest first. The keys of hide are hidden first, anywhere.
func OpenHiding(dir, name string, now func() time.Time, hide, words map[string]string) *Log {
	l := &Log{path: filepath.Join(dir, name+".log"), oldPath: filepath.Join(dir, name+"-old.log"), now: now, with: maps.Clone(hide),
		wwith: maps.Clone(words)}
	l.keys, l.hide = keysOf(hide)
	l.wkeys, l.words = keysOf(words)
	for _, k := range l.wkeys {
		l.wone = append(l.wone, regexp.MustCompile("^(?i)"+regexp.QuoteMeta(k)))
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

// keysOf gives the non-empty keys of m, longest first, and a pattern that finds any of them in any letter case (nil
// for none).
func keysOf(m map[string]string) ([]string, *regexp.Regexp) {
	var keys []string
	for k := range m {
		if k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = regexp.QuoteMeta(k)
	}
	return keys, regexp.MustCompile("(?i)" + strings.Join(quoted, "|"))
}

// replacement gives the replacement of the key that m is, in any letter case.
func replacement(keys []string, with map[string]string, m string) string {
	for _, k := range keys {
		if strings.EqualFold(k, m) {
			return with[k]
		}
	}
	return m
}

func (l *Log) hidden(s string) string {
	if l.hide != nil {
		s = l.hide.ReplaceAllStringFunc(s, func(m string) string { return replacement(l.keys, l.with, m) })
	}
	if l.words == nil {
		return s
	}
	var out strings.Builder
	from := 0 // s[:from] is written
	for at := 0; at < len(s); {
		loc := l.words.FindStringIndex(s[at:])
		if loc == nil {
			break
		}
		start := at + loc[0]
		if end, with, ok := l.wordFrom(s, start); ok {
			out.WriteString(s[from:start])
			out.WriteString(with)
			from, at = end, end
			continue
		}
		// part of another word: look again from the next character, where a whole word may start
		_, size := utf8.DecodeRuneInString(s[start:])
		at = start + max(size, 1)
	}
	out.WriteString(s[from:])
	return out.String()
}

// wordFrom finds the longest word key that matches at s[start:] as a whole word: where a longer key matches but is
// part of a word ("somebody.DESKTOP-12ABc"), a shorter key at the same start ("somebody") may still be whole.
func (l *Log) wordFrom(s string, start int) (end int, with string, ok bool) {
	for i, re := range l.wone {
		loc := re.FindStringIndex(s[start:])
		if loc != nil && wordAt(s, start, start+loc[1]) {
			return start + loc[1], l.wwith[l.wkeys[i]], true
		}
	}
	return 0, "", false
}

// wordAt tells whether s[start:end] is a whole word: no letter or digit right before or after it.
func wordAt(s string, start, end int) bool {
	if before, _ := utf8.DecodeLastRuneInString(s[:start]); start > 0 && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
		return false
	}
	if after, _ := utf8.DecodeRuneInString(s[end:]); end < len(s) && (unicode.IsLetter(after) || unicode.IsDigit(after)) {
		return false
	}
	return true
}
