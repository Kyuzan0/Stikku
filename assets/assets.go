// Package assets holds the app's icons. They are drawn for it, as SVGs; the
// PNGs are made of those with
//
//	go run ./tools/assets
package assets

import (
	"embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var icons embed.FS

// The icons of the tray, by state.
var (
	//go:embed tray/idle.png
	TrayIdle []byte
	//go:embed tray/on.png
	TrayOn []byte
	//go:embed tray/low.png
	TrayLow []byte
)

// Icon returns an icon of the folder icons, by name. It panics if there is
// none: call it as the app starts.
func Icon(name string) *ui.SVG {
	b, err := icons.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(fmt.Sprint("assets: ", err))
	}
	return ui.MustParseSVG(b)
}
