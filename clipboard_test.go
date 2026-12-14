package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func sampleEntries(t *testing.T) []clipEntry {
	t.Helper()
	now := time.Now()
	texts := []struct{ source, text string }{{"备忘录", "把灵感留在手边。\n\n让应用搜索更轻，\n让每一次复制都有迹可循。"}, {"Safari", "https://developer.apple.com/design/human-interface-guidelines"}, {"终端", "go run .\n\n⌘ ⌘  搜索应用\n⌘ ⇧ V  剪切板"}}
	var entries []clipEntry
	for i, fixture := range texts {
		e, err := entryFromData(transfer.TextData(fixture.text), fixture.source, now.Add(-time.Duration(i+1)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	img := image.NewRGBA(image.Rect(0, 0, 480, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 480; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(100 + x/5), uint8(145 + y/5), 210, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	e, err := entryFromData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, b.Bytes()))), "预览", now.Add(-8*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	entries = append(entries[:1], append([]clipEntry{e}, entries[1:]...)...)
	fileData, err := transfer.FileData(filepath.Join(t.TempDir(), "Documents", "Design Notes.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := entryFromData(fileData, "访达", now.Add(-12*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return append(entries, file)
}

func TestClipboardKeyboardAndRestore(t *testing.T) {
	store, err := openHistory("")
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	store.entries = sampleEntries(t)
	p := newClipboardPanel(store)
	p.canPaste.Set(true)
	p.target = nativeTarget{PID: 123, Name: "Previous App", Editable: true}
	writes, pastes := 0, 0
	var copied transfer.Data
	p.write = func(d transfer.Data) error { writes++; copied = d; return nil }
	p.paste = func(target nativeTarget) error {
		pastes++
		if target.PID != 123 {
			t.Fatal("paste target changed")
		}
		return nil
	}
	p.postPaste = func(fn func()) { fn() }
	tt := ui.NewTester(p.view, 1100, clipboardHeight)
	defer tt.Close()
	if !tt.Focused("搜索历史记录") {
		t.Fatal("clipboard search should be focused")
	}
	tt.Key(0, ui.KeyRight)
	if p.chosen.Peek() != store.entries[1].ID {
		t.Fatal("right arrow did not select next card")
	}
	want, _ := store.entries[1].data().Read(transfer.PNG)
	tt.Key(0, ui.KeyEnter)
	if writes != 1 || pastes != 1 {
		t.Fatalf("writes=%d pastes=%d", writes, pastes)
	}
	got, _ := copied.Read(transfer.PNG)
	if !bytes.Equal(got, want) {
		t.Fatal("image changed during restore")
	}
	tt.Type("Safari")
	if len(p.filtered.Peek()) != 1 || p.filtered.Peek()[0].Source != "Safari" {
		t.Fatal("history filtering failed")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked state: %v", u)
	}
}

func TestClipboardDoubleClickUsesAndPromotes(t *testing.T) {
	store, _ := openHistory("")
	defer store.close()
	store.entries = sampleEntries(t)
	selected := store.entries[1]
	p := newClipboardPanel(store)
	p.target = nativeTarget{PID: 123, Editable: true}
	p.canPaste.Set(true)
	writes, pastes := 0, 0
	p.write = func(d transfer.Data) error { writes++; return nil }
	p.paste = func(nativeTarget) error { pastes++; return nil }
	p.postPaste = func(fn func()) { fn() }
	tt := ui.NewTester(p.view, 1100, clipboardHeight)
	defer tt.Close()
	label := selected.Kind + "：" + selected.Title
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if writes != 0 || pastes != 0 || p.chosen.Peek() != selected.ID {
		t.Fatalf("single click must only select: writes=%d pastes=%d", writes, pastes)
	}
	bounds, ok := tt.Find(label)
	if !ok {
		t.Fatal("selected card not found")
	}
	tt.ClickCount(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2}, 2)
	if writes != 1 || pastes != 1 {
		t.Fatalf("double click: writes=%d pastes=%d", writes, pastes)
	}
	if store.entries[0].ID != selected.ID || !store.entries[0].CreatedAt.After(selected.CreatedAt) {
		t.Fatal("used entry was not promoted to latest history")
	}
	if len(store.entries) != 5 {
		t.Fatal("promotion duplicated a history entry")
	}
}

func TestClipboardFallbackAndWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		name                                          string
		editable, permission, autoPaste, writeFailure bool
	}{
		{"no input focus", false, true, true, false},
		{"no paste permission", true, false, true, false},
		{"automatic paste off", true, true, false, false},
		{"clipboard write failed", true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, _ := openHistory("")
			defer store.close()
			store.entries = sampleEntries(t)
			first, selected := store.entries[0], store.entries[1]
			p := newClipboardPanel(store)
			p.target = nativeTarget{PID: 123, Editable: tc.editable}
			p.canPaste.Set(tc.permission)
			p.autoPaste = tc.autoPaste
			writes, pastes := 0, 0
			p.write = func(d transfer.Data) error {
				writes++
				if tc.writeFailure {
					return errors.New("test write failure")
				}
				got, _ := d.Read(transfer.PNG)
				want, _ := selected.data().Read(transfer.PNG)
				if !bytes.Equal(got, want) {
					t.Fatal("fallback changed clipboard data")
				}
				return nil
			}
			p.paste = func(nativeTarget) error { pastes++; return nil }
			p.postPaste = func(fn func()) { fn() }
			tt := ui.NewTester(p.view, 1100, clipboardHeight)
			defer tt.Close()
			tt.Key(0, ui.KeyRight)
			tt.Key(0, ui.KeyEnter)
			if writes != 1 || pastes != 0 {
				t.Fatalf("writes=%d pastes=%d", writes, pastes)
			}
			if tc.writeFailure {
				if store.entries[0].ID != first.ID || p.animation != 0 {
					t.Fatal("failed copy changed history or hid the drawer")
				}
			} else if store.entries[0].ID != selected.ID || p.animation == 0 {
				t.Fatal("fallback must promote content and dismiss the drawer for manual paste")
			}
		})
	}
}

func TestClipboardCancelsStalePaste(t *testing.T) {
	store, _ := openHistory("")
	defer store.close()
	store.entries = sampleEntries(t)
	p := newClipboardPanel(store)
	releases := 0
	newTarget := func() nativeTarget {
		return nativeTarget{PID: 123, Editable: true, focus: &nativePasteFocus{dispose: func() { releases++ }}}
	}
	p.target = newTarget()
	p.canPaste.Set(true)
	p.write = func(transfer.Data) error { return nil }
	pastes := 0
	p.paste = func(nativeTarget) error { pastes++; return nil }
	var pending func()
	p.postPaste = func(fn func()) { pending = fn }
	tt := ui.NewTester(p.view, 1100, clipboardHeight)
	defer tt.Close()
	tt.Key(0, ui.KeyEnter)
	if pending == nil {
		t.Fatal("paste was not scheduled")
	}
	if releases != 0 {
		t.Fatal("drawer hide released focus before scheduled paste")
	}
	p.cancelPendingPaste() // Reopening the drawer invalidates a pending paste.
	pending()
	if pastes != 0 || releases != 1 {
		t.Fatalf("stale paste must only release its captured focus: pastes=%d releases=%d", pastes, releases)
	}
	p.target = newTarget() // The next show captures a new focus lease.
	tt.Key(0, ui.KeyEnter)
	p.hide() // A redundant blur after hiding must not cancel confirmed paste.
	pending()
	if pastes != 1 || releases != 2 {
		t.Fatalf("confirmed paste did not complete and release once: pastes=%d releases=%d", pastes, releases)
	}
	p.target = newTarget()
	p.hide()
	p.hide()
	if releases != 3 {
		t.Fatal("canceling the drawer must release captured focus exactly once")
	}
}

func TestDrawerStaysInsideActiveDisplay(t *testing.T) {
	for _, area := range []mygo.Rectangle{{X: 0, Y: 24, Width: 1440, Height: 820}, {X: -1920, Y: 0, Width: 1920, Height: 1080}, {X: 100, Y: -900, Width: 1000, Height: 700}, {Width: 3840, Height: 1600}} {
		x, y, w, h := drawerBounds(area)
		if x < area.X || y < area.Y || x+w > area.X+area.Width || y+h > area.Y+area.Height {
			t.Fatalf("drawer outside display: %v", area)
		}
		if y+h != area.Y+area.Height || x != area.X || w != area.Width {
			t.Fatal("bottom drawer must span the full workarea width and touch its bottom edge")
		}
		x, y, w, h = drawerLayoutBounds(area, "right")
		if x+w != area.X+area.Width || y != area.Y || h != area.Height || w != min(clipboardRightWidth, area.Width) {
			t.Fatalf("right drawer must span the full workarea height: %d,%d %dx%d", x, y, w, h)
		}
	}
}

func TestViewPreviews(t *testing.T) {
	dir := os.Getenv("GEARSYS_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set GEARSYS_PREVIEW_DIR to export native UI previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		l := newLauncher()
		l.iconOf = func(mygo.InstalledApp) *ui.Bitmap { return nil }
		tt := ui.NewTesterWith(l.view, width, height, ui.TesterOptions{Dark: dark})
		l.apps.Set([]mygo.InstalledApp{{Name: "Safari", Path: "/Applications/Safari.app"}, {Name: "照片", ID: "com.apple.Photos", Path: "/System/Applications/Photos.app"}, {Name: "备忘录", Path: "/System/Applications/Notes.app"}, {Name: "Visual Studio Code", Path: "/Applications/Visual Studio Code.app"}, {Name: "终端", Path: "/System/Applications/Utilities/Terminal.app"}})
		tt.Frame()
		savePreview(t, tt, filepath.Join(dir, "search-"+mode+".png"))
		tt.Close()
		store, _ := openHistory("")
		store.entries = sampleEntries(t)
		store.entries[0].Favorite = true

		p := newClipboardPanel(store)
		p.canPaste.Set(true)
		ct := ui.NewTesterWith(p.view, 1200, clipboardHeight, ui.TesterOptions{Dark: dark})
		savePreview(t, ct, filepath.Join(dir, "clipboard-"+mode+".png"))
		ct.Close()
		p = newClipboardPanel(store)
		p.setPlacement("right")
		p.canPaste.Set(true)
		rt := ui.NewTesterWith(p.view, clipboardRightWidth, 900, ui.TesterOptions{Dark: dark})
		savePreview(t, rt, filepath.Join(dir, "clipboard-right-"+mode+".png"))
		rt.Close()
		store.close()
	}
}

func TestClipboardFavoritesFilterDoesNotActivateCard(t *testing.T) {
	store, _ := openHistory("")
	defer store.close()
	store.entries = sampleEntries(t)
	selected := store.entries[1]
	p := newClipboardPanel(store)
	writes := 0
	p.write = func(transfer.Data) error { writes++; return nil }
	tt := ui.NewTester(p.view, 1100, clipboardHeight)
	defer tt.Close()
	if err := tt.Click("收藏：" + selected.Title); err != nil {
		t.Fatal(err)
	}
	if writes != 0 || !p.isFavorite(selected.ID) {
		t.Fatal("favorite control must only favorite, never activate/copy")
	}
	if err := tt.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	if got := p.filtered.Peek(); len(got) != 1 || got[0].ID != selected.ID {
		t.Fatalf("favorite filter: %+v", got)
	}
	if err := tt.Click("取消收藏：" + selected.Title); err != nil {
		t.Fatal(err)
	}
	if len(p.filtered.Peek()) != 0 || !tt.HasText("把常用内容收藏在这里") || writes != 0 {
		t.Fatal("unfavoriting must update favorites without writing clipboard")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked state: %v", u)
	}
}

func TestClipboardLayoutSwitchReflowsCards(t *testing.T) {
	store, _ := openHistory("")
	defer store.close()
	store.entries = sampleEntries(t)
	p := newClipboardPanel(store)
	tt := ui.NewTester(p.view, 1100, clipboardHeight)
	defer tt.Close()
	label := func(i int) string { return store.entries[i].Kind + "：" + store.entries[i].Title }
	first, ok := tt.Find(label(0))
	if !ok {
		t.Fatal("first card missing")
	}
	second, ok := tt.Find(label(1))
	if !ok || second.X <= first.X {
		t.Fatal("bottom cards are not horizontal")
	}
	p.setPlacement("right")
	tt.Resize(clipboardRightWidth, 900)
	tt.Frame()
	first, ok = tt.Find(label(0))
	if !ok {
		t.Fatal("first right card missing")
	}
	second, ok = tt.Find(label(1))
	if !ok || second.Y <= first.Y || second.X != first.X {
		t.Fatalf("right cards are not vertical: first=%v second=%v", first, second)
	}
	if first.X < 0 || first.X+first.W > clipboardRightWidth || first.W <= clipCardWidth {
		t.Fatalf("right card did not fill drawer: %v", first)
	}
	search, ok := tt.Find("搜索历史记录")
	if !ok || search.X < 0 || search.X+search.W > clipboardRightWidth {
		t.Fatalf("search overflows right drawer: %v", search)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked state: %v", u)
	}
}
func savePreview(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	tt.SetScale(2)
	tt.Frame()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
