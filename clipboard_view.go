package main

import (
	"fmt"
	"mygo-demo/locales"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *clipboardPanel) view() {
	materialRoot()
	p.filtered = ui.NewMemoFunc(func() []clipEntry {
		q := strings.ToLower(strings.TrimSpace(p.query.Get()))
		scope := p.scope.Get()
		var result []clipEntry
		for _, e := range p.entries.Get() {
			if scope == "favorites" && !e.Favorite {
				continue
			}
			if k := p.kind.Get(); k != "" && e.Kind != k {
				continue
			}
			if src := p.source.Get(); src != "" && e.Source != src {
				continue
			}
			if matchesClip(e, q) {
				result = append(result, e)
			}
		}
		return result
	}, sameEntries)
	ui.WatchFunc(p.filtered.Get, func(rows, _ []clipEntry) {
		if !slices.ContainsFunc(rows, func(e clipEntry) bool { return e.ID == p.chosen.Peek() }) {
			if len(rows) > 0 {
				p.chosen.Set(rows[0].ID)
			} else {
				p.chosen.Set("")
			}
		}
	}, sameEntries)
	ui.Watch(p.query.Get, func(string, string) { p.scroll.ScrollTo(0, 0) })
	ui.Watch(p.scope.Get, func(string, string) { p.scroll.ScrollTo(0, 0) })
	ui.Shortcut(0, ui.KeyEscape, func() {
		if p.preview.Peek() != "" {
			p.closePreview()
		} else {
			p.hide()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if p.preview.Peek() == "" {
			p.menu.Set(!p.menu.Peek())
		}
	})
	ui.Shortcut(0, ui.KeyLeft, func() { p.move(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { p.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { p.move(-1) })
	ui.Shortcut(0, ui.KeyDown, func() { p.move(1) })
	ui.Shortcut(0, ui.KeyEnter, func() { p.useSelected(false) })
	ui.Shortcut(ui.Cmd, ui.KeyC, func() { p.useSelected(true) })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Padding(10, 18), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
				icon("clipboard", 19).Style(s.TextColor(designAccentInk))
				ui.Text(locales.ClipboardTab).Style(s.FontSize(15), s.FontWeight(600))
				ui.Text(func() string { return fmt.Sprint(len(p.entries.Get())) }).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Padding(2, 6), s.Radius(5), s.Background(designMuted))
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return p.placement.Get() != "right" && p.shortcutText.Get() != "" }, func() { ui.Text(p.shortcutText).Style(mutedText()) })
				p.toolbar()
				iconButton("settings", locales.ClipboardSettings(), func() { p.openSettings() }).Style(s.Width(28), s.Height(28))
			})
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Dynamic(func() s.Attr {
				if p.placement.Get() == "right" {
					return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch))
				}
				return s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
			})).Children(func() {
				ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
					p.filterTab("all", locales.AllItems(), "clipboard")
					p.filterTab("favorites", locales.Favorites(), "star")
				})
				ui.Show(func() bool { return p.placement.Get() != "right" }, func() {
					ui.Box().Style(s.Grow(1))
				})
				ui.Row().Style(s.Height(32), s.Padding(0, 10), s.Gap(7), s.Radius(7), s.Align(s.Center), s.Background(designMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FocusWithin(s.BorderColor(s.Palette.Accent)), s.Dynamic(func() s.Attr {
					if p.placement.Get() == "right" {
						return s.Of(s.Width(s.Fill), s.Grow(0), s.NoShrink(true))
					}
					return s.Of(s.Width(280), s.Grow(0), s.MinWidth(120))
				})).Children(func() {
					icon("search", 14).Style(s.TextColor(s.Palette.TextMuted))
					p.input = ui.TextInputBase(p.query).Placeholder(locales.FilterClipboard()).OnSubmit(func() { p.useSelected(false) }).Label(locales.SearchHistory()).AutoFocus().Style(s.Grow(1), s.MinWidth(0), s.FontSize(12)).FocusRing(false)
					p.input.OnKey(func(ev ui.KeyEvent) bool {
						if ev.Mods == 0 && p.query.Peek() == "" {
							switch ev.Key {
							case ui.KeyLeft, ui.KeyUp:
								p.move(-1)
								return true
							case ui.KeyRight, ui.KeyDown:
								p.move(1)
								return true
							}
						}
						return false
					})
				})
			})
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Height(0)).Children(func() {
			ui.ScrollView().Style(s.Grow(1), s.Gap(clipCardGap), s.Padding(12, 18), s.Background(designMuted), s.Dynamic(func() s.Attr {
				if p.compact.Get() || p.placement.Get() == "right" {
					return s.Of(s.Overflow(s.Scroll), s.Direction(s.Vertical), s.Align(s.Stretch))
				}
				return s.Of(s.Overflow(s.ScrollX), s.Direction(s.Horizontal), s.Align(s.Start))
			})).TrackScroll(p.scroll).Children(func() {
				ui.Show(p.compact, func() { ui.For(p.filtered, func(e clipEntry) string { return e.ID }, p.compactRow) })
				ui.Show(func() bool { return !p.compact.Get() }, func() { ui.For(p.filtered, func(e clipEntry) string { return e.ID }, p.card) })
			})
			ui.Show(func() bool { return len(p.filtered.Get()) == 0 }, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(44), s.Left(24), s.Right(24), s.Align(s.Center), s.Gap(10)).Children(func() {
					icon("clipboard", 28).Style(s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string {
						if p.query.Get() != "" || p.source.Get() != "" || p.kind.Get() != "" {
							return locales.NoHistoryMatches()
						}
						if p.scope.Get() == "favorites" {
							return locales.FavoritesEmpty()
						}
						return locales.ClipboardEmpty()
					}).Style(s.FontSize(15), s.FontWeight(500))
					ui.Text(func() string {
						if p.scope.Get() == "favorites" {
							return locales.FavoritesHint()
						}
						return locales.CaptureHint()
					}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		ui.Divider()
		ui.Row().Style(s.Padding(6, 18), s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Height(34)).Children(func() {
			ui.Text(func() string {
				if p.store.loadErr != nil {
					return locales.StoreBlocked()
				}
				if p.saveFailed.Get() {
					return locales.SaveBlocked()
				}
				if p.paused.Get() {
					return locales.CapturePaused()
				}
				if msg := p.status.Get(); msg != "" {
					return msg
				}
				return locales.PasteHint()
			}).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Show(p.undoable, func() { actionButton("arrow-left", locales.UndoDelete(), false, p.undo).Style(s.Height(26)) })
			ui.Show(func() bool { return !p.canPaste.Get() }, func() {
				iconButton("shield", locales.EnablePaste(), func() { p.enablePaste() }).Style(s.Width(24), s.Height(24))
			})
			ui.Show(func() bool { return p.placement.Get() != "right" }, func() {
				ui.Text(func() string {
					if p.compact.Get() {
						return "↑ ↓"
					}
					return "← →"
				}).Style(mutedText())
				hint(locales.Select())
				keyCap("↵")
				hint(locales.Paste())
			})
			keyCap("esc")
		})
		ui.Show(func() bool { return p.preview.Get() != "" }, p.previewPane)
	})
}

func (p *clipboardPanel) filterTab(value, label, glyph string) {
	ui.ButtonBase().Label(label).OnClick(func() { p.scope.Set(value) }).Style(s.Height(30), s.Padding(0, 11), s.Gap(6), s.Radius(7), s.FontSize(12), s.NoShrink(true), s.Dynamic(func() s.Attr {
		if p.scope.Get() == value {
			return s.Of(s.Background(designAccentSoft), s.TextColor(designAccentInk))
		}
		return s.Of(s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(designMuted)))
	})).Children(func() {
		if glyph == "star" {
			icon("star", 14)
		} else {
			icon(glyph, 14)
		}
		ui.Text(label)
		if value == "favorites" {
			ui.Text(func() string {
				n := 0
				for _, e := range p.entries.Get() {
					if e.Favorite {
						n++
					}
				}
				return fmt.Sprint(n)
			}).Style(s.FontSize(10))
		}
	})
}

func sameEntries(a, b []clipEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].CreatedAt != b[i].CreatedAt || a[i].Favorite != b[i].Favorite || a[i].Source != b[i].Source || a[i].SourcePath != b[i].SourcePath {
			return false
		}
	}
	return true
}

func (p *clipboardPanel) isFavorite(id string) bool {
	for _, e := range p.entries.Get() {
		if e.ID == id {
			return e.Favorite
		}
	}
	return false
}

func (p *clipboardPanel) toggleFavorite(id string) {
	if err := p.store.toggleFavorite(id); err != nil {
		p.status.Set(err.Error())
		return
	}
	p.status.Set("")
	p.refresh()
}

func (p *clipboardPanel) sourceIcon(e clipEntry) *ui.Bitmap {
	if e.SourcePath == "" {
		return nil
	}
	if b, ok := p.sourceIcons[e.SourcePath]; ok {
		return b
	}
	var bitmap *ui.Bitmap
	if data, err := mygo.Shell.FileIcon(e.SourcePath, 80); err == nil {
		bitmap, _ = ui.DecodeBitmap(data)
	}
	if len(p.sourceIcons) >= 96 {
		clear(p.sourceIcons)
	}
	p.sourceIcons[e.SourcePath] = bitmap
	return bitmap
}

func (p *clipboardPanel) card(e clipEntry) {
	ui.Box().Style(s.Height(clipCardHeight), s.NoShrink(true), s.Dynamic(func() s.Attr {
		if p.placement.Get() == "right" {
			return s.Width(s.Fill)
		}
		return s.Width(clipCardWidth)
	})).Children(func() {
		doubleClick := false
		card := ui.ButtonBase().Label(func() string { return locales.CardLabel(e.kindLabel(), e.displayTitle()) }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(11), s.Background(s.Palette.Surface), s.BorderWidth(2), s.Padding(0), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			if p.chosen.Get() == e.ID {
				return s.BorderColor(s.Palette.Accent)
			}
			return s.Of(s.BorderColor(s.Palette.Border), s.Hover(s.BorderColor(s.Palette.TextMuted)))
		})).OnClick(func() {
			p.chosen.Set(e.ID)
			if doubleClick {
				doubleClick = false
				p.useSelected(false)
			}
		})
		card.OnPointer(func(ev ui.PointerEvent) {
			if ev.Button == 0 && ev.Kind == ui.PointerPress {
				doubleClick = ev.Clicks == 2
			} else if ev.Kind == ui.PointerCancel {
				doubleClick = false
			}
		})
		card.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods == 0 && ev.Key == ui.KeySpace {
				p.chosen.Set(e.ID)
				p.useSelected(false)
				return true
			}
			return false
		})
		card.OnFocus(func(focused bool) {
			if focused {
				p.chosen.Set(e.ID)
			}
		})
		card.ContextMenu(func(m *ui.Menu) { p.entryMenu(m, e) })
		card.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Row().Style(s.Height(52), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Background(designMuted), s.TextColor(designAccentInk)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() { icon(kindIcon(e.Kind), 15); ui.Text(e.kindLabel).Style(s.FontSize(14), s.FontWeight(600)) })
						ui.Text(func() string { return relativeTime(e.CreatedAt, p.clock.Get()) }).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					})
					if bitmap := p.sourceIcon(e); bitmap != nil {
						ui.Image(bitmap).Style(s.Width(28), s.Height(28), s.NoShrink(true)).Label(e.sourceLabel)
					} else {
						ui.Avatar(e.sourceLabel(), nil).Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(designAccentSoft), s.TextColor(designAccentInk))
					}
				})
				ui.Box().Style(s.Grow(1), s.Height(0), s.Padding(12), s.Overflow(s.Clip)).Children(func() {
					if e.Kind == "图片" {
						clipImage(e, 440, 260)
					} else if e.Kind == "文件" {
						ui.Column().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							icon("file", 44).Style(s.TextColor(designAccentInk))
							ui.Text(shortText(e.Title, 60)).Style(s.FontSize(12), s.FontWeight(500), s.LineHeight(1.35))
							ui.Text(truncateRunes(e.Text, 100)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.3))
						})
					} else {
						ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
							if e.Kind == "链接" {
								ui.Text(shortText(e.Title, 50)).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(designAccentInk))
							}
							preview := e.Text
							if preview == "" {
								preview = e.displayTitle()
							}
							ui.Spans(func() []ui.Span {
								return matchSpans(truncateRunes(preview, 320), strings.ToLower(strings.TrimSpace(p.query.Get())))
							}).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.Text))
						})
					}
				})
				ui.Divider()
				ui.Row().Style(s.Height(35), s.Padding(0, 12, 0, 10), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(e.sourceLabel).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					ui.Text(entryDetail(e)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.MarginRight(28))
				})
			})
		})
		// Sibling overlay, not a nested button: starring never activates a card
		// or contributes to its double-click sequence.
		ui.ButtonBase().Label(func() string {
			if p.isFavorite(e.ID) {
				return locales.UnfavoritePrefix() + e.displayTitle()
			}
			return locales.FavoritePrefix() + e.displayTitle()
		}).Tooltip(locales.ToggleFavorite()).OnClick(func() { p.toggleFavorite(e.ID) }).Style(s.Position(s.Absolute), s.Bottom(5), s.Right(7), s.Width(27), s.Height(27), s.Radius(6), s.Hover(s.Background(designAccentSoft)), s.Dynamic(func() s.Attr {
			if p.isFavorite(e.ID) {
				return s.Of(s.TextColor(designAccentInk), s.Background(designAccentSoft))
			}
			return s.Of(s.TextColor(s.Palette.TextMuted), s.Background(s.Transparent))
		})).Children(func() { icon("star", 16) })
	})
}
