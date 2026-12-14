package main

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

func excludedSource(source nativeTarget, list string) bool {
	for _, v := range strings.FieldsFunc(list, func(c rune) bool { return c == ',' || c == '，' || c == '\n' }) {
		v = strings.TrimSpace(v)
		if v != "" && (strings.EqualFold(source.Name, v) || strings.EqualFold(source.AppPath, v)) {
			return true
		}
	}
	return false
}
func (p *clipboardPanel) configure(v appSettings) {
	p.enabled = v.ClipboardEnabled
	p.excluded = v.ExcludedApps
	p.store.expiry = v.ExpiryDays
	if p.store.expire(time.Now()) {
		p.store.save()
	}
	if !p.enabled {
		p.paused.Set(false)
	}
}
func (p *clipboardPanel) maintenance() {
	now := time.Now()
	p.saveFailed.Set(p.store.failed.Load())
	if p.store.expire(now) {
		p.store.save()
		p.refresh()
	}
	if p.undoable.Peek() && now.Sub(p.deletedAt) > 10*time.Second {
		p.clearUndo()
	}
	if p.panel != nil && p.panel.IsVisible() {
		p.clock.Set(now)
	}
}
func (p *clipboardPanel) entry(id string) (clipEntry, bool) {
	for _, e := range p.store.entries {
		if e.ID == id {
			return e, true
		}
	}
	return clipEntry{}, false
}
func (p *clipboardPanel) clearUndo() {
	p.deleted = clipEntry{}
	p.undoable.Set(false)
}
func (p *clipboardPanel) remove(id string) {
	e, ok := p.entry(id)
	if !ok {
		return
	}
	p.deleted = e
	p.deletedAt = time.Now()
	p.undoable.Set(true)
	p.store.remove(id)
	p.refresh()
}
func (p *clipboardPanel) undo() {
	if !p.undoable.Peek() {
		return
	}
	e := p.deleted
	p.clearUndo()
	if _, ok := p.entry(e.ID); ok {
		return
	}
	if e.Favorite {
		total := e.size()
		for _, v := range p.store.entries {
			if v.Favorite {
				total += v.size()
			}
		}
		if total > maxHistoryBytes {
			p.status.Show(locales.FavoritesFull)
			return
		}
	}
	p.store.add(e)
	p.refresh()
	p.chosen.Set(e.ID)
}
func (p *clipboardPanel) filterMenu(m *ui.Menu) {
	m.Item(locales.ResetFilter()).OnClick(func() { p.source.Set(""); p.kind.Set(""); p.query.Set(""); p.scope.Set("all") })
	for _, k := range []string{"文本", "链接", "图片", "文件"} {
		m.Item(clipEntry{Kind: k}.kindLabel()).Radio(p.kind.Peek() == k).OnClick(func() { p.kind.Set(k) })
	}
	seen := map[string]bool{}
	for _, e := range p.entries.Peek() {
		if seen[e.Source] {
			continue
		}
		seen[e.Source] = true
		m.Item(locales.FilterSource() + " · " + e.sourceLabel()).Radio(p.source.Peek() == e.Source).OnClick(func() { p.source.Set(e.Source) })
	}
}
func (p *clipboardPanel) entryMenu(m *ui.Menu, e clipEntry) {
	m.Item(locales.PreviewEntry()).OnClick(func() {
		if _, ok := p.entry(e.ID); !ok {
			p.status.Show(locales.EntryMissingNow)
			return
		}
		p.editing.Set(e.Text)
		p.preview.Set(e.ID)
	})
	m.Item(locales.Copy()).OnClick(func() { p.deliver(e, true, false, &p.target, p.hide) })
	if e.Text != "" {
		m.Item(locales.PastePlain()).OnClick(func() { p.deliver(e, false, true, &p.target, p.hide) })
		if p.toAI != nil {
			draftActions(m, e.Text, p.toAI)
		}
	}
	label := locales.Favorites()
	if p.isFavorite(e.ID) {
		label = locales.Unfavorite()
	}
	m.Item(label).OnClick(func() { p.toggleFavorite(e.ID) })
	m.Item(locales.DeleteEntry()).OnClick(func() { p.remove(e.ID) })
}
func (p *clipboardPanel) toolbar() {
	ui.ButtonBase().Label(locales.FilterKind).Tooltip(locales.FilterKind).Style(s.Height(30), s.Gap(4), s.Padding(4), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).PopoverMenuButton(p.filterMenu).Children(func() {
		icon("sliders", 16)
		ui.Text(func() string {
			k, src := p.kind.Get(), p.source.Get()
			if k != "" {
				k = clipEntry{Kind: k}.kindLabel()
			}
			if p.placement.Get() == "right" {
				if k != "" || src != "" {
					return "•"
				}
				return ""
			}
			return truncateRunes(strings.TrimSpace(k+" "+src), 12)
		}).Style(mutedText(), s.TextColor(designAccentInk))
	})
	ui.ButtonBase().Label(locales.Actions).Tooltip(shortcutDisplay("CmdOrCtrl+K")).Style(s.Height(30), s.Gap(4), s.Padding(4), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).PopoverMenuButton(func(m *ui.Menu) {
		if p.saveFailed.Peek() {
			m.Item(locales.TryAgain()).OnClick(p.store.save)
		}
		label := locales.CompactList()
		if p.compact.Peek() {
			label = locales.ShowCards()
		}
		m.Item(label).OnClick(func() { p.compact.Set(!p.compact.Peek()); p.scroll.ScrollTo(0, 0) })
		if p.enabled {
			pause := locales.PauseHistory()
			if p.paused.Peek() {
				pause = locales.ResumeHistory()
			}
			m.Item(pause).OnClick(func() { p.paused.Set(!p.paused.Peek()); p.cancelPendingPaste() })
		}
		if e, ok := p.entry(p.chosen.Peek()); ok {
			p.entryMenu(m, e)
		}
	}, ui.PopoverMenuButtonOptions{Open: p.menu, Placement: ui.Placement{Align: s.End}}).Children(func() { ui.Text(locales.Actions).Style(mutedText()); icon("chevron-down", 12) })
}

var imageJobs = make(chan struct{}, 2)

func clipImage(e clipEntry, w, h float64) {
	img := ui.NewAsync(func() string { return e.ID }, func(ctx context.Context, _ string) (*ui.Bitmap, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case imageJobs <- struct{}{}:
		}
		defer func() { <-imageJobs }()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return decodeClipImage(e, w, h), nil
	})
	ui.Show(func() bool { return img.Get() != nil }, func() { ui.Image(img.Peek()).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(6)) })
	ui.Show(func() bool { return img.Get() == nil }, func() { ui.Text(locales.PreviewUnavailable()).Style(mutedText()) })
}

func (p *clipboardPanel) previewPane() {
	e, ok := p.entry(p.preview.Peek())
	if !ok {
		return
	}
	ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Padding(12), s.Gap(8), s.Background(s.Palette.Surface)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			iconButton("arrow-left", locales.ClosePreview(), p.closePreview)
			ui.Text(e.sourceLabel).Style(mutedText(), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if e.Text != "" {
				actionButton("copy", locales.CopyEdited(), true, func() {
					if err := p.write(transfer.TextData(p.editing.Peek())); err != nil {
						p.status.Show(locales.CopyFailed)
						p.closePreview()
						return
					}
					p.status.Show(func() string { return locales.CopiedHint(shortcutDisplay("CmdOrCtrl+V")) })
					p.closePreview()
				})
			}
		})
		if e.Kind == "图片" {
			ui.Box().Style(s.Grow(1), s.Height(0)).Children(func() { clipImage(e, 1920, 1200) })
		} else if e.Text != "" {
			ui.TextArea(p.editing).Label(locales.PreviewEntry()).AutoFocus().Style(s.Width(s.Fill), s.Grow(1), s.Height(0))
		} else {
			ui.Text(locales.PreviewUnavailable())
		}
	})
}
func (p *clipboardPanel) closePreview() { p.preview.Set(""); p.editing.Set(""); p.input.Focus() }
func (p *clipboardPanel) compactRow(e clipEntry) {
	ui.ButtonBase().Label(func() string { return locales.CardLabel(e.kindLabel(), e.displayTitle()) }).Style(s.Width(s.Fill), s.Height(48), s.Padding(8, 12), s.Gap(10), s.Radius(8), s.Justify(s.Start), s.Dynamic(func() s.Attr {
		if p.chosen.Get() == e.ID {
			return s.Of(s.Background(designAccentSoft))
		}
		return s.Of(s.Background(s.Palette.Surface))
	})).OnClick(func() { p.chosen.Set(e.ID) }).ContextMenu(func(m *ui.Menu) { p.entryMenu(m, e) }).Children(func() {
		icon(kindIcon(e.Kind), 16)
		ui.Spans(func() []ui.Span {
			return matchSpans(e.displayTitle(), strings.ToLower(strings.TrimSpace(p.query.Get())))
		}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Text(e.sourceLabel).Style(mutedText(), s.MaxWidth(100), s.SingleLine(true))
		ui.Show(func() bool { return p.isFavorite(e.ID) }, func() { icon("star", 14) })
	})
}
