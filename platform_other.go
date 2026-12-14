//go:build !darwin && !windows

package main

import "errors"

func platformRequestPastePermission()                       {}
func platformCanPaste() bool                                { return false }
func platformFrontApp() nativeTarget                        { return nativeTarget{Name: "应用"} }
func platformFocusedEditable(nativeTarget) bool             { return false }
func platformCaptureFocus(target nativeTarget) nativeTarget { return target }
func platformPaste(nativeTarget) error {
	return errors.New("direct paste is supported on macOS and Windows")
}
