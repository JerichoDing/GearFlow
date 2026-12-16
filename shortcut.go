package main

import (
	"errors"
	"github.com/egoist/mygo"
	"mygo-demo/locales"
	"os"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

const (
	searchAccelerator    = "Alt+Space"
	clipboardAccelerator = "CmdOrCtrl+Shift+V"
)

// A feature's saved binding, tray item and global handler share this definition.
type featureShortcut struct {
	id         string
	label      func() string
	binding    *string
	open       func(*application)
	onShortcut func(*application)
}

func (v *appSettings) featureShortcuts() []featureShortcut {
	return []featureShortcut{
		{"search", locales.TraySearch, &v.SearchShortcut, (*application).showSearch, (*application).toggleSearch},
		{"clipboard", locales.TrayClipboard, &v.ClipboardShortcut, (*application).toggleClipboard, nil},
		{"ai", locales.TrayAI, &v.AIShortcut, (*application).showAI, nil},
		{"settings", locales.TraySettings, &v.SettingsShortcut, (*application).showSettings, nil},
		{"update", locales.CheckForUpdates, &v.UpdateShortcut, (*application).checkForUpdates, nil},
		{"quit", locales.Quit, &v.QuitShortcut, func(*application) { mygo.App.Quit() }, nil},
	}
}

func searchShortcutLabel() string {
	return shortcutDisplay(searchAccelerator)
}

type nativeTarget struct {
	PID     int
	Handle  uintptr
	Name    string
	AppPath string
	// Editable records that a writable text control had focus before the
	// clipboard drawer opened. It is checked again before posting paste.
	Editable bool
	focus    *nativePasteFocus
}

// The target owns the captured native element until the drawer closes or the
// queued paste finishes. Copies share this lease so cancel/blur cannot release
// the same AX element twice.
type nativePasteFocus struct {
	handle   uintptr
	released atomic.Bool
	dispose  func()
}

func releasePasteTarget(target nativeTarget) {
	if target.focus != nil && target.focus.released.CompareAndSwap(false, true) && target.focus.dispose != nil {
		target.focus.dispose()
	}
}

var errNoEditableTarget = errors.New("no focused editable text field; content was copied")

func platformPasteTarget() nativeTarget {
	return capturePasteTarget(platformFrontApp(), platformCaptureFocus)
}

func capturePasteTarget(target nativeTarget, capture func(nativeTarget) nativeTarget) nativeTarget {
	target.Editable = false
	target.focus = nil
	// Querying our own accessibility provider on the UI thread can deadlock
	// (notably with Windows UI Automation). Keep these targets copy-only.
	if target.PID <= 0 || target.PID == os.Getpid() {
		return target
	}
	return capture(target)
}

func platformEditableTarget(target nativeTarget) bool {
	return target.Editable && target.PID > 0 && target.PID != os.Getpid() && platformFocusedEditable(target)
}

func shortcutDisplay(key string) string {
	if key == "double-command" {
		return "⌘ ⌘"
	}
	if shortcut, err := ui.ParseKeyShortcut(key); err == nil {
		return shortcut.String()
	}
	return key
}
