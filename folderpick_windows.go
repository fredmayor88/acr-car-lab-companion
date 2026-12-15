//go:build windows

package main

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32   = windows.NewLazySystemDLL("ole32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procCoCreateInstance             = ole32.NewProc("CoCreateInstance")
	procSHCreateItemFromParsingName  = shell32.NewProc("SHCreateItemFromParsingName")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
)

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem       = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	clsctxInprocServer = 0x1
	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	sigdnFileSysPath   = 0x80058000
	hrCancelled        = 0x800704C7  // HRESULT_FROM_WIN32(ERROR_CANCELLED): the picker was closed without a folder
	sFalse             = 1           // S_FALSE: COM was already started on this thread
	perMonitorAwareV2  = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, (HANDLE)-4

	// Places of the methods in the interfaces' method tables.
	unknownRelease     = 2  // IUnknown::Release
	dialogShow         = 3  // IModalWindow::Show
	dialogSetOptions   = 9  // IFileDialog::SetOptions
	dialogGetOptions   = 10 // IFileDialog::GetOptions
	dialogSetFolder    = 12 // IFileDialog::SetFolder
	dialogSetTitle     = 17 // IFileDialog::SetTitle
	dialogGetResult    = 20 // IFileDialog::GetResult
	itemGetDisplayName = 5  // IShellItem::GetDisplayName
)

// folderPicker shows the Windows folder picker, one at a time. Its methods are safe to call from
// any goroutine.
type folderPicker struct {
	show func(title, start string) (dir string, ok bool, err error) // pickFolder; tests replace it

	mu   sync.Mutex
	open bool
}

// pick shows the picker with title, starting in the folder start, unless one is open already: then
// it does nothing. When the picker closes, done is called on the picker's own goroutine: with the
// folder and ok true after OK, with ok false after Cancel, with err set if the picker could not
// be shown. A new pick can start once done is called.
func (p *folderPicker) pick(title, start string, done func(dir string, ok bool, err error)) {
	p.mu.Lock()
	if p.open {
		p.mu.Unlock()
		return
	}
	p.open = true
	p.mu.Unlock()
	go func() {
		dir, ok, err := p.show(title, start)
		p.mu.Lock()
		p.open = false
		p.mu.Unlock()
		done(dir, ok, err)
	}()
}

// pickFolder shows the Windows folder picker (IFileOpenDialog with FOS_PICKFOLDERS) and waits
// for it to close. It returns the chosen folder and ok true after OK, ok false after Cancel.
func pickFolder(title, start string) (dir string, ok bool, err error) {
	// COM and the picker's window belong to the thread that starts them. The thread is not
	// unlocked: it ends with this goroutine, and its DPI setting with it.
	runtime.LockOSThread()
	if procSetThreadDpiAwarenessContext.Find() == nil {
		procSetThreadDpiAwarenessContext.Call(perMonitorAwareV2) // on failure the system scales the picker
	}
	err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(sFalse) {
		return "", false, fmt.Errorf("start COM: %w", err) // not started: nothing to undo
	}
	defer windows.CoUninitialize() // also after S_FALSE: each successful start needs its end

	var dlg unsafe.Pointer
	r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if failed(r) {
		return "", false, fmt.Errorf("make the folder picker: %w", hresult(r))
	}
	defer comCall(dlg, unknownRelease)

	var options uint32
	if r := comCall(dlg, dialogGetOptions, uintptr(unsafe.Pointer(&options))); failed(r) {
		return "", false, fmt.Errorf("read the picker's options: %w", hresult(r))
	}
	if r := comCall(dlg, dialogSetOptions, uintptr(options|fosPickFolders|fosForceFileSystem)); failed(r) {
		return "", false, fmt.Errorf("set the picker's options: %w", hresult(r))
	}
	t, _ := windows.UTF16PtrFromString(title)
	comCall(dlg, dialogSetTitle, uintptr(unsafe.Pointer(t))) // on failure the picker has its own title
	// A start folder that is gone, or cannot be read, leaves the picker in its own start folder.
	if s, err := windows.UTF16PtrFromString(start); err == nil && start != "" {
		var item unsafe.Pointer
		r, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(s)), 0,
			uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&item)))
		if !failed(r) && item != nil {
			comCall(dlg, dialogSetFolder, uintptr(item)) // the picker keeps its own reference
			comCall(item, unknownRelease)
		}
	}

	r = comCall(dlg, dialogShow, 0)
	if uint32(r) == hrCancelled {
		return "", false, nil
	}
	if failed(r) {
		return "", false, fmt.Errorf("show the folder picker: %w", hresult(r))
	}
	var item unsafe.Pointer
	if r := comCall(dlg, dialogGetResult, uintptr(unsafe.Pointer(&item))); failed(r) {
		return "", false, fmt.Errorf("read the chosen folder: %w", hresult(r))
	}
	defer comCall(item, unknownRelease)
	var name *uint16
	if r := comCall(item, itemGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); failed(r) {
		return "", false, fmt.Errorf("read the chosen folder's path: %w", hresult(r))
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), true, nil
}

// comCall calls the method at place i of the COM object obj, with args after obj itself, and
// returns its HRESULT. As with LazyProc.Call, a pointer passed as a uintptr stays valid for the
// call.
//
//go:uintptrescapes
func comCall(obj unsafe.Pointer, i int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(obj)
	method := *(*uintptr)(unsafe.Add(table, uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(method, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

// failed reports whether the HRESULT r is a failure.
func failed(r uintptr) bool { return int32(uint32(r)) < 0 }

// hresult is the failure r as an error, with the Windows text for it.
func hresult(r uintptr) error { return winReason(windows.Errno(uint32(r))) }
