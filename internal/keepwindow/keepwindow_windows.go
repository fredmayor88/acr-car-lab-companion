//go:build windows

package keepwindow

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procIsDialogMessageW         = user32.NewProc("IsDialogMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procSendMessageW             = user32.NewProc("SendMessageW")
	procSetFocus                 = user32.NewProc("SetFocus")
	procGetFocus                 = user32.NewProc("GetFocus")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procSetWindowTextW           = user32.NewProc("SetWindowTextW")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procMonitorFromRect          = user32.NewProc("MonitorFromRect")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procLoadCursorW              = user32.NewProc("LoadCursorW")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procAdjustWindowRectEx       = user32.NewProc("AdjustWindowRectEx")
	procAdjustWindowRectExForDpi = user32.NewProc("AdjustWindowRectExForDpi")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procSystemParametersInfoW    = user32.NewProc("SystemParametersInfoW")
	procSystemParametersInfoDpi  = user32.NewProc("SystemParametersInfoForDpi")
	procSetThreadDpiAwareness    = user32.NewProc("SetThreadDpiAwarenessContext")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
	procDrawTextW                = user32.NewProc("DrawTextW")
	procCreateFontIndirectW      = gdi32.NewProc("CreateFontIndirectW")
	procDeleteObject             = gdi32.NewProc("DeleteObject")
	procSelectObject             = gdi32.NewProc("SelectObject")
	procGetStockObject           = gdi32.NewProc("GetStockObject")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	procCreateActCtxW            = kernel32.NewProc("CreateActCtxW")
	procActivateActCtx           = kernel32.NewProc("ActivateActCtx")
	procDeactivateActCtx         = kernel32.NewProc("DeactivateActCtx")
	procReleaseActCtx            = kernel32.NewProc("ReleaseActCtx")
)

const (
	wsCaption         = 0x00C00000
	wsSysMenu         = 0x00080000
	wsChild           = 0x40000000
	wsVisible         = 0x10000000
	wsTabStop         = 0x00010000
	wsExControlParent = 0x00010000
	wsExClientEdge    = 0x00000200
	esNumber          = 0x2000
	esAutoHScroll     = 0x0080
	ssNoPrefix        = 0x0080
	bsPushButton      = 0x0000
	bsDefPushButton   = 0x0001
	udsSetBuddyInt    = 0x0002
	udsAlignRight     = 0x0004
	udsArrowKeys      = 0x0020
	udsNoThousands    = 0x0080
	dtWordBreak       = 0x0010
	dtCalcRect        = 0x0400
	dtNoPrefix        = 0x0800

	wmActivate    = 0x0006
	wmClose       = 0x0010
	wmDestroy     = 0x0002
	wmSetFont     = 0x0030
	wmSetIcon     = 0x0080
	wmCommand     = 0x0111
	wmDpiChanged  = 0x02E0
	wmUser        = 0x0400
	dmGetDefID    = wmUser + 0
	dcHasDefID    = 0x534B
	emSetSel      = 0x00B1
	emSetLimit    = 0x00C5
	udmSetBuddy   = wmUser + 105
	udmSetRange32 = wmUser + 111
	udmSetPos32   = wmUser + 113

	idOK       = 1
	idCancel   = 2
	idEdit     = 100
	idUpDown   = 101
	bnClicked  = 0
	waInactive = 0

	swShow            = 5
	swpNoZOrder       = 0x0004
	swpNoActivate     = 0x0010
	monitorNearest    = 2
	spiGetNonClient   = 0x0029
	colorBtnFace      = 15
	idcArrow          = 32512
	iccUpDownClass    = 0x0010
	defaultGUIFont    = 17
	iconSmall         = 0
	iconBig           = 1
	errClassExists    = 1410
	windowStyle       = wsCaption | wsSysMenu // fixed size: no sizing border, no minimize or maximize box
	windowExStyle     = wsExControlParent
	className         = "ACRSetupStudioCompanionKeepWindow"
	perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, (HANDLE)-4

	actCtxResourceNameValid = 0x0008      // ACTCTX_FLAG_RESOURCE_NAME_VALID
	shellManifestID         = 124         // the manifest in shell32.dll that names common controls 6
	invalidHandle           = ^uintptr(0) // INVALID_HANDLE_VALUE
)

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

type logFont struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality, Pitch    byte
	FaceName                                       [32]uint16
}

type nonClientMetrics struct {
	Size                                   uint32
	BorderWidth, ScrollWidth, ScrollHeight int32
	CaptionWidth, CaptionHeight            int32
	CaptionFont                            logFont
	SmCaptionWidth, SmCaptionHeight        int32
	SmCaptionFont                          logFont
	MenuWidth, MenuHeight                  int32
	MenuFont, StatusFont, MessageFont      logFont
	PaddedBorderWidth                      int32
}

type iccEx struct{ Size, ICC uint32 } // INITCOMMONCONTROLSEX

// actCtx is ACTCTXW.
type actCtx struct {
	Size                  uint32
	Flags                 uint32
	Source                *uint16
	ProcessorArchitecture uint16
	LangID                uint16
	AssemblyDirectory     *uint16
	ResourceName          uintptr
	ApplicationName       *uint16
	Module                uintptr
}

// Window shows the window, one at a time. Its methods are safe to call from any goroutine.
type Window struct {
	Title string                           // the window's title
	Icon  []byte                           // the window's icon, as an .ico file; nil: none
	Log   func(format string, args ...any) // gets a line when the window is drawn in the classic look; nil: none

	mu      sync.Mutex
	open    bool    // a window is being made, is open, or its result is being handed over
	hwnd    uintptr // the open window; 0 while it is being made and once it is gone
	closing bool    // Close was called while the window was being made
}

// Show opens the window with the texts t and start in the box, or brings the open window to the
// front as it is. When the
// window closes, done is called on the window's own goroutine: with the value and ok true after
// OK with a whole number from 15 to 60; with ok false after Cancel, Esc, the window's X or
// Close; with err set if the window could not be made.
func (w *Window) Show(t lang.Texts, start int, done func(value int, ok bool, err error)) {
	w.mu.Lock()
	open, hwnd := w.open, w.hwnd
	if !open {
		w.open, w.closing = true, false
	}
	w.mu.Unlock()
	if !open {
		go w.run(t, start, done)
	} else if hwnd != 0 {
		procSetForegroundWindow.Call(hwnd) // outside the lock: it may wait for the window's thread
	}
}

// Close closes the open window, if any, as Cancel does. It does not wait for it.
func (w *Window) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hwnd != 0 {
		procPostMessageW.Call(w.hwnd, wmClose, 0, 0)
	} else if w.open {
		w.closing = true
	}
}

func (w *Window) run(t lang.Texts, start int, done func(int, bool, error)) {
	// The window belongs to the thread that makes it and its messages come to that thread. The
	// thread is not unlocked: it ends with this goroutine, and its DPI setting with it.
	runtime.LockOSThread()
	value, ok, err := w.loop(t, start)
	w.mu.Lock()
	w.hwnd = 0
	w.mu.Unlock()
	done(value, ok, err)
	w.mu.Lock()
	w.open = false
	w.mu.Unlock()
}

func (w *Window) log(format string, args ...any) {
	if w.Log != nil {
		w.Log(format, args...)
	}
}

// themed creates and activates, on the calling thread, an activation context that names common
// controls version 6, from the manifest Windows keeps in its own shell32.dll. The controls made
// on the thread while it is active are drawn in the current Windows look (visual styles) instead
// of the classic look. undo deactivates and releases it, on the same thread.
func themed() (undo func(), err error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, fmt.Errorf("find the system folder: %w", err)
	}
	source, _ := windows.UTF16PtrFromString(filepath.Join(dir, "shell32.dll"))
	ctx := actCtx{Flags: actCtxResourceNameValid, Source: source, ResourceName: shellManifestID}
	ctx.Size = uint32(unsafe.Sizeof(ctx))
	h, _, e := procCreateActCtxW.Call(uintptr(unsafe.Pointer(&ctx)))
	if h == invalidHandle {
		return nil, fmt.Errorf("create the activation context for common controls 6: %w", winReason(e))
	}
	var cookie uintptr
	if r, _, e := procActivateActCtx.Call(h, uintptr(unsafe.Pointer(&cookie))); r == 0 {
		procReleaseActCtx.Call(h)
		return nil, fmt.Errorf("activate the activation context for common controls 6: %w", winReason(e))
	}
	return func() {
		procDeactivateActCtx.Call(0, cookie)
		procReleaseActCtx.Call(h)
	}, nil
}

// loadCommonControls loads comctl32.dll: version 6 while themed's activation context is active
// (the system's side-by-side copy), else the system folder's version 5. It stays loaded: the
// controls' code is in it.
func loadCommonControls() (windows.Handle, error) {
	h, err := windows.LoadLibraryEx("comctl32.dll", 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return 0, fmt.Errorf("load comctl32.dll: %w", err)
	}
	return h, nil
}

// initCommonControls registers the up and down buttons' window class of the comctl32.dll the
// calling thread's activation context names.
func initCommonControls() error {
	h, err := loadCommonControls()
	if err != nil {
		return err
	}
	p, err := windows.GetProcAddress(h, "InitCommonControlsEx")
	if err != nil {
		return fmt.Errorf("find InitCommonControlsEx: %w", err)
	}
	icc := iccEx{Size: 8, ICC: iccUpDownClass}
	if r, _, _ := syscall.SyscallN(p, uintptr(unsafe.Pointer(&icc))); r == 0 {
		return errors.New("InitCommonControlsEx failed")
	}
	return nil
}

// winReason replaces the error of a failed Windows call when Windows set none.
func winReason(err error) error {
	if err == windows.Errno(0) {
		return errors.New("unknown error")
	}
	return err
}

// state is one open window; only its thread uses it.
type state struct {
	hwnd, label, edit, updown, note1, note2, ok, cancel uintptr
	icon                                                []byte
	texts                                               lang.Texts
	font                                                uintptr
	ownFont                                             bool
	icons                                               [2]uintptr
	dpi                                                 int
	current                                             int
	value                                               int
	accepted                                            bool
	focus                                               uintptr // the control that had the focus when the window was left
}

var (
	states   sync.Map  // hwnd -> *state
	class    untilDone // a failed registration is tried again at the next opening
	instance uintptr
	wndProc  = windows.NewCallback(proc)
)

func registerClass() error {
	return class.do(func() error {
		instance, _, _ = procGetModuleHandleW.Call(0)
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
		name, _ := windows.UTF16PtrFromString(className)
		wc := wndClassEx{
			WndProc:    wndProc,
			Instance:   instance,
			Cursor:     cursor,
			Background: colorBtnFace + 1,
			ClassName:  name,
		}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && err != windows.Errno(errClassExists) {
			return fmt.Errorf("register the window class: %w", winReason(err))
		}
		return nil
	})
}

// loop makes the window, runs its messages until it is gone, and returns what it was closed with.
func (w *Window) loop(t lang.Texts, start int) (int, bool, error) {
	if procSetThreadDpiAwareness.Find() == nil {
		procSetThreadDpiAwareness.Call(perMonitorAwareV2) // on failure the system scales the window
	}
	// The current Windows look for the controls made on this thread, until the window is gone.
	// Without it they are drawn in the classic look, and the window still works.
	if undo, err := themed(); err != nil {
		w.log("keep window: drawn in the classic look: %v", err)
	} else {
		defer undo()
	}
	if err := initCommonControls(); err != nil {
		w.log("keep window: %v", err) // making the up and down buttons then fails and says so
	}
	if err := registerClass(); err != nil {
		return start, false, err
	}

	// The work area of the monitor where the mouse pointer is.
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	at := rect{pt.X, pt.Y, pt.X + 1, pt.Y + 1}
	mon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&at)), monitorNearest)
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	work := mi.Work

	// Made hidden in the middle of that work area, so it gets that monitor's DPI; sized and
	// placed once its font is known.
	cls, _ := windows.UTF16PtrFromString(className)
	title, _ := windows.UTF16PtrFromString(w.Title)
	hwnd, _, err := procCreateWindowExW.Call(windowExStyle, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		windowStyle, uintptr((work.Left+work.Right)/2), uintptr((work.Top+work.Bottom)/2), 1, 1, 0, 0, instance, 0)
	if hwnd == 0 {
		return start, false, fmt.Errorf("make the window: %w", err)
	}
	s := &state{hwnd: hwnd, current: start, value: start, icon: w.Icon, texts: t}
	states.Store(hwnd, s)
	defer states.Delete(hwnd)
	defer s.free()

	s.label = child(hwnd, 0, "STATIC", t.KeepLabel, wsChild|wsVisible|ssNoPrefix, 0)
	s.edit = child(hwnd, wsExClientEdge, "EDIT", strconv.Itoa(start), wsChild|wsVisible|wsTabStop|esNumber|esAutoHScroll, idEdit)
	s.updown = child(hwnd, 0, "msctls_updown32", "", wsChild|wsVisible|udsSetBuddyInt|udsAlignRight|udsArrowKeys|udsNoThousands, idUpDown)
	s.note1 = child(hwnd, 0, "STATIC", t.KeepNote1, wsChild|wsVisible|ssNoPrefix, 0)
	s.note2 = child(hwnd, 0, "STATIC", t.KeepNote2, wsChild|wsVisible|ssNoPrefix, 0)
	s.ok = child(hwnd, 0, "BUTTON", t.OK, wsChild|wsVisible|wsTabStop|bsDefPushButton, idOK)
	s.cancel = child(hwnd, 0, "BUTTON", t.Cancel, wsChild|wsVisible|wsTabStop|bsPushButton, idCancel)
	for _, c := range []uintptr{s.label, s.edit, s.updown, s.note1, s.note2, s.ok, s.cancel} {
		if c == 0 {
			procDestroyWindow.Call(hwnd)
			return start, false, errors.New("make the window's controls")
		}
	}
	send(s.edit, emSetLimit, 2, 0)
	send(s.updown, udmSetRange32, telemetry.MinKeepMinutes, telemetry.MaxKeepMinutes)

	s.dpi = dpiOf(hwnd)
	width, height := s.applyDPI()
	x := work.Left + max(0, (work.Right-work.Left-int32(width))/2)
	y := work.Top + max(0, (work.Bottom-work.Top-int32(height))/2)
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), swpNoZOrder|swpNoActivate)
	send(s.updown, udmSetPos32, 0, uintptr(start))
	setText(s.edit, strconv.Itoa(start))

	w.mu.Lock()
	w.hwnd = hwnd
	closing := w.closing
	w.mu.Unlock()
	if closing {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}

	procShowWindow.Call(hwnd, swShow)
	procSetForegroundWindow.Call(hwnd)
	s.selectBox()

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // WM_QUIT, posted when the window is gone, or a failure
			break
		}
		if r, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m))); r != 0 {
			continue // Tab, Enter, Esc
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return s.value, s.accepted, nil
}

func proc(hwnd, message, wParam, lParam uintptr) uintptr {
	if v, ok := states.Load(hwnd); ok {
		if r, done := v.(*state).handle(uint32(message), wParam, lParam); done {
			return r
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return r
}

// handle answers the messages the window treats itself; done is false for the others.
func (s *state) handle(message uint32, wParam, lParam uintptr) (r uintptr, done bool) {
	switch message {
	case wmCommand:
		id, code := wParam&0xFFFF, wParam>>16&0xFFFF
		switch {
		case id == idOK && code == bnClicked: // the button, or Enter
			s.onOK()
			return 0, true
		case id == idCancel && code == bnClicked: // the button, or Esc
			procDestroyWindow.Call(s.hwnd)
			return 0, true
		}
	case dmGetDefID: // asked by IsDialogMessage: Enter is OK
		return idOK | dcHasDefID<<16, true
	case wmClose: // the window's X, or Close
		procDestroyWindow.Call(s.hwnd)
		return 0, true
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0, true
	case wmActivate:
		if wParam&0xFFFF == waInactive {
			s.focus, _, _ = procGetFocus.Call()
		} else {
			f := s.focus
			if f == 0 {
				f = s.edit
			}
			procSetFocus.Call(f)
		}
		return 0, true
	case wmDpiChanged: // moved to a monitor with another scale
		s.dpi = int(wParam & 0xFFFF)
		width, height := s.applyDPI()
		at := *(*rect)(*(*unsafe.Pointer)(unsafe.Pointer(&lParam)))
		procSetWindowPos.Call(s.hwnd, 0, uintptr(at.Left), uintptr(at.Top), uintptr(width), uintptr(height), swpNoZOrder|swpNoActivate)
		return 0, true
	}
	return 0, false
}

// onOK closes the window with the box's value, or puts the value to use back in the box.
func (s *state) onOK() {
	value, ok := Check(text(s.edit), s.current)
	if ok {
		s.value, s.accepted = value, true
		procDestroyWindow.Call(s.hwnd)
		return
	}
	send(s.updown, udmSetPos32, 0, uintptr(value))
	setText(s.edit, strconv.Itoa(value))
	s.selectBox()
}

func (s *state) selectBox() {
	procSetFocus.Call(s.edit)
	send(s.edit, emSetSel, 0, ^uintptr(0))
}

// applyDPI makes the font and the icons for s.dpi, places the controls and returns the size of
// the window for them.
func (s *state) applyDPI() (width, height int) {
	old, oldOwn := s.font, s.ownFont
	s.font, s.ownFont = messageFont(s.dpi)
	for _, c := range []uintptr{s.label, s.edit, s.note1, s.note2, s.ok, s.cancel} {
		send(c, wmSetFont, s.font, 1)
	}
	if old != 0 && oldOwn {
		procDeleteObject.Call(old)
	}

	// The texts on one line each, unless one is wider than maxTextWidth: then they wrap, and
	// their heights are those at the width they get.
	maxW := maxTextWidth(s.dpi)
	labelW, _ := s.measure(s.texts.KeepLabel, maxW)
	note1W, _ := s.measure(s.texts.KeepNote1, maxW)
	note2W, _ := s.measure(s.texts.KeepNote2, maxW)
	_, lineH := s.measure("0", maxW)
	textW := min(max(labelW, note1W, note2W), maxW)
	_, labelH := s.measure(s.texts.KeepLabel, textW)
	_, note1H := s.measure(s.texts.KeepNote1, textW)
	_, note2H := s.measure(s.texts.KeepNote2, textW)
	p := layout(s.dpi, textW, lineH, labelH, note1H, note2H)
	move(s.label, p.Label)
	move(s.note1, p.Note1)
	move(s.note2, p.Note2)
	move(s.ok, p.OK)
	move(s.cancel, p.Cancel)
	move(s.edit, p.Edit)
	send(s.updown, udmSetBuddy, s.edit, 0) // puts the buttons back at the box's right side, inside its width

	s.setIcons()

	r := rect{0, 0, int32(p.W), int32(p.H)}
	if procAdjustWindowRectExForDpi.Find() == nil {
		procAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&r)), windowStyle, 0, windowExStyle, uintptr(s.dpi))
	} else {
		procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), windowStyle, 0, windowExStyle)
	}
	return int(r.Right - r.Left), int(r.Bottom - r.Top)
}

// measure is the width and height of text in the window's font, wrapped at width as the
// window's text controls wrap it.
func (s *state) measure(t string, width int) (int, int) {
	dc, _, _ := procGetDC.Call(s.hwnd)
	if dc == 0 {
		return min(len(t)*7*s.dpi/96, width), 16 * s.dpi / 96
	}
	defer procReleaseDC.Call(s.hwnd, dc)
	before, _, _ := procSelectObject.Call(dc, s.font)
	defer procSelectObject.Call(dc, before)
	u, _ := windows.UTF16FromString(t)
	r := rect{0, 0, int32(width), 0}
	procDrawTextW.Call(dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dtCalcRect|dtWordBreak|dtNoPrefix)
	return int(r.Right - r.Left), int(r.Bottom - r.Top)
}

// setIcons gives the window the program's icon at the sizes for s.dpi.
func (s *state) setIcons() {
	for i, which := range []uintptr{iconSmall, iconBig} {
		px := []int{16, 32}[i] * s.dpi / 96
		img, ok := pickIcon(s.icon, px)
		if !ok {
			continue
		}
		h, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&img[0])), uintptr(len(img)), 1, 0x00030000, uintptr(px), uintptr(px), 0)
		if h == 0 {
			continue
		}
		send(s.hwnd, wmSetIcon, which, h)
		if s.icons[i] != 0 {
			procDestroyIcon.Call(s.icons[i])
		}
		s.icons[i] = h
	}
}

// free lets go of the font and the icons, once the window is gone.
func (s *state) free() {
	if s.font != 0 && s.ownFont {
		procDeleteObject.Call(s.font)
	}
	for _, h := range s.icons {
		if h != 0 {
			procDestroyIcon.Call(h)
		}
	}
}

// messageFont is the system's message font at dpi; own is false for the stock font used when it
// cannot be had.
func messageFont(dpi int) (font uintptr, own bool) {
	var ncm nonClientMetrics
	ncm.Size = uint32(unsafe.Sizeof(ncm))
	var r uintptr
	if procSystemParametersInfoDpi.Find() == nil {
		r, _, _ = procSystemParametersInfoDpi.Call(spiGetNonClient, uintptr(ncm.Size), uintptr(unsafe.Pointer(&ncm)), 0, uintptr(dpi))
	} else {
		r, _, _ = procSystemParametersInfoW.Call(spiGetNonClient, uintptr(ncm.Size), uintptr(unsafe.Pointer(&ncm)), 0)
	}
	if r != 0 {
		if f, _, _ := procCreateFontIndirectW.Call(uintptr(unsafe.Pointer(&ncm.MessageFont))); f != 0 {
			return f, true
		}
	}
	f, _, _ := procGetStockObject.Call(defaultGUIFont)
	return f, false
}

// dpiOf is the window's DPI: its monitor's for a window that knows its DPI, else 96 (the system
// scales the window).
func dpiOf(hwnd uintptr) int {
	if procGetDpiForWindow.Find() != nil {
		return 96
	}
	if d, _, _ := procGetDpiForWindow.Call(hwnd); d != 0 {
		return int(d)
	}
	return 96
}

func child(parent uintptr, exStyle uintptr, class, t string, style uintptr, id uintptr) uintptr {
	c, _ := windows.UTF16PtrFromString(class)
	tt, _ := windows.UTF16PtrFromString(t)
	h, _, _ := procCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(tt)), style,
		0, 0, 0, 0, parent, id, instance, 0)
	return h
}

func move(hwnd uintptr, b box) {
	procSetWindowPos.Call(hwnd, 0, uintptr(b.X), uintptr(b.Y), uintptr(b.W), uintptr(b.H), swpNoZOrder|swpNoActivate)
}

func send(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

func text(hwnd uintptr) string {
	var buf [16]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

func setText(hwnd uintptr, t string) {
	p, _ := windows.UTF16PtrFromString(t)
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(p)))
}
