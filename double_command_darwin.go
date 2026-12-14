package main

import (
	"mygo-demo/locales"

	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

var commandTap struct {
	once         sync.Once
	err          error
	allowed      func() bool
	trusted      func() bool
	create       func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	enable       func(uintptr, bool)
	enabled      func(uintptr) bool
	flags        func(uintptr) uint64
	sourceCreate func(uintptr, uintptr, int64) uintptr
	mainLoop     func() uintptr
	addSource    func(uintptr, uintptr, uintptr)
	removeSource func(uintptr, uintptr, uintptr)
	invalidate   func(uintptr)
	release      func(uintptr)
	mode         uintptr
	callback     uintptr
	tap          uintptr
	source       uintptr
	detector     commandPair
	onCommand    func()
}

func loadCommandTap() error {
	commandTap.once.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			commandTap.err = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			commandTap.err = err
			return
		}
		ax, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			commandTap.err = err
			return
		}
		for _, b := range []struct {
			fn   any
			lib  uintptr
			name string
		}{
			{&commandTap.allowed, cg, "CGPreflightListenEventAccess"},
			{&commandTap.trusted, ax, "AXIsProcessTrusted"},
			{&commandTap.create, cg, "CGEventTapCreate"}, {&commandTap.enable, cg, "CGEventTapEnable"}, {&commandTap.enabled, cg, "CGEventTapIsEnabled"}, {&commandTap.flags, cg, "CGEventGetFlags"},
			{&commandTap.sourceCreate, cf, "CFMachPortCreateRunLoopSource"}, {&commandTap.mainLoop, cf, "CFRunLoopGetMain"}, {&commandTap.addSource, cf, "CFRunLoopAddSource"}, {&commandTap.removeSource, cf, "CFRunLoopRemoveSource"}, {&commandTap.invalidate, cf, "CFMachPortInvalidate"}, {&commandTap.release, cf, "CFRelease"},
		} {
			sym, err := purego.Dlsym(b.lib, b.name)
			if err != nil {
				commandTap.err = fmt.Errorf("%s: %w", b.name, err)
				return
			}
			purego.RegisterFunc(b.fn, sym)
		}
		mode, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
		if err != nil {
			commandTap.err = err
			return
		}
		commandTap.mode = *(*uintptr)(unsafe.Pointer(mode))
		commandTap.callback = purego.NewCallback(func(proxy uintptr, typ uint32, event, user uintptr) uintptr {
			return handleCommandTapEvent(typ, event, time.Now())
		})
	})
	return commandTap.err
}

func handleCommandTapEvent(typ uint32, event uintptr, now time.Time) uintptr {
	if typ == 0xfffffffe || typ == 0xffffffff {
		commandTap.detector = commandPair{}
		if commandTap.tap != 0 {
			commandTap.enable(commandTap.tap, true)
		}
		return event
	}
	if typ != 12 {
		commandTap.detector.cancel()
		return event
	}
	flags := commandTap.flags(event)
	if commandTap.detector.update(flags&(1<<20) != 0, flags&((1<<17)|(1<<18)|(1<<19)|(1<<23)) != 0, now) && commandTap.onCommand != nil {
		commandTap.onCommand()
	}
	return event
}

// Main-thread status checks never request a system permission. A live native
// tap is authoritative; macOS can also allow it through Accessibility without
// the separate Input Monitoring preflight reporting access.
func commandPermissionGranted() bool {
	return loadCommandTap() == nil && (doubleCommandHealthy() || commandTap.trusted() || commandTap.allowed())
}
func doubleCommandHealthy() bool {
	return commandTap.tap != 0 && commandTap.enabled(commandTap.tap)
}
func watchDoubleCommand(onCommand func()) (func(), error) {
	if err := loadCommandTap(); err != nil {
		return nil, err
	}
	if commandTap.tap != 0 {
		return nil, messageError(locales.CommandAlreadyRunning)
	}
	// Only occurrence of other input is examined, never key codes or text.
	// Ask the session tap itself rather than treating the Input Monitoring
	// preflight as the only valid authorization path. Appending observes the
	// final modifier state after keyboard remappers, as Tinycast does.
	mask := uint64((1 << 12) | (1 << 10) | (1 << 1) | (1 << 3) | (1 << 25))
	commandTap.tap = commandTap.create(1, 1, 1, mask, commandTap.callback, 0)
	if commandTap.tap == 0 {
		return nil, messageError(locales.CommandUnavailable)
	}
	commandTap.source = commandTap.sourceCreate(0, commandTap.tap, 0)
	if commandTap.source == 0 {
		commandTap.release(commandTap.tap)
		commandTap.tap = 0
		return nil, messageError(locales.CommandSourceError)
	}
	commandTap.detector = commandPair{}
	commandTap.onCommand = onCommand
	commandTap.addSource(commandTap.mainLoop(), commandTap.source, commandTap.mode)
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		commandTap.onCommand = nil
		commandTap.enable(commandTap.tap, false)
		commandTap.removeSource(commandTap.mainLoop(), commandTap.source, commandTap.mode)
		commandTap.invalidate(commandTap.tap)
		commandTap.release(commandTap.source)
		commandTap.release(commandTap.tap)
		commandTap.tap = 0
		commandTap.source = 0
		commandTap.detector = commandPair{}
	}
	commandTap.enable(commandTap.tap, true)
	if !doubleCommandHealthy() {
		stop()
		return nil, messageError(locales.CommandInactive)
	}
	return stop, nil
}
