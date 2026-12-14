package main

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"mygo-demo/locales"
)

func (p *aiPanel) suggestions() {
	ui.Column().Style(s.Align(s.Center), s.Gap(12), s.Padding(60, 8, 20, 8)).Children(func() {
		icon("sparkles", 32).Style(s.TextColor(designAccentInk))
		ui.Text(locales.ChatReady).Style(s.FontSize(22), s.FontWeight(600))
		ui.Text(locales.ChatReadyHint).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Show(func() bool { return p.draft.Get() == "" }, func() {
			ui.Row().Style(s.Gap(8), s.MarginTop(8)).Children(func() {
				for _, item := range []struct {
					icon          string
					label, prompt func() string
				}{
					{"file", locales.IdeaSummary, locales.PromptSummary},
					{"globe", locales.IdeaTranslate, locales.PromptTranslate},
					{"edit", locales.IdeaRewrite, locales.PromptRewrite},
				} {
					actionButton(item.icon, item.label(), false, func() { p.draft.Set(item.prompt()); p.input.Focus() })
				}
			})
		})
	})
}

func (p *aiPanel) copyButton(text string) {
	copied := ui.NewSignal(false)
	ui.ButtonBase().Label(locales.CopyMessage).Tooltip(locales.CopyMessage).Style(s.Width(28), s.Height(28), s.Radius(6), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
		if mygo.Clipboard.Write(transfer.TextData(text)) != nil {
			p.status.Show(locales.CopyFailed)
			return
		}
		copied.Set(true)
		time.AfterFunc(1500*time.Millisecond, func() { p.dispatch(func() { copied.Set(false) }) })
	}).Children(func() {
		ui.Show(copied, func() { icon("check", 15).Style(s.TextColor(designAccentInk)) })
		ui.Show(func() bool { return !copied.Get() }, func() { icon("copy", 15) })
	})
}

func (p *aiPanel) assistantHeader(label, glyph string, actions func()) {
	ui.Row().Style(s.Height(28), s.Gap(7), s.Align(s.Center)).Children(func() {
		icon(glyph, 16).Style(s.TextColor(designAccentInk))
		ui.Text(label).Style(s.Grow(1), s.FontSize(12), s.FontWeight(600), s.TextColor(designAccentInk))
		if actions != nil {
			actions()
		}
	})
}

func (p *aiPanel) message(row messageRow) {
	m := row.Message
	if m.Role == "user" {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			p.copyButton(m.Content)
			ui.Box().Label(locales.You).Style(s.MaxWidth(s.Percent(84)), s.Padding(9, 14), s.Background(designAccentSoft), s.Radius(14)).Children(func() {
				ui.Text(m.Content).Style(s.FontSize(14), s.LineHeight(1.5))
			})
		})
		return
	}
	label, glyph := locales.Assistant(), "sparkles"
	if m.Role == "tool" {
		label, glyph = locales.LocalResults(), "sliders"
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		p.assistantHeader(label, glyph, func() {
			if m.Content != "" {
				p.copyButton(m.Content)
			}
		})
		if m.Content == "" && len(m.ToolCalls) > 0 {
			ui.Text(locales.ReadingSettings).Style(mutedText())
		} else if m.Role == "assistant" {
			markdown.View(m.Content, &markdown.Options{WrapCode: true})
		} else {
			ui.Text(m.Content).Style(s.FontSize(13), s.LineHeight(1.5), s.Padding(10), s.Radius(8), s.Background(designMuted))
		}
		if m.Role == "assistant" && len(m.ToolCalls) == 0 {
			ui.Show(func() bool { return row.Index == len(p.messages.Get())-1 && !p.busy.Get() && p.failure.Get() == "" }, func() {
				ui.Row().Children(func() {
					actionButton("refresh", locales.Regenerate(), false, p.retry).Style(s.Height(28), s.Padding(0, 6), s.BorderWidth(0), s.TextColor(s.Palette.TextMuted))
				})
			})
		}
	})
}

func (p *aiPanel) replyControls() {
	ui.Show(func() bool { return p.scroll.MaxY()-p.scroll.Y() > 56 }, func() {
		ui.Row().Style(s.Justify(s.Center)).Children(func() {
			actionButton("chevron-down", locales.JumpLatest(), false, func() { p.scroll.ScrollTo(0, math.MaxFloat32) }).Style(s.Height(28))
		})
	})
	ui.Show(func() bool { return p.failure.Get() != "" }, func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(10, 12), s.Background(s.LightDark(s.Hex("#fff3f1"), s.Hex("#321f22"))), s.Radius(10)).Children(func() {
			icon("info", 17).Style(s.TextColor(s.Palette.Danger))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(locales.ReplyFailed).Style(s.FontSize(13), s.FontWeight(600))
				ui.Text(p.failure.Get).Style(s.FontSize(12), s.LineHeight(1.4), s.MaxLines(3)).TooltipTruncated()
			})
			iconButton("settings", locales.ConfigureAI(), p.app.showAISettings)
			actionButton("refresh", locales.TryAgain(), true, p.retry)
		})
	})
	ui.Show(func() bool {
		rows := p.messages.Get()
		return len(rows) > 0 && rows[len(rows)-1].Role != "assistant" && !p.busy.Get() && p.failure.Get() == ""
	}, func() {
		ui.Row().Style(s.Justify(s.End)).Children(func() { actionButton("refresh", locales.TryAgain(), false, p.retry).Style(s.Height(29)) })
	})
	ui.Show(func() bool { return p.mode.Get() != (replyMode{}) && p.failure.Get() == "" }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			icon("info", 13).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(func() string {
				if p.mode.Get().noTools {
					return locales.ChatOnlyMode()
				}
				return locales.NoStreamMode()
			}).Style(mutedText())
		})
	})
}
