package main

import (
	"encoding/binary"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var winForeground = user32.NewProc("GetForegroundWindow")
var winWindowPID = user32.NewProc("GetWindowThreadProcessId")
var winSendInput = user32.NewProc("SendInput")

func platformRequestPastePermission() {}
func platformCanPaste() bool          { return true }
func platformFrontApp() nativeTarget {
	hwnd, _, _ := winForeground.Call()
	var pid uint32
	winWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	name := "应用"
	appPath := ""
	process, _, _ := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(pid))
	if process != 0 {
		defer kernel32.NewProc("CloseHandle").Call(process)
		buf := make([]uint16, 1024)
		size := uint32(len(buf))
		ok, _, _ := kernel32.NewProc("QueryFullProcessImageNameW").Call(process, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if ok != 0 {
			appPath = syscall.UTF16ToString(buf[:size])
			name = strings.TrimSuffix(filepath.Base(appPath), ".exe")
		}
	}
	return nativeTarget{PID: int(pid), Handle: hwnd, Name: name, AppPath: appPath}
}
func platformPaste(target nativeTarget) error {
	return deliverPaste(target, pasteDelivery{
		front: platformFrontApp, activate: windowsActivatePasteTarget,
		restore: windowsRestorePasteFocus, editable: windowsCapturedFocusIsCurrent, send: windowsSendPaste,
	})
}

func platformCaptureFocus(target nativeTarget) nativeTarget {
	if !platformFocusedEditable(target) {
		return target
	}
	focus := windowsFocusedWindow(target)
	if focus != 0 {
		target.Editable = true
		target.focus = &nativePasteFocus{handle: focus}
	}
	return target
}

func windowsFocusedWindow(target nativeTarget) uintptr {
	var pid uint32
	thread, _, _ := winWindowPID.Call(target.Handle, uintptr(unsafe.Pointer(&pid)))
	if target.Handle == 0 || int(pid) != target.PID {
		return 0
	}
	type rect struct{ left, top, right, bottom int32 }
	type guiThreadInfo struct {
		size, flags                               uint32
		active, focus, capture, menu, move, caret uintptr
		caretRect                                 rect
	}
	info := guiThreadInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user32.NewProc("GetGUIThreadInfo").Call(thread, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.active != target.Handle {
		return 0
	}
	return info.focus
}

func windowsActivatePasteTarget(target nativeTarget) bool {
	var pid uint32
	winWindowPID.Call(target.Handle, uintptr(unsafe.Pointer(&pid)))
	if target.Handle == 0 || int(pid) != target.PID {
		return false
	}
	user32.NewProc("SetForegroundWindow").Call(target.Handle)
	for i := 0; i < 15; i++ {
		current := platformFrontApp()
		if current.PID == target.PID && current.Handle == target.Handle {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func windowsRestorePasteFocus(target nativeTarget) bool {
	if target.focus == nil || target.focus.released.Load() {
		return false
	}
	current := platformFrontApp()
	if current.PID != target.PID || current.Handle != target.Handle {
		return false
	}
	if windowsCapturedFocusIsCurrent(target) {
		return true
	}
	var pid uint32
	thread, _, _ := winWindowPID.Call(target.focus.handle, uintptr(unsafe.Pointer(&pid)))
	if int(pid) != target.PID {
		return false
	}
	currentThread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	if currentThread != thread {
		ok, _, _ := user32.NewProc("AttachThreadInput").Call(currentThread, thread, 1)
		if ok == 0 {
			return false
		}
		defer user32.NewProc("AttachThreadInput").Call(currentThread, thread, 0)
	}
	user32.NewProc("SetFocus").Call(target.focus.handle)
	return windowsCapturedFocusIsCurrent(target)
}

func windowsCapturedFocusIsCurrent(target nativeTarget) bool {
	return target.focus != nil && !target.focus.released.Load() &&
		windowsFocusedWindow(target) == target.focus.handle && platformFocusedEditable(target)
}

func windowsSendPaste(target nativeTarget) error {
	// INPUT's union is 32 bytes on 64-bit Windows. Only KEYBDINPUT fields
	// are populated; the operating system handles dispatch to the active app.
	type input struct {
		kind uint32
		pad  uint32
		data [32]byte
	}
	inputs := make([]input, 4)
	for i, key := range []uint16{0x11, 0x56, 0x56, 0x11} {
		inputs[i].kind = 1
		binary.LittleEndian.PutUint16(inputs[i].data[:2], key)
		if i >= 2 {
			binary.LittleEndian.PutUint32(inputs[i].data[4:8], 2)
		}
	}
	n, _, err := winSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if n != uintptr(len(inputs)) {
		return err
	}
	return nil
}
