package main

import (
	"context"
	"errors"
	"math"
	"mygo-demo/locales"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type messageRow struct {
	Index   int
	Message ChatMessage
}
type aiPanel struct {
	drafts              map[string]string
	draftPath           string
	timer               *time.Timer
	partial, modelLabel *ui.Signal[string]
	failure             *liveText
	mode                *ui.Signal[replyMode]
	configured          *ui.Signal[bool]
	scroll              *ui.ScrollState

	dispatch             func(func())
	readKey              func(string) ([]byte, error)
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
	p.dispatch = func(fn func()) { p.window.Update(fn) }
	p.readKey = func(base string) ([]byte, error) { return credentialStore().Get(aiSecretKey(base)) }
	p.failure = newLiveText()
	p.mode = ui.NewSignal(replyMode{})
	p.configured = ui.NewSignal(a.settings.AIModel != "" && a.settings.AIBaseURL != "")
	p.initDrafts()
	return p
}
func (p *aiPanel) show() {
	if p.window == nil {
		p.window = mygo.NewWindow(mygo.WindowOptions{Title: "GearFlow AI", Width: 940, Height: 660, MinWidth: 820, MinHeight: 640, Content: ui.View(p.view)})
		p.window.OnHide(p.saveDrafts)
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
	p.failure.Set("")
	p.partial.Set("")
	p.generation++
	if p.cancel != nil {
		if v, ok := p.store.Get(p.current); ok {
			p.messages.Set(v.Messages)
		}
		p.cancel()
		p.cancel = nil
	}
	p.busy.Set(false)
	p.pending.Set("")
	p.decision = nil
}
func (p *aiPanel) refresh() { p.sessions.Set(p.store.List()) }
func (p *aiPanel) selectSession(id string) {
	if id == p.current {
		return
	}
	p.stop()
	p.remember()
	p.switchTo(id)
	p.saveDrafts()
}
func (p *aiPanel) newSession() {
	p.stop()
	v, err := p.store.New("")
	if err != nil {
		p.status.Show(err.Error)
		return
	}
	p.remember()
	if p.current == "" {
		p.drafts[v.ID] = p.draft.Peek()
		delete(p.drafts, "")
	}
	p.switchTo(v.ID)
	p.refresh()
	p.saveDrafts()
}
func (p *aiPanel) view() {
	applyDesignTheme()
	ui.Watch(p.draft.Get, func(string, string) { p.deferDraft() })
	scroll := ui.NewScrollState()
	p.scroll = scroll
	ui.Watch(scroll.MaxY, func(now, old float32) {
		if scroll.Y() >= old-32 {
			scroll.ScrollTo(0, now)
		}
	})
	if p.selected == nil {
		p.selected = ui.NewSignal(p.current)
	}
	ui.Watch(p.selected.Get, func(string, string) { scroll.ScrollTo(0, math.MaxFloat32) })
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		p.sidebar()
		ui.Column().Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Padding(10, 22), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {

				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.TextInputBase(p.title).Placeholder(locales.NewChatTitle()).OnSubmit(p.rename).Label(locales.ChatTitle()).Style(s.FontSize(15), s.FontWeight(600), s.Padding(3, 0))
					ui.ButtonBase().Label(locales.ConfigureAI).Tooltip(locales.ConfigureAI).OnClick(p.app.showAISettings).Style(s.Gap(5), s.Align(s.Center), s.Justify(s.Start), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(designAccentInk))).Children(func() {
						ui.Text(p.modelLabel).Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
						icon("sliders", 12)
					})
				})
				ui.Show(func() bool { return !p.deleteArmed.Get() }, func() {
					ui.Show(func() bool { return p.selected.Get() != "" }, func() {
						ui.ButtonBase().Label(func() string {
							if p.pinned() {
								return locales.UnpinItem()
							}
							return locales.PinItem()
						}).Tooltip(func() string {
							if p.pinned() {
								return locales.UnpinItem()
							}
							return locales.PinItem()
						}).OnClick(func() { p.pin(p.current) }).Style(s.Width(32), s.Height(32), s.Radius(6), s.Dynamic(func() s.Attr {
							if p.pinned() {
								return s.Of(s.Background(designAccentSoft), s.TextColor(designAccentInk))
							}
							return s.Of(s.TextColor(s.Palette.TextMuted))
						})).Children(func() { icon("star", 16) })
					})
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
			ui.ScrollView().TrackScroll(scroll).Style(s.Grow(1), s.Height(0)).Children(func() {
				ui.Column().Style(s.Gap(18), s.Padding(18, 24)).Children(func() {
					ui.Show(func() bool { return len(p.messages.Get()) == 0 }, p.emptyState)
					ui.For(func() []messageRow {
						var rows []messageRow
						for i, m := range p.messages.Get() {
							rows = append(rows, messageRow{i, m})
						}
						return rows
					}, func(row messageRow) int { return row.Index }, p.message)
					ui.Show(func() bool { return p.busy.Get() && p.pending.Get() == "" }, func() {
						ui.Column().Style(s.Gap(6)).Children(func() {
							p.assistantHeader(locales.Assistant(), "sparkles", nil)
							ui.Show(func() bool { return p.partial.Get() == "" }, func() { ui.Text(locales.WaitingReply).Style(mutedText()) })
							ui.Show(func() bool { return p.partial.Get() != "" }, func() { markdown.Stream(p.partial, false, &markdown.Options{WrapCode: true}) })
						})
					})
				})
			})
			ui.Column().Style(s.Padding(6, 22, 14, 22), s.Gap(8), s.NoShrink(true)).Children(func() {
				p.replyControls()
				ui.Show(func() bool { return p.pending.Get() != "" }, p.confirmation)
				ui.Show(func() bool { return p.status.Get() != "" && !p.busy.Get() }, func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						icon("info", 14).Style(s.TextColor(s.Palette.TextMuted))
						ui.Text(p.status.Get).Style(mutedText(), s.Grow(1), s.MinWidth(0), s.MaxLines(2)).TooltipTruncated()
					})
				})
				p.composer()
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
			ui.TextInputBase(p.filter).Placeholder(locales.ChatSearch()).Label(locales.FindChats()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12)).FocusRing(false)
		})
		ui.Column().Style(s.Grow(1), s.Height(0), s.Gap(8)).Children(func() {
			ui.Text(locales.RecentChats()).Style(s.Padding(0, 8), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.ScrollView().Style(s.Grow(1), s.Height(0)).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.For(p.sessions, func(v ChatSession) string { return v.ID }, func(v ChatSession) {
						ui.Show(func() bool {
							ok, _ := chatMatch(v, p.filter.Get())
							return ok
						}, func() {
							ui.ButtonBase().Label(func() string { return displayedChatTitle(v) }).Tooltip(func() string { return displayedChatTitle(v) }).Selected(func() bool { return p.selected.Get() == v.ID }).Style(s.Width(s.Fill), s.Padding(10, 9), s.Gap(8), s.Justify(s.Start), s.Radius(7), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(designAccentSoft), s.TextColor(designAccentInk)), s.Dynamic(func() s.Attr {
								if p.selected.Get() == v.ID {
									return s.Of(s.Background(designAccentSoft), s.TextColor(designAccentInk))
								}
								return s.Of(s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted))
							})).OnClick(func() { p.selectSession(v.ID) }).Children(func() {
								if v.Pinned {
									icon("star", 14)
								} else {
									icon("chat", 14)
								}
								ui.Text(func() string { return displayedChatTitle(v) }).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						})
					})
					ui.Show(func() bool {
						if p.filter.Get() == "" || len(p.sessions.Get()) == 0 {
							return false
						}
						for _, v := range p.sessions.Get() {
							if ok, _ := chatMatch(v, p.filter.Get()); ok {
								return false
							}
						}
						return true
					}, func() { ui.Text(locales.NoMatchingChats).Style(mutedText(), s.Padding(10)) })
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
	ui.Show(p.configured, p.suggestions)
	ui.Show(func() bool { return !p.configured.Get() }, p.setup)
}
func (p *aiPanel) setup() {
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
	ui.Column().Style(designCard(), s.Padding(10, 12), s.Gap(6), s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
		p.input = ui.TextAreaBase(p.draft).Placeholder(locales.AskPlaceholder()).Lines(1, 6).Label(locales.AiMessage()).AutoFocus().Style(s.FontSize(14), s.Padding(3), s.MinWidth(0)).FocusRing(false)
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
			icon("keyboard", 14).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(locales.NewLineHint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Show(p.busy, func() {
				actionButton("stop", locales.StopGenerating(), false, func() { p.stop(); p.status.Show(locales.Stopped); p.input.Focus() })
			})
			ui.Show(func() bool { return !p.busy.Get() }, func() {
				keyCap(shortcutDisplay("CmdOrCtrl+Enter"))
				actionButton("send", locales.Send(), true, p.send).Disabled(func() bool { return strings.TrimSpace(p.draft.Get()) == "" }).Tooltip(locales.SendShortcut() + shortcutDisplay("CmdOrCtrl+Enter"))
			})
		})
	})
	ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		icon("lock", 11).Style(s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.ChatPrivacy).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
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
	p.status.Set("")
	delete(p.drafts, p.current)
	p.current = ""
	p.draft.Set(p.drafts[""])
	p.saveDrafts()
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
	// Re-sending the same unanswered text must not append a duplicate turn.
	if n := len(session.Messages); n > 0 && session.Messages[n-1].Role == "user" && session.Messages[n-1].Content == text {
		session.Messages = session.Messages[:n-1]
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
	p.saveDrafts()
	p.startRequest(session, cfg, false)
}
func (p *aiPanel) startRequest(session ChatSession, cfg appSettings, retry bool) {
	p.partial.Set("")
	p.busy.Set(true)
	p.status.Set("")
	p.failure.Set("")
	p.input.Focus()
	if p.scroll != nil {
		p.scroll.ScrollTo(0, math.MaxFloat32)
	}
	mode := p.mode.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.generation++
	gen := p.generation
	locale := mygo.App.Locale()
	go func() {
		defer cancel()
		key, e := p.readKey(cfg.AIBaseURL)
		if errors.Is(e, mygo.ErrSecretNotFound) {
			e = nil
		}
		if e != nil {
			p.finish(gen, session, messageError(locales.CredentialAccessError), retry)
			return
		}
		var defs []AIToolDefinition
		if cfg.LocalTools && !retry && !mode.noTools {
			defs = localToolDefinitions()
		}
		hooks := aiConversationHooks{
			locale: locale,
			request: func(ctx context.Context, messages []ChatMessage, tools []AIToolDefinition) (ChatMessage, error) {
				before := mode
				reply, err := mode.request(ctx, AIConfig{BaseURL: cfg.AIBaseURL, Model: cfg.AIModel, APIKey: string(key)}, messages, tools, func(text string) {
					p.dispatch(func() {
						if gen == p.generation && p.current == session.ID && p.busy.Peek() {
							p.partial.Set(text)
						}
					})
				})
				if err == nil && before != mode {
					learned := mode
					p.dispatch(func() {
						active := p.app.settings
						if gen == p.generation && active.AIModel == cfg.AIModel && active.AIBaseURL == cfg.AIBaseURL && active.LocalTools == cfg.LocalTools {
							p.mode.Set(learned)
						}
					})
				}
				return reply, err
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
				p.dispatch(func() {
					if p.generation == gen && ctx.Err() == nil {
						p.pending.Show(change.Summary)
						p.decision = decision
						p.status.Set("")
					}
				})
				return applyAfterAIConfirmation(ctx, decision, change.Apply)
			},
			progress: func(snapshot ChatSession) error {
				done := make(chan error, 1)
				p.dispatch(func() {
					saved, err := saveConversationProgress(p.store, snapshot)
					if saved {
						p.refresh()
						if p.current == snapshot.ID && p.generation == gen {
							p.partial.Set("")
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
					p.dispatch(func() {
						if p.generation == gen && ctx.Err() == nil {
							p.app.permissions.Show("files")
						}
					})
				}
			},
		}
		completed, err := runAIConversation(ctx, session, defs, hooks)
		p.finish(gen, completed, err, retry)
	}()
}
func (p *aiPanel) finish(gen uint64, session ChatSession, err error, retry bool) {
	p.dispatch(func() {
		if p.app.quitting {
			return
		}
		var saved bool
		var saveErr error
		if retry {
			if gen != p.generation {
				return
			}
			if current, ok := p.store.Get(session.ID); ok {
				if err != nil {
					session = current
				} else {
					session.Title = current.Title
					session.Pinned = current.Pinned
					saveErr = p.store.Upsert(session)
					saved = saveErr == nil
				}
			}
		} else {
			if gen != p.generation && (len(session.Messages) == 0 || session.Messages[len(session.Messages)-1].Role != "tool") {
				return
			}
			saved, saveErr = saveConversationProgress(p.store, session)
		}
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
		p.partial.Set("")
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
			p.failure.Show(err.Error)
		}
		// A storage failure must not hide a tool's actual result from the user.
		p.messages.Set(session.Messages)
	})
}

func (p *aiPanel) pinned() bool {
	id := p.selected.Get()
	for _, v := range p.sessions.Get() {
		if v.ID == id {
			return v.Pinned
		}
	}
	return false
}
