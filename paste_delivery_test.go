package main

import (
	"errors"
	"os"
	"slices"
	"testing"
)

func TestPasteDeliveryRestoresCapturedInputAfterDrawerTakesFocus(t *testing.T) {
	target := nativeTarget{PID: 123, Handle: 42, Editable: true}
	front := nativeTarget{PID: os.Getpid()}
	focused := false
	var actions []string
	driver := pasteDelivery{
		front: func() nativeTarget { return front },
		activate: func(got nativeTarget) bool {
			if got.PID != target.PID || got.Handle != target.Handle {
				t.Fatal("activation changed target")
			}
			actions = append(actions, "activate")
			front = target
			return true
		},
		restore:  func(nativeTarget) bool { actions = append(actions, "restore"); focused = true; return true },
		editable: func(nativeTarget) bool { return front.PID == target.PID && focused },
		send:     func(nativeTarget) error { actions = append(actions, "paste"); return nil },
	}
	if err := deliverPaste(target, driver); err != nil {
		t.Fatalf("drawer focus prevented paste into captured input: %v", err)
	}
	if !slices.Equal(actions, []string{"activate", "restore", "paste"}) {
		t.Fatalf("paste order = %v", actions)
	}
}

func TestPasteDeliveryDoesNotStealFocusFromUnrelatedApp(t *testing.T) {
	target := nativeTarget{PID: 123, Editable: true}
	driver := pasteDelivery{
		front:    func() nativeTarget { return nativeTarget{PID: 456} },
		activate: func(nativeTarget) bool { t.Fatal("stole focus from newly chosen app"); return true },
		restore:  func(nativeTarget) bool { t.Fatal("restored a stale field"); return true },
		editable: func(nativeTarget) bool { return true },
		send:     func(nativeTarget) error { t.Fatal("pasted after user changed application"); return nil },
	}
	if err := deliverPaste(target, driver); !errors.Is(err, errNoEditableTarget) {
		t.Fatalf("stale target accepted: %v", err)
	}
}

func TestPasteDeliveryRejectsLostOrReadOnlyFocus(t *testing.T) {
	for _, failed := range []string{"activate", "restore", "editable", "changed before send"} {
		t.Run(failed, func(t *testing.T) {
			target := nativeTarget{PID: 123, Editable: true}
			checks := 0
			driver := pasteDelivery{
				front: func() nativeTarget {
					checks++
					if failed == "changed before send" && checks > 1 {
						return nativeTarget{PID: 456}
					}
					return target
				},
				activate: func(nativeTarget) bool { return failed != "activate" },
				restore:  func(nativeTarget) bool { return failed != "restore" },
				editable: func(nativeTarget) bool { return failed != "editable" },
				send:     func(nativeTarget) error { t.Fatal("sent paste after target validation failed"); return nil },
			}
			if err := deliverPaste(target, driver); !errors.Is(err, errNoEditableTarget) {
				t.Fatalf("unsafe target accepted: %v", err)
			}
		})
	}
}

func TestPasteTargetLeaseReleasesExactlyOnceAcrossCopies(t *testing.T) {
	releases := 0
	target := nativeTarget{PID: 123, Editable: true, focus: &nativePasteFocus{handle: 42, dispose: func() { releases++ }}}
	queued := target
	releasePasteTarget(target)
	releasePasteTarget(queued)
	if releases != 1 || !queued.focus.released.Load() {
		t.Fatalf("released %d times", releases)
	}
	if err := deliverPaste(queued, pasteDelivery{}); !errors.Is(err, errNoEditableTarget) {
		t.Fatal("released target reached native focus calls")
	}
}
