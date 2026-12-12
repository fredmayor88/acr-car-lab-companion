// Package keepwindow is the small window where the player sets how many minutes of driving the
// program keeps, with its texts and rules. The rules and the layout are pure; the window itself
// (keepwindow_windows.go) is plain Win32.
package keepwindow

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/fredmayor88/acr-car-lab-companion/internal/telemetry"
)

// The window's texts.
const (
	Label = "Minutes of driving to keep (15 to 60):"
	Note1 = "Only driving counts. Time in the menus, or with the game closed, drops nothing."
	Note2 = "A shorter time drops the oldest driving at once."
)

// MenuLine is the tray menu's line for the length m: it opens the window.
func MenuLine(m int) string {
	return fmt.Sprintf("Driving kept: %d minutes…", m)
}

// Check is what OK does with the box's text, the window opened with current. A whole number from
// 15 to 60 is accepted: value is it and ok is true. Anything else is not: value is what to put
// back in the box, the nearest limit for a number out of range, current for an empty box or text
// that is not a whole number.
func Check(text string, current int) (value int, ok bool) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	switch {
	case err != nil:
		return current, false
	case n < telemetry.MinKeepMinutes:
		return telemetry.MinKeepMinutes, false
	case n > telemetry.MaxKeepMinutes:
		return telemetry.MaxKeepMinutes, false
	}
	return n, true
}

// pickIcon finds in an .ico file the image of the smallest icon not smaller than size pixels (or
// the largest if none is), and returns its bytes (a PNG or a bitmap, as the file holds it).
func pickIcon(ico []byte, size int) ([]byte, bool) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	if n == 0 || len(ico) < 6+16*n {
		return nil, false
	}
	best, bestSize := -1, 0
	for i := range n {
		w := int(ico[6+16*i])
		if w == 0 {
			w = 256
		}
		better := best < 0 ||
			(w >= size && (bestSize < size || w < bestSize)) ||
			(w < size && bestSize < size && w > bestSize)
		if better {
			best, bestSize = i, w
		}
	}
	e := ico[6+16*best:]
	length := int(binary.LittleEndian.Uint32(e[8:]))
	offset := int(binary.LittleEndian.Uint32(e[12:]))
	if length <= 0 || offset < 0 || offset > len(ico) || length > len(ico)-offset {
		return nil, false
	}
	return ico[offset : offset+length], true
}

// box is a control's place in the window's client area, in pixels.
type box struct{ X, Y, W, H int }

// places is where everything goes, and the size of the client area.
type places struct {
	W, H                                  int
	Label, Edit, Note1, Note2, OK, Cancel box
}

// scale is v pixels at 96 dpi, at dpi.
func scale(v, dpi int) int { return (v*dpi + 48) / 96 }

// maxTextWidth is the widest the texts may be at dpi: a longer one wraps (with the usual font,
// none is that long).
func maxTextWidth(dpi int) int { return scale(600, dpi) }

// layout places the controls for dpi, given the width of the column of texts (the widest text,
// at most maxTextWidth), the height of one line of text, and the heights of the label and the
// two notes at that width, all measured in the window's font at that dpi.
func layout(dpi, textW, lineH, labelH, note1H, note2H int) places {
	s := func(v int) int { return scale(v, dpi) }
	margin := s(12)
	btnW, btnGap := s(75), s(6)
	btnH := max(s(23), lineH+s(8))
	editW, editH := s(64), max(s(23), lineH+s(8)) // the box and its up and down buttons
	width := max(textW, 2*btnW+btnGap)

	var p places
	y := margin
	p.Label = box{margin, y, width, labelH}
	y += labelH + s(6)
	p.Edit = box{margin, y, editW, editH}
	y += editH + s(10)
	p.Note1 = box{margin, y, width, note1H}
	y += note1H + s(4)
	p.Note2 = box{margin, y, width, note2H}
	y += note2H + s(16)
	p.OK = box{margin + width - 2*btnW - btnGap, y, btnW, btnH}
	p.Cancel = box{margin + width - btnW, y, btnW, btnH}
	y += btnH + margin
	p.W, p.H = width+2*margin, y
	return p
}

// untilDone runs a function until it succeeds once: a failure is tried again at the next call.
type untilDone struct {
	mu   sync.Mutex
	done bool
}

func (u *untilDone) do(f func() error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.done {
		return nil
	}
	if err := f(); err != nil {
		return err
	}
	u.done = true
	return nil
}
