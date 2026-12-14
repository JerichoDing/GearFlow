package main

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// GUI thread metadata covers traditional Win32 edit controls; UI Automation
// covers browser/Electron and other controls exposing the Value pattern. We
// query only focus, role and write capability, never text or clipboard values.
func platformFocusedEditable(target nativeTarget) bool {
	current, _, _ := winForeground.Call()
	if target.Handle == 0 || target.Handle != current || target.PID <= 0 {
		return false
	}
	var pid uint32
	thread, _, _ := winWindowPID.Call(current, uintptr(unsafe.Pointer(&pid)))
	if int(pid) != target.PID {
		return false
	}
	editable := winNativeEditFocused(thread)
	if !editable {
		editable = winUIAEditFocused(target)
	}
	// Do not dispatch into a window that became foreground during inspection.
	current, _, _ = winForeground.Call()
	return editable && current == target.Handle
}

func winNativeEditFocused(thread uintptr) bool {
	type rect struct{ left, top, right, bottom int32 }
	type guiThreadInfo struct {
		size, flags                               uint32
		active, focus, capture, menu, move, caret uintptr
		caretRect                                 rect
	}
	info := guiThreadInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user32.NewProc("GetGUIThreadInfo").Call(thread, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.focus == 0 || info.caret != info.focus {
		return false
	}
	enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(info.focus)
	if enabled == 0 {
		return false
	}
	var name [128]uint16
	n, _, _ := user32.NewProc("GetClassNameW").Call(info.focus, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if n == 0 {
		return false
	}
	class := strings.ToLower(syscall.UTF16ToString(name[:]))
	if class != "edit" && !strings.HasPrefix(class, "richedit") {
		return false
	}
	// ES_READONLY is shared by Edit and RichEdit; a visible selection/caret
	// alone does not prove the control can accept pasted text.
	style, _, _ := user32.NewProc("GetWindowLongPtrW").Call(info.focus, ^uintptr(15)) // GWL_STYLE = -16
	return style&0x800 == 0
}

type winGUID struct {
	data1        uint32
	data2, data3 uint16
	data4        [8]byte
}

// VARIANT is 24 bytes on the supported Windows/amd64 and arm64 targets. Its
// payload begins at byte 8; the extra union member holds record metadata.
type winVariant struct {
	vt, reserved1, reserved2, reserved3 uint16
	value, extra                        uintptr
}

type winCOMObject struct {
	vtable *uintptr
}

// The arguments include native output buffers. Keep them valid through the
// indirect call even when the goroutine stack grows while building values.
//
//go:uintptrescapes
func winCOMCall(object *winCOMObject, slot int, args ...uintptr) uintptr {
	fn := *(*uintptr)(unsafe.Add(unsafe.Pointer(object.vtable), uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	values := make([]uintptr, 1, len(args)+1)
	values[0] = uintptr(unsafe.Pointer(object))
	values = append(values, args...)
	result, _, _ := syscall.SyscallN(fn, values...)
	return result
}

func winUIAEditFocused(target nativeTarget) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2) // Apartment threaded.
	if int32(hr) >= 0 {
		defer ole.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE: existing apartment is usable.
		return false
	}
	clsid := winGUID{0xff48dba4, 0x60ef, 0x4201, [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iid := winGUID{0x30cbe57d, 0xd9d0, 0x452a, [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	var automation *winCOMObject
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&automation)))
	if int32(hr) < 0 || automation == nil {
		return false
	}
	defer winCOMCall(automation, 2)
	var element *winCOMObject
	if int32(winCOMCall(automation, 8, uintptr(unsafe.Pointer(&element)))) < 0 || element == nil {
		return false
	}
	defer winCOMCall(element, 2)
	// GetCurrentPropertyValueEx(ignoreDefault=true) preserves "unsupported";
	// otherwise an absent IsReadOnly could look like a writable false value.
	property := func(id int32, kind uint16) (int32, bool) {
		var value winVariant
		hr := winCOMCall(element, 11, uintptr(id), 1, uintptr(unsafe.Pointer(&value)))
		defer syscall.NewLazyDLL("oleaut32.dll").NewProc("VariantClear").Call(uintptr(unsafe.Pointer(&value)))
		return int32(value.value), int32(hr) >= 0 && value.vt == kind
	}
	pid, known := property(30002, 3) // UIA_ProcessIdPropertyId, VT_I4.
	if !known || int(pid) != target.PID {
		return false
	}
	control, known := property(30003, 3)
	if !known || (control != 50004 && control != 50003 && control != 50030) {
		return false
	} // Edit, ComboBox, Document.
	focused, known := property(30008, 11)
	if !known || focused == 0 {
		return false
	}
	enabled, known := property(30010, 11)
	if !known || enabled == 0 {
		return false
	}
	valuePattern, known := property(30043, 11)
	if !known || valuePattern == 0 {
		return false
	}
	readOnly, known := property(30046, 11)
	return known && readOnly == 0
}
