package main

import (
	"os"
	"testing"
)

func TestPasteCaptureDoesNotQueryOurOwnAccessibilityProvider(t *testing.T) {
	for _, pid := range []int{os.Getpid(), 0, -1} {
		original := nativeTarget{PID: pid, Name: "GearSys", Handle: 42, Editable: true}
		target := capturePasteTarget(original, func(nativeTarget) nativeTarget {
			t.Fatal("capture queried an unsafe accessibility provider")
			return nativeTarget{}
		})
		if target.Editable || target.PID != original.PID || target.Handle != original.Handle || target.Name != original.Name {
			t.Fatalf("capture must preserve target identity and fall back to copy-only: %+v", target)
		}
	}
}

func TestDirectPasteRejectsMissingCapturedFocusAndWrongApplication(t *testing.T) {
	for name, target := range map[string]nativeTarget{
		"no target":             {},
		"not captured as input": {PID: 123, Handle: 1},
		"application itself":    {PID: os.Getpid(), Handle: 1, Editable: true},
		"invalid process":       {PID: -1, Handle: 1, Editable: true},
		"stale application":     {PID: 1 << 30, Handle: 1, Editable: true},
	} {
		t.Run(name, func(t *testing.T) {
			if platformEditableTarget(target) {
				t.Fatal("unsafe target was accepted for direct paste")
			}
		})
	}
}
