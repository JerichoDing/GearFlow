package main

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

// Only fixed component names and event codes enter diagnostics.
var diagnostics = struct {
	sync.Mutex
	Events map[string]int
}{Events: make(map[string]int)}

func incident(code string) {
	diagnostics.Lock()
	diagnostics.Events[code]++
	diagnostics.Unlock()
	slog.Warn("GearFlow", "event", code)
}
func (p *settingsPanel) copyDiagnostics() {
	diagnostics.Lock()
	b, _ := json.MarshalIndent(map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version(), "events": diagnostics.Events}, "", "  ")
	diagnostics.Unlock()
	if mygo.Clipboard.Write(transfer.TextData(string(b))) != nil {
		p.status.Show(locales.CopyFailed)
		return
	}
	p.status.Show(locales.DiagnosticsCopied)
}

func atomicFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".gearflow-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Mirror the latest committed snapshot, so clearing history also clears
// the recovery copy. Never report a committed settings change as rolled back.
func persist(path string, b []byte) error {
	if path == "" {
		return nil
	}
	if err := atomicFile(path, b); err != nil {
		return err
	}
	if err := atomicFile(path+".bak", b); err != nil {
		incident("backup_failed")
		_ = os.Remove(path + ".bak")
	}
	return nil
}

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, messageError(locales.HistoryOversize)
	}
	return b, err
}

type damagedFile struct {
	path     string
	label    func() string
	valid    func(string) error
	restored bool
}

func (a *application) protect(path string, label func() string, valid func(string) error) {
	incident("invalid_file")
	a.damaged = append(a.damaged, damagedFile{path: path, label: label, valid: valid})
}

func (d *damagedFile) restore(reset bool) error {
	if d.restored {
		return messageError(locales.RestartHint)
	}
	var b []byte
	if !reset {
		backup := d.path + ".bak"
		if _, err := os.Stat(backup); err != nil || d.valid(backup) != nil {
			return messageError(locales.NoBackup)
		}
		var err error
		b, err = os.ReadFile(backup)
		if err != nil {
			return err
		}
	}
	info, err := os.Lstat(d.path)
	if err != nil || !info.Mode().IsRegular() {
		return messageError(locales.SaveBlocked)
	}
	old := d.path + ".damaged-" + time.Now().Format("20060102-150405.000000000")
	if err = os.Rename(d.path, old); err != nil {
		return err
	}
	if !reset {
		if err = atomicFile(d.path, b); err != nil {
			return errors.Join(err, os.Rename(old, d.path))
		}
	} else {
		_ = os.Remove(d.path + ".bak")
	}
	d.restored = true
	return nil
}

func (p *settingsPanel) storageSettings() {
	settingsGroup("shield", locales.DataHealth(), func() {
		for i := range p.app.damaged {
			d := &p.app.damaged[i]
			ui.Text(d.label)
			if d.restored {
				ui.Text(locales.RestartHint)
				continue
			}
			armed := ui.NewSignal("")
			ui.Text(locales.StoreBlocked).Style(mutedText())
			ui.Show(func() bool { return armed.Get() != "done" }, func() {
				ui.Row().Children(func() {
					for _, reset := range []bool{false, true} {
						id, label, confirm := "backup", locales.RecoverFile, locales.RecoverConfirm
						if reset {
							id, label, confirm = "reset", locales.RebuildFile, locales.ConfirmRebuild
						}
						ui.ButtonBase().OnClick(func() {
							if armed.Peek() != id {
								armed.Set(id)
								return
							}
							if err := d.restore(reset); err != nil {
								p.status.Show(err.Error)
								armed.Set("")
								return
							}
							armed.Set("done")
							p.status.Show(locales.RestartHint)
						}).Children(func() {
							ui.Text(func() string {
								if armed.Get() == id {
									return confirm()
								}
								return label()
							})
						})
					}
				})
			})
			ui.Show(func() bool { return armed.Get() == "done" }, func() { ui.Text(locales.RestartHint) })
		}
		actionButton("copy", locales.Diagnostics(), false, p.copyDiagnostics)
	})
}
