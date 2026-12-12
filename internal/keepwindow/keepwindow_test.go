package keepwindow

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/fredmayor88/acr-car-lab-companion/internal/appicon"
)

func TestMenuLine(t *testing.T) {
	for m, want := range map[int]string{
		25: "Driving kept: 25 minutes…",
		15: "Driving kept: 15 minutes…",
		60: "Driving kept: 60 minutes…",
	} {
		if got := MenuLine(m); got != want {
			t.Errorf("MenuLine(%d) = %q, want %q", m, got, want)
		}
	}
}

func TestTexts(t *testing.T) {
	if Label != "Minutes of driving to keep (15 to 60):" {
		t.Errorf("Label = %q", Label)
	}
	if Note1 != "Only driving counts. Time in the menus, or with the game closed, drops nothing." {
		t.Errorf("Note1 = %q", Note1)
	}
	if Note2 != "A shorter time drops the oldest driving at once." {
		t.Errorf("Note2 = %q", Note2)
	}
}

func TestCheck(t *testing.T) {
	cases := []struct {
		text    string
		current int
		value   int
		ok      bool
	}{
		{"40", 25, 40, true},
		{"15", 25, 15, true},
		{"60", 25, 60, true},
		{"25", 25, 25, true},
		{" 30 ", 25, 30, true},
		{"", 25, 25, false},
		{"", 40, 40, false},
		{"7", 25, 15, false},
		{"14", 25, 15, false},
		{"0", 25, 15, false},
		{"99", 25, 60, false},
		{"61", 25, 60, false},
		{"4x", 25, 25, false},
		{"x", 33, 33, false},
		{"-5", 25, 15, false},
		{"25.5", 25, 25, false},
	}
	for _, c := range cases {
		value, ok := Check(c.text, c.current)
		if value != c.value || ok != c.ok {
			t.Errorf("Check(%q, %d) = %d, %v; want %d, %v", c.text, c.current, value, ok, c.value, c.ok)
		}
	}
}

// ico builds an .ico file with one entry per size; each image is 4 bytes of its size.
func ico(sizes ...int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	offset := 6 + 16*len(sizes)
	for _, s := range sizes {
		w := byte(s)
		if s >= 256 {
			w = 0
		}
		b.Write([]byte{w, w, 0, 0})
		binary.Write(&b, binary.LittleEndian, [2]uint16{1, 32})
		binary.Write(&b, binary.LittleEndian, [2]uint32{4, uint32(offset)})
		offset += 4
	}
	for _, s := range sizes {
		binary.Write(&b, binary.LittleEndian, uint32(s))
	}
	return b.Bytes()
}

func TestPickIcon(t *testing.T) {
	cases := []struct {
		sizes []int
		want  int
		got   uint32
	}{
		{[]int{32}, 16, 32},
		{[]int{16, 32, 48}, 16, 16},
		{[]int{16, 32, 48}, 20, 32}, // the smallest one not smaller
		{[]int{16, 32, 48}, 40, 48},
		{[]int{16, 32, 48}, 64, 48}, // none large enough: the largest
		{[]int{48, 256, 16}, 100, 256},
	}
	for _, c := range cases {
		img, ok := pickIcon(ico(c.sizes...), c.want)
		if !ok || len(img) != 4 || binary.LittleEndian.Uint32(img) != c.got {
			t.Errorf("sizes %v, want %d: ok %v, image %x; want the %d one", c.sizes, c.want, ok, img, c.got)
		}
	}
	for _, bad := range [][]byte{nil, {0, 0, 1, 0}, ico(16)[:10], append(ico(16)[:18], 0xff, 0xff, 0, 0)} {
		if _, ok := pickIcon(bad, 16); ok {
			t.Errorf("%x: ok", bad)
		}
	}
	img, ok := pickIcon(appicon.ICO, 32)
	if !ok || !bytes.HasPrefix(img, []byte("\x89PNG")) {
		t.Fatalf("the program's icon: ok %v, %d bytes", ok, len(img))
	}
}

func TestLayout(t *testing.T) {
	for _, dpi := range []int{96, 120, 144, 192} {
		line := 15 * dpi / 96
		for _, c := range []struct{ textW, labelH, note1H, note2H int }{
			{430 * dpi / 96, line, line, line},        // the usual font: one line each
			{maxTextWidth(dpi), line, 2 * line, line}, // a larger font: the first note wraps
			{100, line, line, line},                   // narrower than the buttons
		} {
			l := layout(dpi, c.textW, line, c.labelH, c.note1H, c.note2H)
			parts := map[string]box{"label": l.Label, "edit": l.Edit, "note1": l.Note1, "note2": l.Note2, "ok": l.OK, "cancel": l.Cancel}
			for name, b := range parts {
				if b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 || b.X+b.W > l.W || b.Y+b.H > l.H {
					t.Errorf("dpi %d %+v: %s %+v is outside the window %dx%d", dpi, c, name, b, l.W, l.H)
				}
			}
			// Top to bottom: label, box, the two notes, buttons; the buttons side by side at the right.
			if l.Label.Y+l.Label.H > l.Edit.Y || l.Edit.Y+l.Edit.H > l.Note1.Y || l.Note1.Y+l.Note1.H > l.Note2.Y || l.Note2.Y+l.Note2.H > l.OK.Y {
				t.Errorf("dpi %d %+v: rows overlap: %+v", dpi, c, l)
			}
			if l.OK.Y != l.Cancel.Y || l.OK.X+l.OK.W > l.Cancel.X || l.W-(l.Cancel.X+l.Cancel.W) != l.Label.X {
				t.Errorf("dpi %d %+v: buttons %+v, %+v", dpi, c, l.OK, l.Cancel)
			}
			if l.Note1.W < c.textW || l.Note2.W < c.textW || l.Label.W < c.textW {
				t.Errorf("dpi %d %+v: texts cut: %+v", dpi, c, l)
			}
			if l.Note1.H != c.note1H || l.Note2.H != c.note2H || l.Label.H != c.labelH {
				t.Errorf("dpi %d %+v: text heights %d, %d, %d", dpi, c, l.Label.H, l.Note1.H, l.Note2.H)
			}
		}
	}
	small, large := layout(96, 430, 15, 15, 15, 15), layout(192, 860, 30, 30, 30, 30)
	if large.W < 2*small.W-2 || large.H < 2*small.H-2 {
		t.Errorf("at 192 dpi %dx%d, at 96 %dx%d: want twice as large", large.W, large.H, small.W, small.H)
	}
	if maxTextWidth(96) != 600 || maxTextWidth(192) != 1200 {
		t.Errorf("maxTextWidth %d, %d", maxTextWidth(96), maxTextWidth(192))
	}
}

// A failure is tried again at the next call; a success is done once.
func TestUntilDone(t *testing.T) {
	var once untilDone
	calls := 0
	fail := errors.New("no")
	f := func() error {
		calls++
		if calls < 3 {
			return fail
		}
		return nil
	}
	for i, want := range []error{fail, fail, nil, nil, nil} {
		if err := once.do(f); err != want {
			t.Fatalf("call %d: %v, want %v", i+1, err, want)
		}
	}
	if calls != 3 {
		t.Fatalf("f ran %d times, want 3", calls)
	}
}
