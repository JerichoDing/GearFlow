package main

import (
	"testing"
	"time"
)

func TestCommandTapBindingsWithoutPermissionPrompt(t *testing.T) {
	if err := loadCommandTap(); err != nil {
		t.Fatal(err)
	}
	if commandTap.callback == 0 || commandTap.mode == 0 {
		t.Fatal("missing native callback/run loop mode")
	}
	// Preflight is read-only: creating bindings never installs an event tap
	// or requests input monitoring from macOS.
	_ = commandPermissionGranted()
	if commandTap.tap != 0 || commandTap.source != 0 {
		t.Fatal("checking permission must not start listening")
	}
}

func TestCommandTapCallbackTriggersAndRecovers(t *testing.T) {
	if err := loadCommandTap(); err != nil {
		t.Fatal(err)
	}
	flags, enable, callback, tap := commandTap.flags, commandTap.enable, commandTap.onCommand, commandTap.tap
	t.Cleanup(func() {
		commandTap.flags, commandTap.enable, commandTap.onCommand, commandTap.tap = flags, enable, callback, tap
		commandTap.detector = commandPair{}
	})
	// Event pointers are fixtures here; only their modifier masks are read.
	commandTap.flags = func(event uintptr) uint64 { return uint64(event) }
	commandTap.detector = commandPair{}
	commandTap.tap = 42
	fired, reenabled := 0, 0
	commandTap.onCommand = func() { fired++ }
	commandTap.enable = func(tap uintptr, on bool) {
		if tap == 42 && on {
			reenabled++
		}
	}
	start := time.Unix(100, 0)
	send := func(typ uint32, event uintptr, ms int) {
		t.Helper()
		if got := handleCommandTapEvent(typ, event, start.Add(time.Duration(ms)*time.Millisecond)); got != event {
			t.Fatal("listen-only callback changed the original event")
		}
	}
	for _, gap := range []int{0, 500} {
		send(12, 1<<20, gap)
		send(12, 0, gap+50)
		if gap == 0 {
			// A disabled tap must not carry a half completed gesture forward.
			send(0xfffffffe, 0, 60)
		}
	}
	if fired != 0 || reenabled != 1 {
		t.Fatalf("timeout did not discard stale gesture and recover: fired=%d reenabled=%d", fired, reenabled)
	}
	send(12, 1<<20, 700)
	send(12, 0, 750)
	if fired != 1 {
		t.Fatalf("second complete tap did not trigger after recovery: fired=%d", fired)
	}
	send(12, 1<<20, 900)
	send(10, 0, 920) // Command+C or another command chord.
	send(12, 0, 950)
	send(12, 1<<20, 1050)
	send(12, 0, 1100)
	if fired != 1 {
		t.Fatal("ordinary command chord triggered the launcher")
	}
}

// Exercise registration itself: a usable event tap is authoritative even when
// the Input Monitoring preflight is false (for example, an Accessibility grant).
func TestCommandTapUsesSuccessfulNativeRegistration(t *testing.T) {
	if err := loadCommandTap(); err != nil {
		t.Fatal(err)
	}
	allowed, create, sourceCreate := commandTap.allowed, commandTap.create, commandTap.sourceCreate
	addSource, removeSource, mainLoop := commandTap.addSource, commandTap.removeSource, commandTap.mainLoop
	enable, enabled, invalidate, release := commandTap.enable, commandTap.enabled, commandTap.invalidate, commandTap.release
	t.Cleanup(func() {
		commandTap.allowed, commandTap.create, commandTap.sourceCreate = allowed, create, sourceCreate
		commandTap.addSource, commandTap.removeSource, commandTap.mainLoop = addSource, removeSource, mainLoop
		commandTap.enable, commandTap.enabled, commandTap.invalidate, commandTap.release = enable, enabled, invalidate, release
	})
	commandTap.allowed = func() bool { return false }
	created := 0
	commandTap.create = func(location, placement, options uint32, mask uint64, callback, data uintptr) uintptr {
		created++
		if location != 1 || options != 1 || mask&(1<<12) == 0 || callback == 0 {
			t.Fatal("must install the global listen-only session tap for modifier events")
		}
		return 42
	}
	commandTap.sourceCreate = func(_, tap uintptr, _ int64) uintptr { return 43 }
	commandTap.mainLoop = func() uintptr { return 44 }
	commandTap.addSource = func(_, _, _ uintptr) {}
	commandTap.removeSource = func(_, _, _ uintptr) {}
	commandTap.enable = func(_ uintptr, _ bool) {}
	commandTap.enabled = func(tap uintptr) bool { return tap == 42 }
	commandTap.invalidate = func(_ uintptr) {}
	commandTap.release = func(_ uintptr) {}
	stop, err := watchDoubleCommand(func() {})
	if err != nil {
		t.Fatalf("native registration should be tried instead of rejected by preflight: %v", err)
	}
	defer stop()
	if created != 1 || !doubleCommandHealthy() {
		t.Fatalf("usable native tap was not kept active: creates=%d, healthy=%v", created, doubleCommandHealthy())
	}
	stop()
	commandTap.enabled = func(uintptr) bool { return false }
	failedStop, err := watchDoubleCommand(func() {})
	if err == nil {
		failedStop()
		t.Fatal("a native tap that remains disabled must not be reported as installed")
	}
	if commandTap.tap != 0 || commandTap.source != 0 {
		t.Fatal("failed native registration retained a dead event source")
	}
}
