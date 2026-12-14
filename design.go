package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared tokens keep the app's content identical across native platforms.
// The desktop still controls light/dark appearance and high-contrast preferences.
var (
	designMuted      = s.LightDark(s.Hex("#fafafa"), s.Hex("#141416"))
	designAccentSoft = s.LightDark(s.Hex("#e8f0ff"), s.Hex("#203554"))
	designAccentInk  = s.LightDark(s.Hex("#164da4"), s.Hex("#f4f4f5"))
	designLight      = makeDesignTheme(false)
	designDark       = makeDesignTheme(true)
)

func makeDesignTheme(dark bool) *ui.Theme {
	t := *ui.LightTheme()
	if dark {
		t = *ui.DarkTheme()
	}
	t.Radius, t.FontSize, t.Spacing = 8, 13, 4
	if dark {
		t.Background, t.Surface = s.Hex("#18181b"), s.Hex("#1f1f23")
		t.SurfaceHover, t.SurfacePressed = s.Hex("#27272a"), s.Hex("#3f3f46")
		t.Border, t.BorderStrong = s.Hex("#333339"), s.Hex("#71717a")
		t.Text, t.TextMuted = s.Hex("#fafafa"), s.Hex("#a1a1aa")
		t.Accent, t.AccentHover, t.AccentPressed = s.Hex("#9bc2ff"), s.Hex("#bcdaff"), s.Hex("#88b0ef")
		t.AccentText = s.Hex("#18181b")
		t.Selection = s.Hex("#3e3e42")
	} else {
		t.Background, t.Surface = s.Hex("#ffffff"), s.Hex("#ffffff")
		t.SurfaceHover, t.SurfacePressed = s.Hex("#f4f4f5"), s.Hex("#e4e4e7")
		t.Border, t.BorderStrong = s.Hex("#e4e4e7"), s.Hex("#a1a1aa")
		t.Text, t.TextMuted = s.Hex("#18181b"), s.Hex("#71717a")
		t.Accent, t.AccentHover, t.AccentPressed = s.Hex("#2055b2"), s.Hex("#164da4"), s.Hex("#103970")
		t.AccentText = s.Hex("#ffffff")
		t.Selection = s.Hex("#e7e7e9")
	}
	t.Focus = t.Accent
	t.InactiveAccent = t.Accent
	t.FocusRingWidth, t.FocusRingOffset = 2, 2
	return &t
}

func applyDesignTheme() {
	c := ui.Current()
	ui.Effect(func() {
		prefs := c.Preferences()
		prefs.Accent = s.Color{} // Keep a consistent brand accent on every platform.
		c.SetThemes(designLight.WithPreferences(prefs), designDark.WithPreferences(prefs))
	})
}

func designCard() s.Attr {
	return s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Padding(18), s.Gap(14))
}

// All action icons use the same 24-unit, 1.8-stroke visual language.
var designIcons = func() map[string]*ui.SVG {
	paths := map[string]string{
		"refresh":       `<path d="M20 10a8 8 0 1 0-1 6M20 4v6h-6"/>`,
		"search":        `<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 4.5 4.5"/>`,
		"clipboard":     `<rect x="8" y="3" width="8" height="4" rx="1.5"/><path d="M8 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2M8 12h8M8 16h5"/>`,
		"settings":      `<path d="m9 3-.6 2.3-2 .9-2.1-.6L2 9.5l1.6 1.7v1.6L2 14.5l2.3 3.9 2.1-.6 2 .9L9 21h6l.6-2.3 2-.9 2.1.6 2.3-3.9-1.6-1.7v-1.6L22 9.5l-2.3-3.9-2.1.6-2-.9L15 3z"/><circle cx="12" cy="12" r="3"/>`,
		"chat":          `<path d="M21 11.5a8.5 8.5 0 0 1-8.5 8.5H4l-2 2V11.5A8.5 8.5 0 0 1 10.5 3h2a8.5 8.5 0 0 1 8.5 8.5ZM7 9h9M7 13h6"/>`,
		"sparkles":      `<path d="m12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5zM20 2v4M18 4h4"/>`,
		"plus":          `<path d="M12 5v14M5 12h14"/>`,
		"star":          `<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2-5.6-3-5.6 3 1.1-6.2L3 9.6l6.2-.9L12 3Z"/>`,
		"send":          `<path d="m22 2-7 20-4-9-9-4 20-7ZM11 13 22 2"/>`,
		"stop":          `<rect x="6" y="6" width="12" height="12" rx="2"/>`,
		"trash":         `<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7"/>`,
		"edit":          `<path d="m16 3 5 5L8 21H3v-5L16 3ZM13 6l5 5"/>`,
		"copy":          `<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>`,
		"arrow-left":    `<path d="M20 12H4m7-7-7 7 7 7"/>`,
		"arrow-right":   `<path d="M4 12h16m-7-7 7 7-7 7"/>`,
		"check":         `<path d="m5 12 4 4L19 6"/>`,
		"close":         `<path d="m6 6 12 12M6 18 18 6"/>`,
		"shield":        `<path d="m12 3 8 3v6c0 5-8 9-8 9s-8-4-8-9V6l8-3Z"/><path d="m8 12 3 3 5-6"/>`,
		"key":           `<circle cx="8" cy="15" r="5"/><path d="m12 11 9-9M17 6l3 3M19 4l3 3"/>`,
		"link":          `<path d="m10 13 4-4M8 16l-1 1a4 4 0 0 1-6-6l5-5a4 4 0 0 1 6 0M16 8l1-1a4 4 0 0 1 6 6l-5 5a4 4 0 0 1-6 0"/>`,
		"folder":        `<path d="M3 7V5a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/>`,
		"external":      `<path d="M14 3h7v7M21 3 10 14M10 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-5"/>`,
		"keyboard":      `<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 12h.01M10 12h.01M14 12h.01M18 12h.01M7 16h10"/>`,
		"lock":          `<rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V6a4 4 0 0 1 8 0v4M12 14v3"/>`,
		"sliders":       `<path d="M4 3v4m0 4v10M12 3v10m0 4v4M20 3v3m0 4v11M1 7h6v4H1zM9 13h6v4H9zM17 6h6v4h-6z"/>`,
		"file":          `<path d="M14 2H5a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V9l-7-7ZM14 2v7h7M7 13h10M7 17h7"/>`,
		"image":         `<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8" cy="8" r="1.5"/><path d="m21 15-5-5L5 21"/>`,
		"text":          `<path d="M4 5h16M12 5v15M8 20h8M4 5v3M20 5v3"/>`,
		"chevron-right": `<path d="m9 5 7 7-7 7"/>`,
		"chevron-down":  `<path d="m5 9 7 7 7-7"/>`,
		"info":          `<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/>`,
		"globe":         `<circle cx="12" cy="12" r="9"/><ellipse cx="12" cy="12" rx="4" ry="9"/><path d="M3 12h18"/>`,
	}
	icons := make(map[string]*ui.SVG, len(paths))
	for name, path := range paths {
		icons[name] = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + path + `</svg>`))
	}
	return icons
}()

func icon(name string, size float32) ui.Element {
	glyph := designIcons[name]
	if glyph == nil {
		glyph = designIcons["info"]
	}
	return ui.Icon(glyph).Style(s.FontSize(size), s.Width(size), s.Height(size), s.NoShrink(true))
}

func iconButton(name, label string, fn func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).OnClick(fn).
		Style(s.Width(32), s.Height(32), s.Radius(7), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)), s.Pressed(s.Background(s.Palette.SurfacePressed))).
		Children(func() { icon(name, 16) })
}

func actionButton(name, label string, primary bool, fn func()) ui.Element {
	st := s.Of(s.Height(34), s.Padding(0, 12), s.Gap(7), s.Radius(8), s.FontSize(12), s.FontWeight(500), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	if primary {
		st = s.Of(st, s.BorderColor(s.Transparent), s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	}
	return ui.ButtonBase().Label(label).OnClick(fn).Style(st).Children(func() {
		if name != "" {
			icon(name, 15)
		}
		ui.Text(label).Style(s.SingleLine(true))
	})
}

func mutedText() s.Attr { return s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) }
