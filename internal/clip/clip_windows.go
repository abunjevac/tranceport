//go:build windows

package clip

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

const (
	cfHDrop      = 15
	gmemMoveable = 0x0002
	gmemZeroInit = 0x0040
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pEmptyClipboard   = user32.NewProc("EmptyClipboard")
	pGetClipboardData = user32.NewProc("GetClipboardData")
	pSetClipboardData = user32.NewProc("SetClipboardData")
	pIsFormatAvail    = user32.NewProc("IsClipboardFormatAvailable")
	pGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	pGlobalLock       = kernel32.NewProc("GlobalLock")
	pGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	pGlobalFree       = kernel32.NewProc("GlobalFree")
	pDragQueryFileW   = shell32.NewProc("DragQueryFileW")
)

type windows struct{}

func newPlatform() Adapter { return windows{} }

func (windows) Caps() Caps {
	return Caps{Platform: "windows", ReadFiles: true, WriteFiles: true, Note: "Explorer file clipboard (CF_HDROP)."}
}

func openClipboard() error {
	for i := 0; i < 10; i++ {
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			return nil
		}

		time.Sleep(20 * time.Millisecond)
	}

	return errors.New("clipboard is busy")
}

func (windows) ReadFiles() ([]string, error) {
	if err := openClipboard(); err != nil {
		return nil, err
	}
	defer pCloseClipboard.Call()

	if r, _, _ := pIsFormatAvail.Call(cfHDrop); r == 0 {
		return nil, errors.New("no files on the clipboard")
	}

	h, _, _ := pGetClipboardData.Call(cfHDrop)

	if h == 0 {
		return nil, errors.New("no files on the clipboard")
	}

	count, _, _ := pDragQueryFileW.Call(h, 0xFFFFFFFF, 0, 0)

	var out []string

	for i := uintptr(0); i < count; i++ {
		n, _, _ := pDragQueryFileW.Call(h, i, 0, 0)
		buf := make([]uint16, n+1)

		pDragQueryFileW.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), n+1)
		out = append(out, syscall.UTF16ToString(buf))
	}

	return out, nil
}

func (windows) WriteFiles(paths []string) error {
	var wide []uint16

	for _, p := range paths {
		u, err := syscall.UTF16FromString(p)
		if err != nil {
			return err
		}

		wide = append(wide, u...)
	}

	wide = append(wide, 0) // double-NUL terminator

	const header = 20 // sizeof(DROPFILES)

	size := header + len(wide)*2

	h, _, _ := pGlobalAlloc.Call(gmemMoveable|gmemZeroInit, uintptr(size))

	if h == 0 {
		return errors.New("write-files: out of memory")
	}

	ptr, _, _ := pGlobalLock.Call(h)

	if ptr == 0 {
		pGlobalFree.Call(h)

		return errors.New("write-files: cannot lock memory")
	}

	base := *(*unsafe.Pointer)(unsafe.Pointer(&ptr)) // GlobalLock result is OS memory, not Go heap
	buf := unsafe.Slice((*byte)(base), size)
	buf[0] = header // pFiles offset
	buf[16] = 1     // fWide

	copy(buf[header:], unsafe.Slice((*byte)(unsafe.Pointer(&wide[0])), len(wide)*2))
	pGlobalUnlock.Call(h)

	if err := openClipboard(); err != nil {
		pGlobalFree.Call(h)

		return err
	}
	defer pCloseClipboard.Call()

	pEmptyClipboard.Call()

	if r, _, _ := pSetClipboardData.Call(cfHDrop, h); r == 0 {
		pGlobalFree.Call(h)

		return fmt.Errorf("write-files: SetClipboardData failed")
	}

	return nil
}
