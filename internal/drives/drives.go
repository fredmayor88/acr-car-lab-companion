// Package drives keeps the drive files (.acrdrive) in one folder. A drive file is only bytes
// with a name here. The name rule in CheckName and the never-replace rule in Create are the
// guard for everything the web page can ask of the disk.
package drives

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const Ext = ".acrdrive"
const MaxBytes = int64(2) << 30

const maxNameRunes = 200

var ErrBadName = errors.New("bad-name")
var ErrNoFile = errors.New("no-file")
var ErrTooLarge = errors.New("too-large")

// Folder is the drives folder. Use a *Folder, never a copy.
type Folder struct {
	Max int64 // largest file in bytes; 0 means MaxBytes

	mu  sync.Mutex // guards dir, and makes taking a free name one step
	dir string
}

func New(dir string) *Folder { return &Folder{dir: dir} }

func (f *Folder) Dir() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dir
}

func (f *Folder) SetDir(dir string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dir = dir
}

// Make creates the folder if it is missing.
func (f *Folder) Make() error { return os.MkdirAll(f.Dir(), 0o755) }

func (f *Folder) limit() int64 {
	if f.Max > 0 {
		return f.Max
	}
	return MaxBytes
}

func hasExt(name string) bool {
	return len(name) >= len(Ext) && strings.EqualFold(name[len(name)-len(Ext):], Ext)
}

var deviceNames = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

func isDevice(stem string) bool {
	s := strings.ToUpper(strings.TrimRight(stem, " "))
	if deviceNames[s] {
		return true
	}
	return len(s) == 4 && (strings.HasPrefix(s, "COM") || strings.HasPrefix(s, "LPT")) &&
		s[3] >= '1' && s[3] <= '9'
}

// CheckName returns ErrBadName unless name is a legal drive file name.
func CheckName(name string) error {
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxNameRunes || !hasExt(name) {
		return ErrBadName
	}
	base := name[:len(name)-len(Ext)]
	if base == "" || strings.HasSuffix(base, " ") || strings.HasSuffix(base, ".") {
		return ErrBadName
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ErrBadName
		}
	}
	stem, _, _ := strings.Cut(base, ".")
	if isDevice(stem) {
		return ErrBadName
	}
	return nil
}

type File struct {
	Name     string
	Size     int64
	Modified time.Time
}

// List returns the drive files directly in the folder, newest first, ties by name.
// A missing folder is an empty list.
func (f *Folder) List() ([]File, error) {
	entries, err := os.ReadDir(f.Dir())
	if errors.Is(err, os.ErrNotExist) {
		return []File{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []File{}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || CheckName(name) != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed while listing
		}
		out = append(out, File{Name: name, Size: info.Size(), Modified: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Modified.Equal(out[j].Modified) {
			return out[i].Modified.After(out[j].Modified)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Open opens a drive file for reading and returns it with its size.
func (f *Folder) Open(name string) (*os.File, int64, error) {
	if err := CheckName(name); err != nil {
		return nil, 0, err
	}
	p := filepath.Join(f.Dir(), name)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return nil, 0, ErrNoFile
	}
	fh, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, ErrNoFile
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := fh.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		fh.Close()
		if err == nil {
			err = ErrNoFile
		}
		return nil, 0, err
	}
	return fh, fi.Size(), nil
}

// bodyReader remembers a failure of the body, so it is not mistaken for a disk failure.
type bodyReader struct {
	r   io.Reader
	err error
}

func (b *bodyReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}

// Create writes body to a new file and never replaces anything: when name is taken it uses
// "<base> (2)<ext>", "<base> (3)<ext>" and so on. It returns the name used and its full path.
func (f *Folder) Create(name string, body io.Reader) (written, path string, err error) {
	if err := CheckName(name); err != nil {
		return "", "", err
	}
	dir := f.Dir()
	if dir, err = filepath.Abs(dir); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	tmp, err := os.CreateTemp(dir, ".drive-*.tmp")
	if err != nil {
		return "", "", err
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	max := f.limit()
	br := &bodyReader{r: body}
	n, err := io.Copy(tmp, io.LimitReader(br, max+1))
	if br.err != nil {
		return "", "", fmt.Errorf("reading body: %w", br.err)
	}
	if err != nil {
		return "", "", err
	}
	if n > max {
		return "", "", ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		return "", "", err
	}
	if err := tmp.Close(); err != nil {
		return "", "", err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	base := name[:len(name)-len(Ext)]
	ext := name[len(name)-len(Ext):]
	for i := 1; ; i++ {
		cand := name
		if i > 1 {
			// Keep the candidate legal: shorten the base when the suffix would pass the limit.
			suffix := fmt.Sprintf(" (%d)%s", i, ext)
			b := []rune(base)
			if room := maxNameRunes - utf8.RuneCountInString(suffix); len(b) > room {
				b = b[:room]
			}
			cand = strings.TrimRight(string(b), " .") + suffix
			if err := CheckName(cand); err != nil {
				return "", "", err
			}
		}
		p := filepath.Join(dir, cand)
		fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		fh.Close()
		if err := os.Rename(tmpName, p); err != nil {
			os.Remove(p)
			return "", "", err
		}
		done = true
		return cand, p, nil
	}
}
