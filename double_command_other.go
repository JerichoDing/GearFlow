//go:build !darwin

package main

import "mygo-demo/locales"

func commandPermissionGranted() bool { return false }
func doubleCommandHealthy() bool     { return false }
func watchDoubleCommand(func()) (func(), error) {
	return nil, messageError(locales.CommandMacOnly)
}
