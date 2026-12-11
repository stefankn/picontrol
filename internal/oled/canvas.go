// Package oled draws the OLED's pages: 128×64 pictures with lit and dark
// pixels, built from text, icons and bars.
package oled

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The canvas size, the same as the panel's.
const (
	Width  = 128
	Height = 64
)

// icon is a square of lit and dark pixels.
type icon struct {
	size int
	px   []bool // row by row
}

// mustIcon reads rows of '#' (lit) and '.' (dark).
func mustIcon(rows ...string) icon {
	ic := icon{size: len(rows)}
	for i, r := range rows {
		if len(r) != len(rows) {
			panic(fmt.Sprintf("icon row %d is %d wide, want %d", i, len(r), len(rows)))
		}
		for _, c := range r {
			ic.px = append(ic.px, c == '#')
		}
	}
	return ic
}

// canvas is one page being drawn. Text is drawn with grey edges, which
// finish turns into lit or dark pixels.
type canvas struct{ img *image.Gray }

func newCanvas() canvas {
	return canvas{image.NewGray(image.Rect(0, 0, Width, Height))}
}

var lit = color.Gray{Y: 255}

func (c canvas) icon(x, y int, ic icon) {
	for i, on := range ic.px {
		if on {
			c.img.SetGray(x+i%ic.size, y+i/ic.size, lit)
		}
	}
}

// fillRect lights the rectangle with corners (x, y) and (x+w-1, y+h-1).
func (c canvas) fillRect(x, y, w, h int) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			c.img.SetGray(xx, yy, lit)
		}
	}
}

// bar draws an outlined bar w×h, filled to percent.
func (c canvas) bar(x, y, w, h int, percent float64) {
	c.fillRect(x, y, w, 1)
	c.fillRect(x, y+h-1, w, 1)
	c.fillRect(x, y, 1, h)
	c.fillRect(x+w-1, y, 1, h)
	fill := int(float64(w-2)*min(max(percent, 0), 100)/100 + 0.5)
	c.fillRect(x+1, y+1, fill, h-2)
}

// text draws s with the top of its capital letters at y.
func (c canvas) text(x, y, size int, s string) {
	f := face(size)
	d := font.Drawer{Dst: c.img, Src: image.White, Face: f}
	capTop := f.Metrics().CapHeight.Ceil()
	d.Dot = fixed.P(x, y+capTop)
	d.DrawString(s)
}

// textWidth returns the width of s in pixels.
func textWidth(size int, s string) int {
	return font.MeasureString(face(size), s).Ceil()
}

// litFrom is the grey from which a text pixel is lit. Below half
// brightness, so that thin strokes at 10–14 px stay whole.
const litFrom = 80

// finish turns grey into lit or dark.
func (c canvas) finish() *image.Gray {
	for i, v := range c.img.Pix {
		if v >= litFrom {
			c.img.Pix[i] = 255
		} else {
			c.img.Pix[i] = 0
		}
	}
	return c.img
}

var (
	faceMu sync.Mutex
	faces  = map[int]font.Face{}
	goFont *opentype.Font
)

// face returns the font at size pixels: Go Medium (BSD licence), hinted so
// that stems land on whole pixels.
func face(size int) font.Face {
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faces[size]; ok {
		return f
	}
	if goFont == nil {
		var err error
		if goFont, err = opentype.Parse(gomedium.TTF); err != nil {
			panic(err) // the font is compiled in
		}
	}
	f, err := opentype.NewFace(goFont, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	faces[size] = f
	return f
}

// ASCII renders img as 64 lines of '#' and '.', for tests and previews.
func ASCII(img *image.Gray) string {
	var b strings.Builder
	r := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.GrayAt(x, y).Y >= 128 {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}
