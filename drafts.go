package main

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

type draftFile struct {
	Current string
	Text    map[string]string
}

func readDrafts(path string) (draftFile, error) {
	empty := draftFile{Text: map[string]string{}}
	b, err := readBounded(path, maxChatHistoryBytes)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	var file draftFile
	if err != nil || json.Unmarshal(b, &file) != nil || file.Text == nil {
		return empty, messageError(locales.DraftError)
	}
	return file, nil
}
func modelSummary(v appSettings) string {
	name := providerName(normalizedSettings(v).AIProvider)
	if v.AIModel != "" {
		name += " · " + v.AIModel
	}
	return name
}
func (p *aiPanel) initDrafts() {
	p.partial = ui.NewSignal("")
	p.modelLabel = ui.NewSignal(modelSummary(p.app.settings))
	p.draftPath = configPath("drafts.json")
	d, err := readDrafts(p.draftPath)
	if err != nil {
		p.app.protect(p.draftPath, locales.DraftsFile, func(path string) error { _, e := readDrafts(path); return e })
		p.draftPath = ""
	}
	p.drafts = d.Text
	p.draft.Set(d.Text[""])
	if _, ok := p.store.Get(d.Current); ok {
		p.switchTo(d.Current)
	} else if rows := p.store.List(); len(rows) > 0 && p.draft.Peek() == "" {
		p.switchTo(rows[0].ID)
	}
}
func (p *aiPanel) remember() {
	if p.draft.Peek() == "" {
		delete(p.drafts, p.current)
	} else {
		p.drafts[p.current] = p.draft.Peek()
	}
}
func (p *aiPanel) saveDrafts() { p.flushDrafts() }

func (p *aiPanel) flushDrafts() bool {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.remember()
	if p.draftPath == "" || p.store.loadErr != nil {
		return len(p.drafts) == 0
	}
	b, err := json.Marshal(draftFile{Current: p.current, Text: p.drafts})
	if err != nil || len(b) > maxChatHistoryBytes || persist(p.draftPath, b) != nil {
		incident("draft_save")
		p.status.Show(locales.DraftError)
		return false
	}
	return true
}
func (p *aiPanel) deferDraft() {
	if p.window == nil {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(450*time.Millisecond, func() {
		p.window.Update(func() {
			if !p.app.quitting {
				p.saveDrafts()
			}
		})
	})
}
func (p *aiPanel) switchTo(id string) {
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
	p.draft.Set(p.drafts[id])
	p.deleteArmed.Set(false)
	p.status.Set("")
}
func (p *aiPanel) pin(id string) {
	v, ok := p.store.Get(id)
	if !ok {
		return
	}
	v.Pinned = !v.Pinned
	if err := p.store.Upsert(v); err != nil {
		p.status.Show(err.Error)
		return
	}
	p.refresh()
}
func (a *application) addDraft(text string) {
	p := a.ai
	if old := p.draft.Peek(); old != "" {
		text = old + "\n\n" + text
	}
	p.draft.Set(text)
	p.status.Show(locales.DraftReady)
	p.saveDrafts()
	a.showAI()
}
func (p *aiPanel) retry() {
	if p.busy.Peek() {
		return
	}
	v, ok := p.store.Get(p.current)
	if !ok || len(v.Messages) == 0 {
		return
	}
	cfg := p.app.settings
	if cfg.AIModel == "" || cfg.AIBaseURL == "" {
		p.app.showAISettings()
		return
	}
	v.Messages = closePendingToolCalls(v.Messages)
	last := v.Messages[len(v.Messages)-1]
	if last.Role == "assistant" && len(last.ToolCalls) == 0 {
		// Preserve the original response until its replacement succeeds.
		v.Messages = v.Messages[:len(v.Messages)-1]
		p.messages.Set(v.Messages)
	}
	p.startRequest(v, cfg, true)
}
