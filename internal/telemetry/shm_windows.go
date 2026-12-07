package telemetry

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procOpenFileMappingW = kernel32.NewProc("OpenFileMappingW")
)

// view is a read-only view of the first bytes of a named mapping that another program made.
type view struct {
	handle windows.Handle
	at     uintptr
	data   []byte // the first size bytes of the mapping
}

// openView opens the mapping called name for reading and maps its first size bytes. It never
// creates the mapping: if it does not exist, openView fails.
func openView(name string, size int) (*view, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, _, err := procOpenFileMappingW.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(p)))
	if h == 0 {
		return nil, fmt.Errorf("open %s: %w", name, winReason(err))
	}
	at, err := windows.MapViewOfFile(windows.Handle(h), windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		windows.CloseHandle(windows.Handle(h))
		return nil, fmt.Errorf("map %s: %w", name, err)
	}
	data := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&at))), size)
	return &view{handle: windows.Handle(h), at: at, data: data}, nil
}

// close unmaps the view and closes the mapping.
func (v *view) close() {
	windows.UnmapViewOfFile(v.at)
	windows.CloseHandle(v.handle)
}

// winReason replaces the error of a failed Windows call when Windows set none (Errno 0,
// "The operation completed successfully").
func winReason(err error) error {
	if err == windows.Errno(0) {
		return errors.New("unknown error")
	}
	return err
}
