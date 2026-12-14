package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"mygo-demo/locales"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
)

const (
	clipboardHeight     = 400
	clipCardWidth       = 264
	clipCardGap         = 12
	clipCardHeight      = 250
	clipboardRightWidth = 360
)

type clipboardPanel struct {
	excluded                              string
	paused, compact, undoable, saveFailed *ui.Signal[bool]
	source, kind, editing, preview        *ui.Signal[string]
	deleted                               clipEntry
	deletedAt                             time.Time
	notify                                func()
	toAI                                  func(string)
	menu                                  *ui.Signal[bool]

	enabled, autoPaste bool
	openSettings       func()
	shortcutText       *ui.Signal[string]

	panel       *mygo.Window
	store       *historyStore
	entries     *ui.Signal[[]clipEntry]
	query       *ui.Signal[string]
	scope       *ui.Signal[string]
	placement   *ui.Signal[string]
	sourceIcons map[string]*ui.Bitmap
	chosen      *ui.Signal[string]
	status      *liveText
	canPaste    *ui.Signal[bool]
	filtered    *ui.Memo[[]clipEntry]
	input       ui.Element
	scroll      *ui.ScrollState

	clock           *ui.Signal[time.Time]
	target          nativeTarget
	animation       uint64
	pasteGeneration uint64
	viewport        int
	viewportHeight  int
	lastWritten     string
	enablePaste     func()
	write           func(transfer.Data) error
	paste           func(nativeTarget) error
	postPaste       func(func())
}

func newClipboardPanel(store *historyStore) *clipboardPanel {
	p := &clipboardPanel{enabled: true, autoPaste: true, openSettings: func() {}, shortcutText: ui.NewSignal(shortcutDisplay(clipboardAccelerator)), store: store, entries: ui.NewSignalFunc(slices.Clone(store.entries), func(a, b []clipEntry) bool { return false }), query: ui.NewSignal(""), chosen: ui.NewSignal(""), status: newLiveText(), canPaste: ui.NewSignal(false), scroll: ui.NewScrollState(), clock: ui.NewSignal(time.Now()), viewport: 1100, enablePaste: func() {}, paste: platformPaste}
	p.scope = ui.NewSignal("all")
	p.paused = ui.NewSignal(false)
	p.saveFailed = ui.NewSignal(false)
	p.compact = ui.NewSignal(false)
	p.undoable = ui.NewSignal(false)
	p.source = ui.NewSignal("")
	p.kind = ui.NewSignal("")
	p.editing = ui.NewSignal("")
	p.preview = ui.NewSignal("")
	p.menu = ui.NewSignal(false)
	p.placement = ui.NewSignal("bottom")
	p.sourceIcons = map[string]*ui.Bitmap{}
	p.viewportHeight = clipboardHeight
	p.write = func(data transfer.Data) error { return mygo.Clipboard.Write(data) }
	p.postPaste = func(fn func()) { time.AfterFunc(80*time.Millisecond, func() { p.panel.Update(fn) }) }
	if len(store.entries) > 0 {
		p.chosen.Set(store.entries[0].ID)
	}
	return p
}

// Kind and fallback titles in saved history predate localization.
func (e clipEntry) kindLabel() string {
	switch e.Kind {
	case "图片":
		return locales.ClipImage()
	case "文件":
		return locales.ClipFile()
	case "链接":
		return locales.ClipLink()
	default:
		return locales.ClipText()
	}
}

func (e clipEntry) sourceLabel() string {
	if e.Source == "剪切板" || e.Source == "" {
		return locales.ClipboardTab()
	}
	if e.Source == "应用" && e.SourcePath == "" {
		return locales.Applications()
	}
	return e.Source
}

func (e clipEntry) displayTitle() string {
	if e.Kind == "图片" && e.Title == "复制的图片" {
		return locales.CopiedImage()
	}
	if e.Kind == "文本" && e.Title == "富文本" && strings.TrimSpace(e.Text) == "" {
		return locales.RichText()
	}
	return e.Title
}

func kindIcon(kind string) string {
	switch kind {
	case "图片":
		return "image"
	case "链接":
		return "link"
	case "文件":
		return "file"
	default:
		return "text"
	}
}
func entryDetail(e clipEntry) string {
	if e.Kind == "图片" {
		return fmt.Sprintf("%.0f KB", float64(e.size())/1024)
	}
	if e.Kind == "文件" {
		files, _ := e.data().Files()
		return locales.FileCount(len(files))
	}
	return locales.CharacterCount(utf8.RuneCountInString(e.Text))
}
func truncateRunes(v string, n int) string {
	count := 0
	for i := range v {
		if count >= n {
			return v[:i] + "…"
		}
		count++
	}
	return v
}
func relativeTime(at, now time.Time) string {
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return locales.JustNow()
	case d < time.Hour:
		return locales.MinutesAgo(int(d.Minutes()))
	case d < 24*time.Hour:
		return locales.HoursAgo(int(d.Hours()))
	default:
		return at.Local().Format(locales.MonthDay())
	}
}

func decodeClipImage(e clipEntry, w, h float64) *ui.Bitmap {
	b, err := e.data().Read(transfer.PNG)
	if err != nil {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 32_000_000 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	ratio := math.Min(w/float64(cfg.Width), h/float64(cfg.Height))
	ratio = math.Min(ratio, 1)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(cfg.Width)*ratio)), max(1, int(float64(cfg.Height)*ratio))))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	var encoded bytes.Buffer
	if png.Encode(&encoded, dst) != nil {
		return nil
	}
	bitmap, _ := ui.DecodeBitmap(encoded.Bytes())

	return bitmap
}

func (p *clipboardPanel) refresh() {
	if id := p.preview.Peek(); id != "" {
		if _, ok := p.entry(id); !ok {
			p.preview.Set("")
			p.editing.Set("")
		}
	}
	p.entries.Set(slices.Clone(p.store.entries))
	if len(p.store.entries) > 0 && !slices.ContainsFunc(p.store.entries, func(e clipEntry) bool { return e.ID == p.chosen.Peek() }) {
		p.chosen.Set(p.store.entries[0].ID)
	}
	p.clock.Set(time.Now())
}
func (p *clipboardPanel) capture() {
	expected := p.lastWritten
	recording := p.enabled && !p.paused.Peek() && p.store.loadErr == nil
	if !recording && expected == "" {
		p.pasteGeneration++
		return
	}
	p.lastWritten = ""
	if isPrivateClipboard(mygo.Clipboard.AvailableFormats()) {
		p.pasteGeneration++
		return
	}
	source := platformFrontApp()
	if excludedSource(source, p.excluded) && expected == "" {
		p.pasteGeneration++
		return
	}
	data, err := mygo.Clipboard.Read(historyFormats...)
	if err != nil {
		p.pasteGeneration++
		return
	}
	e, err := entryFromData(data, source.Name, time.Now())
	if err != nil {
		p.pasteGeneration++
		return
	}
	if e.ID == expected {
		return
	}
	p.pasteGeneration++
	if !recording || excludedSource(source, p.excluded) {
		return
	}
	e.SourcePath = source.AppPath
	p.store.add(e)
	p.refresh()
}
func (p *clipboardPanel) move(by int) {
	if p.preview.Peek() != "" {
		return
	}
	rows := p.filtered.Peek()
	if len(rows) == 0 {
		return
	}
	i := slices.IndexFunc(rows, func(e clipEntry) bool { return e.ID == p.chosen.Peek() })
	i = max(0, min(i+by, len(rows)-1))
	p.chosen.Set(rows[i].ID)
	if p.compact.Peek() {
		p.scroll.ScrollTo(0, max(0, float32(i*60-60)), ui.Smooth)
	} else if p.placement.Peek() == "right" {
		p.scroll.ScrollTo(0, max(0, float32(i*(clipCardHeight+clipCardGap))-float32(p.viewportHeight-clipCardHeight)/2), ui.Smooth)
	} else {
		p.scroll.ScrollTo(max(0, float32(i*(clipCardWidth+clipCardGap))-float32(p.viewport-clipCardWidth)/2), 0, ui.Smooth)
	}
}
func (p *clipboardPanel) useSelected(copyOnly bool) {
	if p.preview.Peek() != "" {
		return
	}
	rows := p.filtered.Peek()
	i := slices.IndexFunc(rows, func(e clipEntry) bool { return e.ID == p.chosen.Peek() })
	if i < 0 {
		return
	}
	p.deliver(rows[i], copyOnly, false, &p.target, p.hide)
}
func (p *clipboardPanel) deliver(e clipEntry, copyOnly, plain bool, origin *nativeTarget, dismiss func()) bool {
	p.pasteGeneration++
	if _, ok := p.entry(e.ID); !ok {
		p.status.Show(locales.EntryMissingNow)
		return false
	}
	if plain {
		if e.Text == "" {
			return false
		}
		stripped, err := entryFromData(transfer.TextData(e.Text), e.Source, time.Now())
		if err != nil {
			return false
		}
		stripped.SourcePath = e.SourcePath
		e = stripped
	}
	p.lastWritten = e.ID
	if err := p.write(e.data()); err != nil {
		p.lastWritten = ""
		p.status.Show(locales.CopyFailed)
		incident("clipboard_write")
		return false
	}
	e.CreatedAt = time.Now()
	// Reusing a record may reorder it. Do not capture a new representation
	// while capture is disabled, paused or blocked by a damaged file.
	if _, known := p.entry(e.ID); known || (p.enabled && !p.paused.Peek() && p.store.loadErr == nil) {
		p.store.add(e)
		p.refresh()
	}
	p.status.Show(func() string { return locales.CopiedHint(shortcutDisplay("CmdOrCtrl+V")) })
	if copyOnly {
		return true
	}
	target := *origin
	*origin = nativeTarget{}
	dismiss()
	if !p.autoPaste || !p.canPaste.Peek() || !target.Editable {
		releasePasteTarget(target)
		if p.notify != nil {
			p.notify()
		}
		return true
	}
	// After the drawer closes, native paste restores and revalidates the
	// captured input before sending to that exact target.
	generation := p.pasteGeneration
	p.postPaste(func() {
		defer releasePasteTarget(target)
		if generation != p.pasteGeneration {
			return
		}
		if err := p.paste(target); err != nil {
			if !errors.Is(err, errNoEditableTarget) {
				incident("paste")
			}
			if p.notify != nil {
				p.notify()
			}
		}
	})
	return true
}

func drawerBounds(area mygo.Rectangle) (x, y, w, h int) {
	return drawerLayoutBounds(area, "bottom")
}

func drawerLayoutBounds(area mygo.Rectangle, placement string) (x, y, w, h int) {
	if placement == "right" {
		w, h = max(1, min(clipboardRightWidth, area.Width)), max(1, area.Height)
		return area.X + area.Width - w, area.Y, w, h
	}
	w, h = max(1, area.Width), max(1, min(clipboardHeight, area.Height))
	return area.X, area.Y + area.Height - h, w, h
}

func (p *clipboardPanel) setPlacement(placement string) {
	if placement != "right" {
		placement = "bottom"
	}
	p.placement.Set(placement)
	p.scroll.ScrollTo(0, 0)
	if p.panel != nil && p.panel.IsVisible() {
		p.animation++
		d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
		x, y, w, h := drawerLayoutBounds(d.WorkArea, placement)
		p.viewport, p.viewportHeight = w, h
		p.panel.SetBounds(mygo.Rectangle{X: x, Y: y, Width: w, Height: h})
	}
}
func (p *clipboardPanel) show() { p.showWithTarget(nativeTarget{}) }
func (p *clipboardPanel) showWithTarget(target nativeTarget) {
	p.cancelPendingPaste()
	releasePasteTarget(p.target)
	if target.PID == 0 {
		target = platformPasteTarget()
	}
	p.target = target
	p.query.Set("")
	p.status.Set("")
	p.canPaste.Set(platformCanPaste())
	p.clock.Set(time.Now())
	p.scroll.ScrollTo(0, 0)
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	placement := p.placement.Peek()
	x, y, w, h := drawerLayoutBounds(d.WorkArea, placement)
	p.viewport, p.viewportHeight = w, h
	p.animation++
	generation := p.animation
	reduce := mygo.Theme.Preferences().ReduceMotion
	startX, startY := x, y
	if !reduce {
		if placement == "right" {
			startX = x + w
		} else {
			startY = y + h
		}
	}
	p.panel.SetBounds(mygo.Rectangle{X: startX, Y: startY, Width: w, Height: h})
	p.panel.Show()
	p.input.Focus()
	if reduce {
		return
	}
	go func() {
		for i := 1; i <= 13; i++ {
			time.Sleep(12 * time.Millisecond)
			step := i
			p.panel.Update(func() {
				if generation != p.animation {
					return
				}
				t := float64(step) / 13
				if placement == "right" {
					p.panel.SetPosition(x+int(float64(w)*math.Pow(1-t, 3)), y)
				} else {
					p.panel.SetPosition(x, y+int(float64(h)*math.Pow(1-t, 3)))
				}
			})
		}
	}()
}
func (p *clipboardPanel) cancelPendingPaste() { p.pasteGeneration++ }

func (p *clipboardPanel) hide() {
	p.menu.Set(false)
	p.preview.Set("")
	p.editing.Set("")
	p.animation++
	releasePasteTarget(p.target)
	p.target = nativeTarget{}
	if p.panel != nil {
		p.panel.Hide()
	}
}
