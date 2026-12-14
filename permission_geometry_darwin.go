package main

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var permissionGeometry struct {
	once    sync.Once
	ready   bool
	windows func(uint32, uint32) uintptr
	release func(uintptr)
}

func loadPermissionGeometry() bool {
	permissionGeometry.once.Do(func() {
		libs := make([]uintptr, 3)
		for i, path := range []string{
			"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics",
			"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation",
			"/System/Library/Frameworks/AppKit.framework/AppKit",
		} {
			handle, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err != nil {
				return
			}
			libs[i] = handle
		}
		for _, binding := range []struct {
			fn   any
			lib  int
			name string
		}{
			{&permissionGeometry.windows, 0, "CGWindowListCopyWindowInfo"},
			{&permissionGeometry.release, 1, "CFRelease"},
		} {
			symbol, err := purego.Dlsym(libs[binding.lib], binding.name)
			if err != nil {
				return
			}
			purego.RegisterFunc(binding.fn, symbol)
		}
		permissionGeometry.ready = true
	})
	return permissionGeometry.ready
}

// Only public window metadata is read. This does not capture screen contents,
// read other apps' accessibility trees, or prompt for another permission.
func platformPermissionWindow() (mygo.Rectangle, bool) {
	if !loadPermissionGeometry() {
		return mygo.Rectangle{}, false
	}
	// An Objective-C autorelease pool must drain on its creating thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	stringValue := func(value string) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), value+"\x00")
	}
	apps := objc.ID(objc.GetClass("NSRunningApplication")).Send(objc.RegisterName("runningApplicationsWithBundleIdentifier:"), stringValue("com.apple.systempreferences"))
	pids := make(map[objc.ID]bool)
	for i, n := uintptr(0), uintptr(apps.Send(objc.RegisterName("count"))); i < n; i++ {
		app := apps.Send(objc.RegisterName("objectAtIndex:"), i)
		pids[app.Send(objc.RegisterName("processIdentifier"))] = true
	}
	if len(pids) == 0 {
		return mygo.Rectangle{}, false
	}
	// On-screen windows arrive front-to-back. Ignore floating chrome and pick
	// the frontmost ordinary System Settings window, independent of language.
	list := permissionGeometry.windows(1, 0) // kCGWindowListOptionOnScreenOnly
	if list == 0 {
		return mygo.Rectangle{}, false
	}
	defer permissionGeometry.release(list)
	array := objc.ID(list)
	ownerKey, layerKey, boundsKey := stringValue("kCGWindowOwnerPID"), stringValue("kCGWindowLayer"), stringValue("kCGWindowBounds")
	xKey, yKey, widthKey, heightKey := stringValue("X"), stringValue("Y"), stringValue("Width"), stringValue("Height")
	lookup := objc.RegisterName("objectForKey:")
	integer := objc.RegisterName("integerValue")
	for i, n := uintptr(0), uintptr(array.Send(objc.RegisterName("count"))); i < n; i++ {
		window := array.Send(objc.RegisterName("objectAtIndex:"), i)
		if !pids[window.Send(lookup, ownerKey).Send(integer)] || window.Send(lookup, layerKey).Send(integer) != 0 {
			continue
		}
		bounds := window.Send(lookup, boundsKey)
		r := mygo.Rectangle{
			X:      int(bounds.Send(lookup, xKey).Send(integer)),
			Y:      int(bounds.Send(lookup, yKey).Send(integer)),
			Width:  int(bounds.Send(lookup, widthKey).Send(integer)),
			Height: int(bounds.Send(lookup, heightKey).Send(integer)),
		}
		if r.Width > 100 && r.Height > 100 {
			return r, true
		}
	}
	return mygo.Rectangle{}, false
}
