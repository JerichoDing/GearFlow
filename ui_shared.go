package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func materialRoot() {
	applyDesignTheme()
	ui.Current().Root().Style(s.Background(s.Palette.Background))
}
func hint(text string) {
	ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MarginRight(8))
}
func keyCap(text string) {
	ui.Text(text).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Padding(3, 6), s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(designMuted), s.NoShrink(true))
}
