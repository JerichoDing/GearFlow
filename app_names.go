package main

import (
	"slices"

	"github.com/egoist/mygo"
)

// Keep all searchable names separate from the explicitly Chinese display name.
// A search synonym or a Japanese name containing Han characters is not proof
// that it is the application's Chinese product name.
type applicationNameInfo struct {
	names       []string
	chineseName string
	englishName string
}

// Read application metadata only while scanning, away from the UI thread.
// Rebuilding this map also discards names from removed or updated applications.
func applicationNameDetails(apps []mygo.InstalledApp) map[string]applicationNameInfo {
	names := make(map[string]applicationNameInfo, len(apps))
	for _, app := range apps {
		if localized := platformApplicationNameInfo(app); len(localized.names) > 0 || localized.chineseName != "" {
			names[app.Path] = localized
		}
	}
	return names
}

func applicationSearchNames(details map[string]applicationNameInfo) map[string][]string {
	names := make(map[string][]string, len(details))
	for path, info := range details {
		names[path] = info.names
		if info.chineseName != "" && !slices.Contains(info.names, info.chineseName) {
			names[path] = append(slices.Clone(info.names), info.chineseName)
		}
	}
	return names
}

func applicationNames(apps []mygo.InstalledApp) map[string][]string {
	return applicationSearchNames(applicationNameDetails(apps))
}

func preferredApplicationName(app mygo.InstalledApp, info applicationNameInfo) string {
	if info.chineseName != "" {
		return info.chineseName
	}
	return app.Name
}
