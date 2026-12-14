package main

import (
	"context"
	"errors"
	"mygo-demo/locales"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type messageRow struct {
	Index   int
	Message ChatMessage
}
type aiPanel struct {
	app                  *application
	window               *mygo.Window
	store                *ChatStore
	sessions             *ui.Signal[[]ChatSession]
	messages             *ui.Signal[[]ChatMessage]
	draft, filter, title *ui.Signal[string]
	status               *liveText
	busy, deleteArmed    *ui.Signal[bool]
	pending              *liveText
	selected             *ui.Signal[string]
	decision             chan bool
	cancel               context.CancelFunc
	generation           uint64
	current              string
	input                ui.Element
}

func newAIPanel(a *application) *aiPanel {
	store, err := OpenChatStore(configPath("ai-history.json"))
	p := &aiPanel{app: a, store: store, sessions: ui.NewSignalFunc(store.List(), func(a, b []ChatSession) bool { return false }), messages: ui.NewSignalFunc([]ChatMessage(nil), func(a, b []ChatMessage) bool { return false }), draft: ui.NewSignal(""), filter: ui.NewSignal(""), title: ui.NewSignal(""), status: newLiveText(), busy: ui.NewSignal(false), deleteArmed: ui.NewSignal(false), pending: newLiveText()}
	if err != nil {
		p.status.Show(func() string { return locales.ChatHistoryRead() + err.Error() })
	}
	if rows := store.List(); len(rows) > 0 {
		p.selectSession(rows[0].ID)
	}
	return p
}
func (p *aiPanel) show() {
	if p.window == nil {
		p.window = mygo.NewWindow(mygo.WindowOptions{Title: "GearFlow AI", Width: 940, Height: 660, MinWidth: 820, MinHeight: 640, Content: ui.View(p.view)})
		p.window.OnClose(func(e *mygo.CloseEvent) {
			if !p.app.quitting {
				e.PreventDefault()
				p.window.Hide()
			}
		})
	}
	p.window.Show()
	p.window.Focus()
	p.input.Focus()
}
func (p *aiPanel) stop() {
	p.generation++
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.busy.Set(false)
	p.pending.Set("")
	p.decision = nil
}
func (p *aiPanel) refresh() { p.sessions.Set(p.store.List()) }
func (p *aiPanel) selectSession(id string) {
	p.stop()
	v, ok := p.store.Get(id)
	if !ok {
		return
	}
	p.current = id
	if p.selected != nil {
		p.selected.Set(id)
	}
	p.title.Set(editableChatTitle(v))
	p.messages.Set(v.Messages)
	p.draft.Set("")
	p.deleteArmed.Set(false)
}
func (p *aiPanel) newSession() {
	p.stop()
	v, e := p.store.New("")
	if e != nil {
		p.status.Show(e.Error)
		return
	}
	p.current = v.ID
	if p.selected != nil {
		p.selected.Set(v.ID)
	}
	p.title.Set(editableChatTitle(v))
	p.messages.Set(nil)
	p.draft.Set("")
	p.refresh()
	p.deleteArmed.Set(false)
}
func (p *aiPanel) view() {
	applyDesignTheme()
	if p.selected == nil {
		p.selected = ui.NewSignal(p.current)
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		p.sidebar()
		ui.Column().Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Padding(16, 24), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				icon("chat", 18).Style(s.TextColor(s.Palette.TextMuted))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.TextInputBase(p.title).Placeholder(locales.NewChatTitle()).OnSubmit(p.rename).Label(locales.ChatTitle()).Style(s.FontSize(15), s.FontWeight(600), s.Padding(3, 0))
					ui.Text(locales.Assistant()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Show(func() bool { return !p.deleteArmed.Get() }, func() {
					iconButton("edit", locales.SaveChatTitle(), p.rename).Disabled(func() bool { return p.selected.Get() == "" })
					iconButton("trash", locales.DeleteChat(), func() { p.deleteArmed.Set(true) }).Disabled(func() bool { return p.selected.Get() == "" })
				})
				ui.Show(p.deleteArmed, func() {
					ui.Text(locales.ConfirmDeleteChat()).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					iconButton("close", locales.CancelDelete(), func() { p.deleteArmed.Set(false) })
					actionButton("trash", locales.DeleteConfirmed(), false, p.deleteSession).Style(s.TextColor(s.Palette.Danger))
				})
			})
			ui.Divider()
			ui.ScrollView().Style(s.Grow(1), s.Height(0)).Children(func() {
				ui.Column().Style(s.Gap(16), s.Padding(24)).Children(func() {
					ui.Show(func() bool { return len(p.messages.Get()) == 0 }, p.emptyState)
					ui.For(func() []messageRow {
						var rows []messageRow
						for i, m := range p.messages.Get() {
							rows = append(rows, messageRow{i, m})
						}
						return rows
					}, func(row messageRow) int { return row.Index }, func(row messageRow) { p.message(row.Message) })
				})
			})
			ui.Column().Style(s.Padding(0, 24, 18, 24), s.Gap(12), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return p.pending.Get() != "" }, p.confirmation)
				ui.Show(func() bool { return p.status.Get() != "" }, func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						icon("info", 13).Style(s.TextColor(s.Palette.TextMuted))
						ui.Text(p.status.Get).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					})
				})
				p.composer()
				ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					icon("lock", 11).Style(s.TextColor(s.Palette.TextMuted))
					ui.Text(locales.ChatPrivacy()).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})
}

func editableChatTitle(session ChatSession) string {
	if len(session.Messages) == 0 && session.Title == "新会话" {
		return ""
	}
	return session.Title
}

func displayedChatTitle(session ChatSession) string {
	if title := editableChatTitle(session); title != "" {
		return title
	}
	return locales.NewChatTitle()
}

func (p *aiPanel) sidebar() {
	ui.Column().Style(s.Height(s.Fill), s.Width(222), s.NoShrink(true), s.Padding(20, 14, 14, 14), s.Gap(18), s.Background(designMuted), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center), s.Padding(0, 6)).Children(func() {
			brandMark(30)
			ui.Text("GearFlow AI").Style(s.FontSize(17), s.FontWeight(600), s.Grow(1))
		})
		actionButton("plus", locales.NewChat(), false, p.newSession).Style(s.Width(s.Fill))
		ui.Row().Style(s.Padding(7, 9), s.Gap(6), s.Align(s.Center), s.Radius(7), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
			icon("search", 14).Style(s.TextColor(s.Palette.TextMuted))
			ui.TextInputBase(p.filter).Placeholder(locales.SearchChats()).Label(locales.FindChats()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12)).FocusRing(false)
		})
		ui.Column().Style(s.Grow(1), s.Height(0), s.Gap(8)).Children(func() {
			ui.Text(locales.RecentChats()).Style(s.Padding(0, 8), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.ScrollView().Style(s.Grow(1), s.Height(0)).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.For(p.sessions, func(v ChatSession) string { return v.ID }, func(v ChatSession) {
						ui.Show(func() bool {
							return strings.Contains(strings.ToLower(displayedChatTitle(v)), strings.ToLower(p.filter.Get()))
						}, func() {
							ui.ButtonBase().Label(func() string { return displayedChatTitle(v) }).Tooltip(func() string { return displayedChatTitle(v) }).Selected(func() bool { return p.selected.Get() == v.ID }).Style(s.Width(s.Fill), s.Padding(10, 9), s.Gap(8), s.Justify(s.Start), s.Radius(7), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(designAccentSoft), s.TextColor(designAccentInk)), s.Dynamic(func() s.Attr {
								if p.selected.Get() == v.ID {
									return s.Of(s.Background(designAccentSoft), s.TextColor(designAccentInk))
								}
								return s.Of(s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted))
							})).OnClick(func() { p.selectSession(v.ID) }).Children(func() {
								icon("chat", 14)
								ui.Text(func() string { return displayedChatTitle(v) }).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						})
					})
					ui.Show(func() bool { return len(p.sessions.Get()) == 0 }, func() {
						ui.Text(locales.EmptyChatList()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(12, 8))
					})
				})
			})
		})
		ui.Divider()
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			actionButton("arrow-left", locales.SearchTab(), false, func() { p.window.Hide(); p.app.showSearch() }).Style(s.Grow(1), s.BorderWidth(0), s.Background(s.Transparent)).Tooltip(locales.BackToSearch())
			iconButton("settings", locales.Settings(), p.app.showSettings)
		})
	})
}

func (p *aiPanel) emptyState() {
	ui.Column().Style(s.Align(s.Center), s.Gap(12), s.Padding(42, 20, 30, 20)).Children(func() {
		brandMark(52)
		ui.Text(locales.Welcome()).Style(s.FontSize(25), s.FontWeight(600))
		ui.Text(locales.Slogan()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		detail := locales.ChatSetup()
		if runtime.GOOS == "darwin" {
			detail = locales.ChatSetupMac()
		}
		ui.Text(detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		actionButton("sliders", locales.ConfigureAI(), false, p.app.showAISettings).Style(s.MarginTop(8))
	})
}

func (p *aiPanel) message(m ChatMessage) {
	label, glyph := locales.Assistant(), "sparkles"
	if m.Role == "user" {
		label, glyph = locales.You(), "chat"
	} else if m.Role == "tool" {
		label, glyph = locales.LocalResults(), "sliders"
	}
	card := ui.Column().Style(designCard(), s.Padding(14, 16), s.Gap(8))
	if m.Role == "user" {
		card.Style(s.Background(designAccentSoft), s.BorderColor(s.Transparent))
	}
	card.Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			icon(glyph, 14).Style(s.TextColor(designAccentInk))
			ui.Text(label).Style(s.Grow(1), s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
			iconButton("copy", locales.CopyMessage(), func() {
				_ = mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(m.Content)))))
			}).Style(s.Width(26), s.Height(26))
		})
		content := m.Content
		if content == "" && len(m.ToolCalls) > 0 {
			content = locales.ReadingSettings()
		}
		ui.Text(content).Style(s.FontSize(14), s.LineHeight(1.6))
	})
}

func (p *aiPanel) confirmation() {
	ui.Column().Style(designCard(), s.Padding(14), s.Gap(10), s.BorderColor(s.Palette.Warning)).Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			icon("shield", 16).Style(s.TextColor(s.Palette.Warning))
			ui.Text(locales.ConfirmChange()).Style(s.FontSize(13), s.FontWeight(600))
		})
		ui.ScrollView().Style(s.MaxHeight(150)).Children(func() { ui.Text(p.pending.Get).Style(s.FontSize(12), s.LineHeight(1.5)) })
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			actionButton("close", locales.CancelChange(), false, func() { p.answer(false) })
			actionButton("check", locales.ApplyChange(), true, func() { p.answer(true) })
		})
	})
}

func (p *aiPanel) composer() {
	ui.Column().Style(designCard(), s.Padding(12), s.Gap(8), s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
		p.input = ui.TextAreaBase(p.draft).Placeholder(locales.AskPlaceholder()).Lines(2, 4).Label(locales.AiMessage()).AutoFocus().Style(s.FontSize(14), s.Padding(3), s.MinWidth(0)).FocusRing(false)
		p.input.OnKey(func(e ui.KeyEvent) bool {
			if e.Key == ui.KeyEnter && e.Mods == ui.Cmd {
				p.send()
				return true
			}
			if e.Key == ui.KeyTab && e.Mods == ui.Shift {
				p.window.Hide()
				p.app.showSearch()
				return true
			}
			return false
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("sparkles", 14).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text("GearFlow AI").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			keyCap(shortcutDisplay("CmdOrCtrl+Enter"))
			ui.Show(p.busy, func() {
				iconButton("stop", locales.StopGenerating(), func() { p.stop(); p.status.Show(locales.Stopped) }).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			})
			actionButton("send", locales.Send(), true, p.send).Disabled(func() bool { return p.busy.Get() || strings.TrimSpace(p.draft.Get()) == "" }).Tooltip(locales.SendShortcut() + shortcutDisplay("CmdOrCtrl+Enter"))
		})
	})
}

func (p *aiPanel) rename() {
	if p.current == "" {
		return
	}
	if e := p.store.Rename(p.current, p.title.Peek()); e != nil {
		p.status.Show(e.Error)
	}
	p.refresh()
}
func (p *aiPanel) deleteSession() {
	if p.current == "" || !p.deleteArmed.Peek() {
		return
	}
	p.stop()
	if e := p.store.Delete(p.current); e != nil {
		p.status.Show(e.Error)
		return
	}
	p.current = ""
	if p.selected != nil {
		p.selected.Set("")
	}
	p.messages.Set(nil)
	p.title.Set("")
	p.deleteArmed.Set(false)
	p.refresh()
}
func (p *aiPanel) answer(ok bool) {
	if p.decision != nil {
		select {
		case p.decision <- ok:
		default:
		}
		p.decision = nil
		p.pending.Set("")
	}
}
func (p *aiPanel) send() {
	if p.busy.Peek() {
		return
	}
	text := strings.TrimSpace(p.draft.Peek())
	if text == "" {
		return
	}
	cfg := p.app.settings
	if cfg.AIModel == "" || cfg.AIBaseURL == "" {
		p.status.Show(locales.ConfigureModelFirst)
		p.app.showAISettings()
		return
	}
	if _, err := aiEndpoint(cfg.AIBaseURL); err != nil {
		p.status.Show(err.Error)
		return
	}
	if p.current == "" {
		p.newSession()
		if p.current == "" {
			return
		}
	}
	session, ok := p.store.Get(p.current)
	if !ok {
		p.status.Show(locales.ChatDeleted)
		return
	}
	session.Messages = closePendingToolCalls(session.Messages)
	session.Messages = append(session.Messages, ChatMessage{Role: "user", Content: text})
	if e := p.store.Upsert(session); e != nil {
		p.status.Show(e.Error)
		return
	}
	session, _ = p.store.Get(session.ID)
	p.messages.Set(session.Messages)
	p.title.Set(editableChatTitle(session))
	p.refresh()
	p.draft.Set("")
	p.busy.Set(true)
	p.status.Show(locales.Requesting)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.generation++
	gen := p.generation
	locale := mygo.App.Locale()
	go func() {
		defer cancel()
		key, e := credentialStore().Get(aiSecretKey(cfg.AIBaseURL))
		if errors.Is(e, mygo.ErrSecretNotFound) {
			e = nil
		}
		if e != nil {
			p.finish(gen, session, messageError(locales.CredentialAccessError))
			return
		}
		var defs []AIToolDefinition
		if cfg.LocalTools {
			defs = localToolDefinitions()
		}
		hooks := aiConversationHooks{
			locale: locale,
			request: func(ctx context.Context, messages []ChatMessage, tools []AIToolDefinition) (ChatMessage, error) {
				return requestAI(ctx, AIConfig{BaseURL: cfg.AIBaseURL, Model: cfg.AIModel, APIKey: string(key)}, messages, tools)
			},
			read: func(ctx context.Context, call AIToolCall) (string, error) {
				return inspectLocalTool(ctx, call.Name, call.Arguments)
			},
			write: func(ctx context.Context, call AIToolCall) (string, error) {
				change, err := prepareLocalChange(ctx, call.Name, call.Arguments)
				if err != nil {
					return "", err
				}
				decision := make(chan bool, 1)
				p.window.Update(func() {
					if p.generation == gen && ctx.Err() == nil {
						p.pending.Show(change.Summary)
						p.decision = decision
						p.status.Show(locales.WaitingForApproval)
					}
				})
				return applyAfterAIConfirmation(ctx, decision, change.Apply)
			},
			progress: func(snapshot ChatSession) error {
				done := make(chan error, 1)
				p.window.Update(func() {
					saved, err := saveConversationProgress(p.store, snapshot)
					if saved {
						p.refresh()
						if p.current == snapshot.ID && p.generation == gen {
							p.messages.Set(snapshot.Messages)
						}
					}
					done <- err
				})
				select {
				case <-ctx.Done():
					return ctx.Err()
				case err := <-done:
					return err
				}
			},
			toolError: func(err error) {
				var pe *PermissionRequiredError
				if errors.As(err, &pe) {
					p.window.Update(func() {
						if p.generation == gen && ctx.Err() == nil {
							p.app.permissions.Show("files")
						}
					})
				}
			},
		}
		completed, err := runAIConversation(ctx, session, defs, hooks)
		p.finish(gen, completed, err)
	}()
}
func (p *aiPanel) finish(gen uint64, session ChatSession, err error) {
	p.window.Update(func() {
		saved, saveErr := saveConversationProgress(p.store, session)
		if saved {
			p.refresh()
		}
		if gen != p.generation {
			// The user may have stopped or switched chats. Keep any completed tool
			// results, but do not replace a newer request or another chat's UI.
			if saved && p.current == session.ID && !p.busy.Peek() {
				p.messages.Set(session.Messages)
			}
			return
		}
		p.busy.Set(false)
		p.pending.Set("")
		p.decision = nil
		if p.cancel != nil {
			p.cancel()
			p.cancel = nil
		}
		if saveErr != nil {
			p.status.Show(func() string { return locales.HistorySaveError() + saveErr.Error() })
		} else if errors.Is(err, context.Canceled) {
			p.status.Show(locales.StoppedWithResults)
		} else if err != nil {
			p.status.Show(func() string { return locales.RequestFailed() + err.Error() })
		} else {
			at := time.Now().Format("15:04")
			p.status.Show(func() string { return locales.CompletedAt() + at })
		}
		// A storage failure must not hide a tool's actual result from the user.
		p.messages.Set(session.Messages)
	})
}
