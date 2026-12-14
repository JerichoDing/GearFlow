//go:build !darwin && !windows

package main

import "github.com/egoist/mygo"

func platformApplicationNames(app mygo.InstalledApp) []string { return nil }

func platformApplicationNameInfo(app mygo.InstalledApp) applicationNameInfo {
	return applicationNameInfo{}
}
