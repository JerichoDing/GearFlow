package main

import (
	"path/filepath"
	"strings"

	"mygo-demo/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const releasesURL = "https://github.com/JerichoDing/GearFlow/releases/latest"

// The Windows archive installs GearFlow.exe, while Relaunch opens the
// original executable path. Never overwrite a sibling from a renamed copy.
func isUpdateExecutable(path string) bool {
	return strings.EqualFold(filepath.Base(path), "GearFlow.exe")
}

func (a *application) checkForUpdates() {
	if a.renamed {
		a.showSettings()
		a.preferences.tab.Set("about")
		return
	}
	a.clips.cancelPendingPaste()
	a.search.hide()
	a.clips.hide()
	updater.CheckForUpdates()
}

// The plugin owns updater.json, including the checkbox in its own window.
// Keep only the editable draft and the last observed values in Settings.
type updateSettings struct {
	checks, downloads           *ui.Signal[bool]
	savedChecks, savedDownloads *ui.Signal[bool]
	lastCheck                   *ui.Signal[string]
	ready                       *ui.Signal[bool]
}

func newUpdateSettings() updateSettings {
	return updateSettings{
		checks: ui.NewSignal(true), downloads: ui.NewSignal(false),
		savedChecks: ui.NewSignal(true), savedDownloads: ui.NewSignal(false),
		lastCheck: ui.NewSignal(""), ready: ui.NewSignal(false),
	}
}

func (u *updateSettings) connect() {
	refresh := func() {
		u.sync(updater.AutomaticChecks(), updater.AutomaticDownloads())
		if t := updater.LastCheck(); !t.IsZero() {
			u.lastCheck.Set(t.Local().Format("2006-01-02 15:04"))
		}
	}
	updater.OnChange(refresh)
	updater.OnInstalled(func() { u.ready.Set(true) })
	refresh()
}

func (u *updateSettings) sync(checks, downloads bool) {
	if u.checks.Peek() == u.savedChecks.Peek() {
		u.checks.Set(checks)
	}
	if u.downloads.Peek() == u.savedDownloads.Peek() {
		u.downloads.Set(downloads)
	}
	u.savedChecks.Set(checks)
	u.savedDownloads.Set(downloads)
}

func (u *updateSettings) reset() {
	u.checks.Set(u.savedChecks.Peek())
	u.downloads.Set(u.savedDownloads.Peek())
}

func (u *updateSettings) changed() bool {
	return u.checks.Get() != u.savedChecks.Get() || u.downloads.Get() != u.savedDownloads.Get()
}

func (u *updateSettings) save() {
	if u.downloads.Peek() != u.savedDownloads.Peek() {
		updater.SetAutomaticDownloads(u.downloads.Peek())
		u.savedDownloads.Set(u.downloads.Peek())
	}
	if u.checks.Peek() != u.savedChecks.Peek() {
		updater.SetAutomaticChecks(u.checks.Peek())
		u.savedChecks.Set(u.checks.Peek())
	}
}

func (p *settingsPanel) aboutSettings() {
	u := &p.updates
	version := mygo.App.Version()
	if version == "" || mygo.IsDev() {
		version = locales.DevelopmentVersion()
	}
	ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
		brandMark(52)
		ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
			ui.Text("GearFlow").Style(s.FontSize(21), s.FontWeight(600))
			ui.Text(version).Style(mutedText())
		})
		if !p.app.renamed {
			actionButton("refresh", locales.CheckForUpdates(), true, p.app.checkForUpdates)
		}
	})
	settingsGroup("refresh", locales.SoftwareUpdates(), func() {
		if p.app.renamed {
			ui.Text(locales.RenamedExecutable).Style(mutedText(), s.Padding(12, 0))
		} else {
			ui.Show(u.ready.Get, func() {
				ui.Text(locales.UpdateReady).Style(s.FontSize(12), s.TextColor(designAccentInk), s.Padding(12, 0))
			})
			settingsToggle(u.checks, locales.AutomaticChecks(), locales.AutomaticChecksHint())
			ui.Divider()
			settingsToggle(u.downloads, locales.AutomaticDownloads(), locales.AutomaticDownloadsHint())
			ui.Divider()
			settingsLine(locales.LastCheck(), "", func() {
				ui.Text(func() string {
					if t := u.lastCheck.Get(); t != "" {
						return t
					}
					return locales.NotChecked()
				}).Style(mutedText())
			})
		}
		ui.Divider()
		settingsLine("GitHub Releases", locales.ReleasesHint(), func() {
			actionButton("arrow-right", locales.ManualUpdate(), false, func() {
				if err := mygo.Shell.OpenExternal(releasesURL); err != nil {
					p.status.Show(locales.OpenReleaseFailed)
				}
			})
		})
	})
}

// Relaunch runs through OnBeforeQuit. Veto it before MyGo closes any
// windows. A canceled relaunch leaves the installed update ready to retry.
func (a *application) beforeQuit(e *mygo.QuitEvent) {
	if p := a.preferences; p != nil && p.updates.ready.Peek() {
		if p.window != nil && p.window.IsVisible() && p.hasChanges() {
			e.PreventDefault()
			p.status.Show(locales.UpdateUnsaved)
			p.window.Focus()
			return
		}
		if a.ai != nil && a.ai.busy.Peek() {
			e.PreventDefault()
			a.ai.show()
			a.ai.status.Show(locales.UpdateBusy)
			return
		}
		if a.ai != nil && !a.ai.flushDrafts() {
			result, err := mygo.Dialog.Message(mygo.MessageOptions{
				Title: "GearFlow", Message: locales.UpdateDraftRisk(),
				Buttons: []string{locales.Cancel(), locales.ContinueQuit()},
			})
			if err != nil || result.Button != 1 {
				e.PreventDefault()
				return
			}
		}
	}
	a.quitting = true
}
