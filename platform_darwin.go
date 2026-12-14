package main

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var mac struct {
	once        sync.Once
	err         error
	postAllowed func() bool
	requestPost func() bool
	trusted     func() bool
	release     func(uintptr)
	createKey   func(uintptr, uint16, bool) uintptr
	setFlags    func(uintptr, uint64)
	postToPID   func(int32, uintptr)
	createApp   func(int32) uintptr
	copyAttr    func(uintptr, uintptr, *uintptr) int32
	setAttr     func(uintptr, uintptr, uintptr) int32
	equal       func(uintptr, uintptr) bool
	settable    func(uintptr, uintptr, *byte) int32
	axTimeout   func(uintptr, float32) int32
	stringNew   func(uintptr, string, uint32) uintptr
	getTypeID   func(uintptr) uintptr
	boolTypeID  func() uintptr
	boolValue   func(uintptr) bool
	attrs       map[string]uintptr
	trueValue   uintptr
}

// CF exports these as pointers to CFTypeRef constants. Keep dlsym's
// pointer result typed instead of round-tripping it through a Go integer.
func cfReference(handle uintptr, name string) (uintptr, error) {
	sym, err := purego.Dlsym(purego.RTLD_DEFAULT, "dlsym")
	if err != nil {
		return 0, err
	}
	var lookup func(uintptr, string) *uintptr
	purego.RegisterFunc(&lookup, sym)
	ref := lookup(handle, name)
	if ref == nil || *ref == 0 {
		return 0, fmt.Errorf("missing Core Foundation constant %s", name)
	}
	return *ref, nil
}

func loadMac() error {
	mac.once.Do(func() {
		paths := []string{"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", "/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", "/System/Library/Frameworks/AppKit.framework/AppKit"}
		libs := make([]uintptr, len(paths))
		for i, path := range paths {
			h, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err != nil {
				mac.err = err
				return
			}
			libs[i] = h
		}
		for _, binding := range []struct {
			fn   any
			lib  int
			name string
		}{
			{&mac.postAllowed, 0, "CGPreflightPostEventAccess"}, {&mac.requestPost, 0, "CGRequestPostEventAccess"}, {&mac.trusted, 2, "AXIsProcessTrusted"},
			{&mac.release, 1, "CFRelease"}, {&mac.equal, 1, "CFEqual"},
			{&mac.createKey, 0, "CGEventCreateKeyboardEvent"}, {&mac.setFlags, 0, "CGEventSetFlags"}, {&mac.postToPID, 0, "CGEventPostToPid"},
			{&mac.createApp, 2, "AXUIElementCreateApplication"}, {&mac.copyAttr, 2, "AXUIElementCopyAttributeValue"}, {&mac.settable, 2, "AXUIElementIsAttributeSettable"}, {&mac.axTimeout, 2, "AXUIElementSetMessagingTimeout"},
			{&mac.setAttr, 2, "AXUIElementSetAttributeValue"},
			{&mac.stringNew, 1, "CFStringCreateWithCString"}, {&mac.getTypeID, 1, "CFGetTypeID"}, {&mac.boolTypeID, 1, "CFBooleanGetTypeID"}, {&mac.boolValue, 1, "CFBooleanGetValue"},
		} {
			sym, err := purego.Dlsym(libs[binding.lib], binding.name)
			if err != nil {
				mac.err = fmt.Errorf("%s: %w", binding.name, err)
				return
			}
			purego.RegisterFunc(binding.fn, sym)
		}
		mac.attrs = make(map[string]uintptr)
		for _, name := range []string{"AXFocusedUIElement", "AXRole", "AXEnabled", "AXFocused", "AXValue", "AXSelectedText"} {
			mac.attrs[name] = mac.stringNew(0, name, 0x08000100)
		}
		value, err := cfReference(libs[1], "kCFBooleanTrue")
		if err != nil {
			mac.err = err
			return
		}
		mac.trueValue = value

	})
	return mac.err
}

func platformRequestPastePermission() {
	if loadMac() != nil {
		return
	}
	mac.requestPost()
	_ = mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility")
}
func platformCanPaste() bool { return loadMac() == nil && mac.trusted() }

func platformFrontApp() nativeTarget {
	if loadMac() != nil {
		return nativeTarget{}
	}
	// An Objective-C autorelease pool must drain on its creating thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	app := workspace.Send(objc.RegisterName("frontmostApplication"))
	if app == 0 {
		return nativeTarget{}
	}
	name := app.Send(objc.RegisterName("localizedName"))
	path := app.Send(objc.RegisterName("bundleURL")).Send(objc.RegisterName("path"))
	return nativeTarget{PID: int(app.Send(objc.RegisterName("processIdentifier"))), Name: macString(name), AppPath: macString(path)}
}
func macString(v objc.ID) string {
	if v == 0 {
		return ""
	}
	p := objc.Send[*byte](v, objc.RegisterName("UTF8String"))
	n := v.Send(objc.RegisterName("lengthOfBytesUsingEncoding:"), uintptr(4))
	if p == nil || n == 0 {
		return ""
	}
	return string(unsafe.Slice(p, int(n)))
}
func platformPaste(target nativeTarget) error {
	if !platformCanPaste() {
		return errors.New("accessibility permission is required")
	}
	return deliverPaste(target, pasteDelivery{
		front: platformFrontApp, activate: macActivatePasteTarget,
		restore: macRestorePasteFocus, editable: macCapturedFocusIsCurrent, send: macSendPaste,
	})
}

func macActivatePasteTarget(target nativeTarget) bool {
	// An Objective-C autorelease pool must drain on its creating thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	app := objc.ID(objc.GetClass("NSRunningApplication")).Send(objc.RegisterName("runningApplicationWithProcessIdentifier:"), int32(target.PID))
	if app == 0 || app.Send(objc.RegisterName("isTerminated")) != 0 {
		return false
	}
	// Hiding a non-activating panel does not consistently return keyboard focus
	// to Electron/browser windows. Explicit activation restores their key window.
	if app.Send(objc.RegisterName("activateWithOptions:"), uintptr(2)) == 0 {
		return false
	}
	for i := 0; i < 15; i++ {
		if platformFrontApp().PID == target.PID {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func macRestorePasteFocus(target nativeTarget) bool {
	if target.focus == nil || target.focus.released.Load() || platformFrontApp().PID != target.PID {
		return false
	}
	if macCapturedFocusIsCurrent(target) {
		return true
	}
	if mac.setAttr(target.focus.handle, mac.attrs["AXFocused"], mac.trueValue) != 0 {
		return false
	}
	for i := 0; i < 10; i++ {
		if macCapturedFocusIsCurrent(target) {
			return true
		}
		if platformFrontApp().PID != target.PID {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func macCapturedFocusIsCurrent(target nativeTarget) bool {
	if target.focus == nil || target.focus.released.Load() {
		return false
	}
	focused := macFocusedEditableElement(target)
	if focused == 0 {
		return false
	}
	defer mac.release(focused)
	return mac.equal(focused, target.focus.handle)
}

func macSendPaste(target nativeTarget) error {
	down := mac.createKey(0, 9, true)
	if down == 0 {
		return errors.New("could not create paste event")
	}
	defer mac.release(down)
	up := mac.createKey(0, 9, false)
	if up == 0 {
		return errors.New("could not create paste event")
	}
	defer mac.release(up)
	for _, event := range []uintptr{down, up} {
		mac.setFlags(event, 1<<20)
		mac.postToPID(int32(target.PID), event)
	}
	return nil
}

func platformFocusedEditable(target nativeTarget) bool {
	focused := macFocusedEditableElement(target)
	if focused == 0 {
		return false
	}
	mac.release(focused)
	return true
}

func platformCaptureFocus(target nativeTarget) nativeTarget {
	focused := macFocusedEditableElement(target)
	target.Editable = focused != 0
	if focused != 0 {
		target.focus = &nativePasteFocus{handle: focused, dispose: func() { mac.release(focused) }}
	}
	return target
}

// Returns an owned reference only to the actual writable focused element.
// Keep that exact element through the drawer interaction, without reading text.
func macFocusedEditableElement(target nativeTarget) uintptr {
	if !platformCanPaste() || target.PID <= 0 || platformFrontApp().PID != target.PID {
		return 0
	}
	app := mac.createApp(int32(target.PID))
	if app == 0 {
		return 0
	}
	defer mac.release(app)
	// Unresponsive or inaccessible controls fail closed, without a permission
	// prompt or a long UI stall. No field value or selected text is read.
	if mac.axTimeout(app, .15) != 0 {
		return 0
	}
	var focused uintptr
	if mac.copyAttr(app, mac.attrs["AXFocusedUIElement"], &focused) != 0 || focused == 0 {
		return 0
	}
	keep := false
	defer func() {
		if !keep {
			mac.release(focused)
		}
	}()
	if mac.axTimeout(focused, .15) != 0 {
		return 0
	}
	var role uintptr
	if mac.copyAttr(focused, mac.attrs["AXRole"], &role) != 0 || role == 0 {
		return 0
	}
	defer mac.release(role)
	roleName := macString(objc.ID(role))
	if !macTextRole(roleName) || !macEnabledForPaste(focused) || !macBoolAttribute(focused, "AXFocused") {
		return 0
	}
	for _, name := range []string{"AXValue", "AXSelectedText"} {
		var writable byte
		if mac.settable(focused, mac.attrs[name], &writable) == 0 && writable != 0 {
			// Focus may change while querying another process.
			if platformFrontApp().PID == target.PID {
				keep = true
				return focused
			}
			return 0
		}
	}
	return 0
}

func macTextRole(role string) bool {
	switch role {
	case "AXTextField", "AXTextArea", "AXComboBox", "AXSearchField":
		return true
	}
	return false
}

func macEnabledForPaste(element uintptr) bool {
	enabled, code := macBoolAttributeResult(element, "AXEnabled")
	// NSTextView (including TextEdit) can omit AXEnabled entirely while still
	// publishing a focused, writable AXTextArea. Only that explicit unsupported
	// result is optional; disabled controls and failed queries remain rejected.
	return code == -25205 || (code == 0 && enabled) // kAXErrorAttributeUnsupported
}

func macBoolAttribute(element uintptr, name string) bool {
	value, code := macBoolAttributeResult(element, name)
	return code == 0 && value
}

func macBoolAttributeResult(element uintptr, name string) (bool, int32) {
	var value uintptr
	code := mac.copyAttr(element, mac.attrs[name], &value)
	if value != 0 {
		defer mac.release(value)
	}
	if code != 0 {
		return false, code
	}
	if value == 0 || mac.getTypeID(value) != mac.boolTypeID() {
		return false, -25200 // kAXErrorFailure: malformed provider response.
	}
	return mac.boolValue(value), 0
}
