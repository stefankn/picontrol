package ssd1306

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

type fakeBus struct {
	writes [][]byte
	closed bool
}

func (b *fakeBus) Write(p []byte) (int, error) {
	b.writes = append(b.writes, bytes.Clone(p))
	return len(p), nil
}

func (b *fakeBus) Close() error { b.closed = true; return nil }

func blank() *image.Gray { return image.NewGray(image.Rect(0, 0, Width, Height)) }

func TestPack(t *testing.T) {
	for _, tc := range []struct {
		x, y   int
		rotate bool
		idx    int
		bit    byte
	}{
		{0, 0, false, 0, 1 << 0},
		{127, 63, false, 7*128 + 127, 1 << 7},
		{5, 9, false, 1*128 + 5, 1 << 1},
		{0, 0, true, 7*128 + 127, 1 << 7},
		{5, 9, true, 6*128 + 122, 1 << 6}, // (122, 54)
	} {
		img := blank()
		img.SetGray(tc.x, tc.y, color.Gray{255})
		buf := Pack(img, tc.rotate)
		for i, b := range buf {
			want := byte(0)
			if i == tc.idx {
				want = tc.bit
			}
			if b != want {
				t.Errorf("pixel (%d,%d) rotate %v: byte %d = %08b, want %08b", tc.x, tc.y, tc.rotate, i, b, want)
			}
		}
	}
}

func TestShow(t *testing.T) {
	bus := &fakeBus{}
	d, err := newDisplay(bus)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bus.writes[0], append([]byte{ctrlCommand}, initSequence...)) {
		t.Errorf("init = % x", bus.writes[0])
	}

	img := blank()
	img.SetGray(3, 0, color.Gray{255})
	bus.writes = nil
	if err := d.Show(img); err != nil {
		t.Fatal(err)
	}
	// One window command, then 8 pages of 128 bytes.
	if len(bus.writes) != 1+8 {
		t.Fatalf("%d writes, want 9", len(bus.writes))
	}
	if !bytes.Equal(bus.writes[0], []byte{ctrlCommand, 0x21, 0, 127, 0x22, 0, 7}) {
		t.Errorf("window = % x", bus.writes[0])
	}
	for _, w := range bus.writes[1:] {
		if len(w) != 129 || w[0] != ctrlData {
			t.Fatalf("data write: len %d, control %#x", len(w), w[0])
		}
	}
	if bus.writes[1][1+3] != 1 {
		t.Errorf("pixel (3,0) not in page 0 column 3")
	}

	bus.writes = nil
	if err := d.Show(img); err != nil || len(bus.writes) != 0 {
		t.Errorf("unchanged frame sent again: %d writes, err %v", len(bus.writes), err)
	}

	// Only the pages from the first to the last changed one are sent.
	for _, tc := range []struct {
		ys          []int // rows to light, besides (3, 0)
		first, last byte
	}{
		{[]int{27}, 3, 3},
		{[]int{20, 40}, 2, 5},
	} {
		next := blank()
		next.SetGray(3, 0, color.Gray{255})
		for _, y := range tc.ys {
			next.SetGray(10, y, color.Gray{255})
		}
		bus.writes = nil
		if err := d.Show(next); err != nil {
			t.Fatal(err)
		}
		n := int(tc.last-tc.first) + 1
		if len(bus.writes) != 1+n || !bytes.Equal(bus.writes[0], []byte{ctrlCommand, 0x21, 0, 127, 0x22, tc.first, tc.last}) {
			t.Fatalf("rows %v: %d writes, window % x; want pages %d to %d", tc.ys, len(bus.writes), bus.writes[0], tc.first, tc.last)
		}
		y := tc.ys[0]
		if got := bus.writes[1+y/8-int(tc.first)][1+10]; got != 1<<(y%8) {
			t.Errorf("rows %v: pixel (10,%d) = %08b", tc.ys, y, got)
		}
		bus.writes = nil
		if err := d.Show(img); err != nil { // back, for the next case
			t.Fatal(err)
		}
	}

	bus.writes = nil
	d.SetRotation(180)
	if err := d.Show(img); err != nil || len(bus.writes) != 9 {
		t.Errorf("rotation change didn't resend: %d writes, err %v", len(bus.writes), err)
	}
	if err := d.Close(); err != nil || !bus.closed {
		t.Error("bus not closed")
	}
}
