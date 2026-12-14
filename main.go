package main

import (
	"errors"

	"log"
	"mygo-demo/locales"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type application struct {
	shortcutRecording bool
	settings          appSettings
	preferences       *settingsPanel
	permissions       *permissionPanel
	ai                *aiPanel
	stopCommand       func()

	search        *launcher
	clips         *clipboardPanel
	tray          *mygo.Tray
	quitting      bool
	stopClipboard func()
	done          chan struct{}
}

func main() {
	// MyGo includes the app name in its single-instance lock. Share the old
	// lock so an upgrade cannot start two writers against the same history.
	mygo.App.SetName("GearSys")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.SetName("GearFlow")
	a := &application{done: make(chan struct{})}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnSecondInstance(func([]string, string) {
		if a.search != nil {
			a.showSearch()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnQuitCanceled(func() { a.quitting = false })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		close(a.done)
		if a.stopCommand != nil {
			a.stopCommand()
		}
		if a.ai != nil {
			a.ai.stop()
		}
		if a.permissions != nil {
			a.permissions.Close()
		}
		if a.stopClipboard != nil {
			a.stopClipboard()
		}
		if a.clips != nil {
			a.clips.cancelPendingPaste()
			releasePasteTarget(a.clips.target)
			a.clips.store.close()
		}
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *application) ready() {
	var settingsErr error
	a.settings, settingsErr = readSettings(configPath("settings.json"))
	if settingsErr != nil {
		log.Printf("load settings: %v", settingsErr)
	}
	a.permissions = newPermissionPanel()
	a.search = newLauncher()
	a.search.openAI = a.showAI
	a.search.openSettings = a.showSettings
	a.search.enableShortcut = func() { a.permissions.Show("input") }
	a.search.shortcutText.Set(shortcutDisplay(a.settings.SearchShortcut))
	a.search.panel = newPanel("GearFlow Search", width, height, a.search.view)
	store, err := openHistory(historyPath())
	if err != nil {
		log.Printf("history load: %v", err)
	}
	a.clips = newClipboardPanel(store)
	a.clips.setPlacement(a.settings.ClipboardPlacement)
	a.clips.panel = newPanel("GearFlow Clipboard", 1100, clipboardHeight, a.clips.view)
	a.clips.enablePaste = func() { a.permissions.Show("paste") }
	a.clips.openSettings = a.showSettings
	a.clips.enabled = a.settings.ClipboardEnabled
	a.clips.autoPaste = a.settings.AutoPaste
	a.clips.shortcutText.Set(shortcutDisplay(a.settings.ClipboardShortcut))
	a.clips.store.limit = a.settings.ClipboardLimit
	a.clips.store.trim()
	a.clips.refresh()
	a.preferences = newSettingsPanel(a)
	a.preferences.language.Set(mygo.App.ChosenLocale())
	a.ai = newAIPanel(a)
	a.configurePanel(a.search.panel, a.search.hide)
	a.configurePanel(a.clips.panel, a.clips.hide)
	a.stopClipboard = mygo.Clipboard.OnChanged(a.clips.capture)
	a.clips.capture()
	if err := a.registerShortcuts(a.settings); err != nil {
		a.search.notice.Show(err.Error)
	}
	a.refreshCommand()
	a.makeTray()
	mygo.App.OnLocaleChanged(func(string) {
		a.preferences.language.Set(mygo.App.ChosenLocale())
		if w := a.preferences.window; w != nil {
			w.SetTitle(locales.SettingsTitle())
		}
		if w := a.permissions.window; w != nil {
			w.SetTitle(locales.PermissionsTitle())
		}
		a.permissions.Refresh()
		a.updateTrayMenu()
	})
	a.search.load()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-a.done:
				return
			case <-ticker.C:
				a.search.panel.Update(func() {
					a.clips.canPaste.Set(platformCanPaste())
					a.permissions.Refresh()
					a.refreshCommand()
				})
			}
		}
	}()
	if !mygo.App.WasOpenedAtLogin() {
		a.showSearch()
	}
	log.Print("GearFlow ready: application search + clipboard history")
}

func newPanel(title string, w, h int, view func()) *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{
		Title: title, Panel: true, Hidden: true, Frameless: true, Transparent: true,
		CornerRadius: 16, Width: w, Height: h,
		DisableResize: true, Content: ui.View(view),
	})
}

func (a *application) configurePanel(w *mygo.Window, hide func()) {
	w.OnBlur(hide)
	w.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			hide()
		}
	})
}

func (a *application) showSearch() {
	a.clips.cancelPendingPaste()
	if a.ai != nil && a.ai.window != nil {
		a.ai.window.Hide()
	}
	a.clips.hide()
	a.search.show()
}
func (a *application) toggleSearch() {
	if a.search.panel.IsVisible() {
		a.search.hide()
	} else {
		a.showSearch()
	}
}
func (a *application) toggleClipboard() {
	if a.clips.panel.IsVisible() {
		a.clips.hide()
		return
	}
	a.search.hide()
	a.clips.show()
}

func (a *application) makeTray() {
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{Icon: trayIcon(), IconIsTemplate: true, ToolTip: "GearFlow"})
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	a.updateTrayMenu()
}

func (a *application) updateTrayMenu() {
	if a.tray != nil {
		a.tray.SetMenu(a.trayMenu())
	}
}

func (a *application) trayMenu() *mygo.Menu {
	var items []*mygo.MenuItem
	for _, action := range a.settings.featureShortcuts() {
		if action.id == "quit" {
			items = append(items, mygo.Separator())
		}
		item := &mygo.MenuItem{
			ID: action.id, Label: action.label(),
			Click: func(*mygo.MenuItem, *mygo.Window) { action.open(a) },
		}
		key := *action.binding
		switch {
		case runtime.GOOS == "darwin":
			// AppKit puts badges and key equivalents in different columns.
			// Global keys are already handled by the system registration.
			item.Badge, item.BadgeAlign = shortcutDisplay(key), mygo.BadgeAlignLeft
			if action.id == "quit" && key == "" {
				item.Badge = shortcutDisplay("Cmd+Q")
			}
		case key != "double-command":
			item.Accelerator = key
		}
		if key == "double-command" {
			item.Badge, item.ToolTip = shortcutDisplay(key), locales.DoubleCommand()
		}
		if action.id == "ai" && key == "" {
			item.Badge = locales.TrayAIShortcut()
		}
		items = append(items, item)
	}
	return mygo.NewMenu(items)
}

func historyPath() string {
	if dir := os.Getenv("GEARSYS_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "clipboard-history.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Printf("config directory: %v", err)
		return ""
	}
	return filepath.Join(dir, "GearSys", "clipboard-history.json")
}

func (a *application) showAI() {
	a.clips.cancelPendingPaste()
	a.search.hide()
	a.clips.hide()
	a.ai.show()
}
func (a *application) showSettings() {
	a.clips.cancelPendingPaste()
	a.search.hide()
	a.clips.hide()
	a.preferences.show()
}
func (a *application) showAISettings() { a.showSettings(); a.preferences.tab.Set("ai") }
func (a *application) registerShortcuts(v appSettings) error {
	mygo.GlobalShortcut.UnregisterAll()
	var failures []error
	for _, action := range v.featureShortcuts() {
		if key := *action.binding; key != "" && key != "double-command" {
			handler := action.open
			if action.onShortcut != nil {
				handler = action.onShortcut
			}
			if err := mygo.GlobalShortcut.Register(key, func() { handler(a) }); err != nil {
				failures = append(failures, formatError(locales.RegisterFeatureError, action.label(), err))
			}
		}
	}
	return errors.Join(failures...)
}
func (a *application) refreshCommand() {
	if a.shortcutRecording {
		return
	}
	if a.settings.SearchShortcut != "double-command" {
		if a.stopCommand != nil {
			a.stopCommand()
			a.stopCommand = nil
		}
		return
	}
	if a.stopCommand != nil && !doubleCommandHealthy() {
		a.stopCommand()
		a.stopCommand = nil
	}
	if a.stopCommand == nil {
		stop, e := watchDoubleCommand(func() { a.search.panel.Update(a.toggleSearch) })
		if e != nil {
			a.search.notice.Show(e.Error)
			return
		}
		a.stopCommand = stop
		a.search.notice.Set("")
	}
}
func (a *application) applySettings(v appSettings) error {
	old := a.settings
	if e := a.registerShortcuts(v); e != nil {
		_ = a.registerShortcuts(old)
		return e
	}
	if e := writeSettings(configPath("settings.json"), v); e != nil {
		_ = a.registerShortcuts(old)
		return e
	}
	a.settings = v
	a.updateTrayMenu()
	a.search.shortcutText.Set(shortcutDisplay(v.SearchShortcut))
	a.search.notice.Set("")
	a.refreshCommand()
	a.clips.shortcutText.Set(shortcutDisplay(v.ClipboardShortcut))
	a.clips.enabled = v.ClipboardEnabled
	a.clips.autoPaste = v.AutoPaste
	a.clips.setPlacement(v.ClipboardPlacement)
	a.clips.store.limit = v.ClipboardLimit
	a.clips.store.trim()
	a.clips.store.save()
	a.clips.refresh()
	return nil
}
