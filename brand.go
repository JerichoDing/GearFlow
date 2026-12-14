package main

import (
	"bytes"
	_ "embed"
	"image/color"
	"image/png"
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/brand/logo.svg
var brandSVG []byte

//go:embed assets/brand/app-icon.svg
var brandAppSVG []byte

var brandAppGlyph = ui.MustParseSVG(brandAppSVG)
var brandGlyph = ui.MustParseSVG(brandSVG)

// The same vector is used by the sidebar, app bundle and menu bar.
//
//go:generate go run ./cmd/brandassets
func brandMark(size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size*.24), s.Background(s.Hex("#202123")), s.TextColor(s.Hex("#ffffff")), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Icon(brandGlyph).Style(s.Width(size*.56), s.Height(size*.56), s.FontSize(size*.56))
	})
}

func trayIcon() []byte {
	glyph := brandAppGlyph
	ink := color.NRGBA{A: 255}
	if runtime.GOOS == "darwin" {
		glyph = brandGlyph
	}
	var b bytes.Buffer
	_ = png.Encode(&b, glyph.Image(36, 36, ink))
	return b.Bytes()
}
