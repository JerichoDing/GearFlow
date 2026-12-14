//go:build !darwin

package main

import "github.com/egoist/mygo"

func platformPermissionWindow() (mygo.Rectangle, bool) { return mygo.Rectangle{}, false }
