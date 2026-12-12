// Package ssd1306 drives a 128×64 SSD1306 OLED over I2C (docs/research.md,
// "OLED display").
package ssd1306

import (
	"bytes"
	"fmt"
	"image"
	"io"
)

// The panel size in pixels.
const (
	Width  = 128
	Height = 64
	pages  = Height / 8
)

// The first byte of every I2C write says what follows.
const (
	ctrlCommand = 0x00
	ctrlData    = 0x40
)

// initSequence sets up a 128×64 panel with its internal charge pump, from
// the SSD1306 datasheet's application example.
var initSequence = []byte{
	0xAE,       // display off
	0xD5, 0x80, // clock divide ratio and oscillator frequency
	0xA8, 0x3F, // multiplex ratio: 64 rows
	0xD3, 0x00, // display offset 0
	0x40,       // start line 0
	0x8D, 0x14, // charge pump on
	0x20, 0x00, // horizontal addressing
	0xA1,       // segment remap: column 127 is SEG0
	0xC8,       // COM scan from the bottom
	0xDA, 0x12, // COM pins: alternative, no remap
	0x81, 0xCF, // contrast
	0xD9, 0xF1, // precharge period
	0xDB, 0x40, // VCOMH deselect level
	0xA4, // show the RAM content
	0xA6, // normal, not inverted
	0xAF, // display on
}

// Display is an initialised panel.
type Display struct {
	w         io.WriteCloser
	rotate180 bool
	last      []byte // the frame on the panel, nil when unknown
}

func newDisplay(w io.WriteCloser) (*Display, error) {
	d := &Display{w: w}
	if err := d.command(initSequence...); err != nil {
		return nil, fmt.Errorf("initialise display: %w", err)
	}
	return d, nil
}

// SetRotation turns the picture by 0 or 180 degrees.
func (d *Display) SetRotation(degrees int) {
	if r := degrees == 180; r != d.rotate180 {
		d.rotate180 = r
		d.last = nil
	}
}

// Show puts img on the panel. A pixel is lit when its value is 128 or more.
// Only the pages (rows of 8 pixels) from the first to the last that
// changed since the last frame are sent, so a scrolling line costs a
// fraction of a whole frame on the bus; an identical frame isn't sent.
func (d *Display) Show(img *image.Gray) error {
	buf := Pack(img, d.rotate180)
	first, last := 0, pages-1
	if d.last != nil {
		for first < pages && bytes.Equal(page(buf, first), page(d.last, first)) {
			first++
		}
		if first == pages {
			return nil
		}
		for bytes.Equal(page(buf, last), page(d.last, last)) {
			last--
		}
	}
	// A window over those pages; the data then fills it page by page.
	if err := d.command(0x21, 0, Width-1, 0x22, byte(first), byte(last)); err != nil {
		d.last = nil
		return err
	}
	msg := make([]byte, 1+Width)
	msg[0] = ctrlData
	for p := first; p <= last; p++ {
		copy(msg[1:], page(buf, p))
		if _, err := d.w.Write(msg); err != nil {
			d.last = nil
			return fmt.Errorf("write display: %w", err)
		}
	}
	d.last = buf
	return nil
}

// page returns page p of a packed frame.
func page(buf []byte, p int) []byte { return buf[p*Width : (p+1)*Width] }

// Clear blanks the panel.
func (d *Display) Clear() error { return d.Show(image.NewGray(image.Rect(0, 0, Width, Height))) }

// On switches the panel on; it shows what its RAM holds.
func (d *Display) On() error { return d.command(0xAF) }

// Off switches the panel off. Its RAM is kept.
func (d *Display) Off() error { return d.command(0xAE) }

// Close releases the bus. The panel keeps showing what it shows.
func (d *Display) Close() error { return d.w.Close() }

func (d *Display) command(cmds ...byte) error {
	_, err := d.w.Write(append([]byte{ctrlCommand}, cmds...))
	return err
}

// Pack turns img into the panel's memory layout: 8 pages of 128 bytes, and
// in each byte, bit n is row 8·page+n.
func Pack(img *image.Gray, rotate180 bool) []byte {
	buf := make([]byte, pages*Width)
	b := img.Bounds()
	for y := range Height {
		for x := range Width {
			if img.GrayAt(b.Min.X+x, b.Min.Y+y).Y < 128 {
				continue
			}
			px, py := x, y
			if rotate180 {
				px, py = Width-1-x, Height-1-y
			}
			buf[(py/8)*Width+px] |= 1 << (py % 8)
		}
	}
	return buf
}
