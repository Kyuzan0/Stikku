// Command assets makes the PNGs of the app and tray icons of their SVGs.
// Run it in the root of the project after changing one.
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	log.SetFlags(0)
	render("assets/app/icon.svg", "resources/icon.png", 1024)
	for _, n := range []string{"idle", "on", "low"} {
		render("assets/tray/"+n+".svg", "assets/tray/"+n+".png", 32)
	}
}

func render(from, to string, size int) {
	b, err := os.ReadFile(from)
	if err != nil {
		log.Fatal(err)
	}
	svg, err := ui.ParseSVG(b)
	if err != nil {
		log.Fatal(from, ": ", err)
	}
	// Frames are opaque: what shows through is told by drawing on black
	// and on white.
	on := func(bg s.Color) *image.RGBA {
		return ui.RenderDraw(size, size, 1, func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, bg, 0)
			p.Image(svg, r, ui.Contain)
		})
	}
	black, white := on(s.RGB(0, 0, 0)), on(s.RGB(255, 255, 255))
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			k, w := black.RGBAAt(x, y), white.RGBAAt(x, y)
			a := 255 - max(int(w.R)-int(k.R), int(w.G)-int(k.G), int(w.B)-int(k.B), 0)
			if a == 0 {
				continue
			}
			c := func(v uint8) uint8 { return uint8(min(int(v)*255/a, 255)) }
			out.SetNRGBA(x, y, color.NRGBA{R: c(k.R), G: c(k.G), B: c(k.B), A: uint8(a)})
		}
	}
	f, err := os.Create(to)
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, out); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	log.Println(to)
}
