package main

import "os"

// The drawer must return keyboard focus before posting an ordinary paste.
// Keep the sequencing shared so macOS and Windows enforce the same target.
type pasteDelivery struct {
	front    func() nativeTarget
	activate func(nativeTarget) bool
	restore  func(nativeTarget) bool
	editable func(nativeTarget) bool
	send     func(nativeTarget) error
}

func deliverPaste(target nativeTarget, driver pasteDelivery) error {
	if !target.Editable || target.PID <= 0 || target.PID == os.Getpid() || (target.focus != nil && target.focus.released.Load()) {
		return errNoEditableTarget
	}
	current := driver.front()
	if current.PID != target.PID && current.PID != os.Getpid() {
		return errNoEditableTarget
	}
	if !driver.activate(target) || !driver.restore(target) || !driver.editable(target) || driver.front().PID != target.PID {
		return errNoEditableTarget
	}
	return driver.send(target)
}
