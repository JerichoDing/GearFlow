// Command brandassets builds native app artwork from one editable SVG mark.
package main

import (
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate() error {
	dir := "assets/brand"
	mark, err := os.ReadFile(filepath.Join(dir, "logo.svg"))
	if err != nil {
		return err
	}
	source := string(mark)
	start, end := strings.Index(source, ">"), strings.LastIndex(source, "</svg>")
	if start < 0 || end <= start {
		return fmt.Errorf("invalid logo SVG")
	}
	body := strings.ReplaceAll(source[start+1:end], "currentColor", "#ffffff")
	app := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024"><rect x="56" y="56" width="912" height="912" rx="210" fill="#202123"/><g transform="translate(260 260) scale(6.3)">` + body + `</g></svg>`
	if err := os.WriteFile(filepath.Join(dir, "app-icon.svg"), []byte(app+"\n"), 0644); err != nil {
		return err
	}
	for _, asset := range []struct {
		name, svg string
		size      int
	}{
		{"app-icon.png", app, 1024},
		{"logo.png", source, 512},
		{"tray-preview.png", source, 36},
	} {
		svg, err := ui.ParseSVG([]byte(asset.svg))
		if err != nil {
			return err
		}
		if unsupported := svg.Unsupported(); len(unsupported) > 0 {
			return fmt.Errorf("unsupported SVG features: %v", unsupported)
		}
		f, err := os.Create(filepath.Join(dir, asset.name))
		if err != nil {
			return err
		}
		err = png.Encode(f, svg.Image(asset.size, asset.size, color.NRGBA{R: 32, G: 33, B: 35, A: 255}))
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	fmt.Println("Generated app icon and logo assets in assets/brand")
	return nil
}
