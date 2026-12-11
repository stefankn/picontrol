// Package ws2812 drives WS2812 LEDs from SPI: each data bit becomes one SPI
// byte whose run of high bits sets the pulse width. The values are those of
// Adafruit's neopixel_spi, which SunFounder uses on the same hardware
// (docs/research.md, "RGB LEDs").
package ws2812

// RGB is one LED's colour.
type RGB struct{ R, G, B uint8 }

const (
	// SPIHz is the SPI clock: 8 SPI bits per WS2812 bit at 800 kHz.
	SPIHz = 6_400_000
	// resetBytes of zeros make a 300 µs latch at SPIHz. neopixel_spi uses
	// 80 µs, but newer WS2812B chips need at least 280 µs; with 80 µs the
	// owner's LEDs read every other frame wrong. They go before the data
	// too, in case MOSI rests high.
	resetBytes = 240

	bit0 = 0b11000000 // about 312 ns high
	bit1 = 0b11110000 // about 625 ns high
)

// FrameSize is the number of SPI bytes Encode writes for count LEDs.
func FrameSize(count int) int { return 2*resetBytes + 24*count }

// Encode returns the SPI bytes for colors, reusing dst's storage when it is
// large enough. The LEDs take their bytes in G, R, B order, MSB first.
func Encode(dst []byte, colors []RGB) []byte {
	n := FrameSize(len(colors))
	if cap(dst) < n {
		dst = make([]byte, n)
	}
	dst = dst[:n]
	clear(dst[:resetBytes])
	p := dst[resetBytes:]
	for _, c := range colors {
		for _, b := range [3]uint8{c.G, c.R, c.B} {
			for i := 7; i >= 0; i-- {
				if b>>i&1 == 1 {
					p[0] = bit1
				} else {
					p[0] = bit0
				}
				p = p[1:]
			}
		}
	}
	clear(p)
	return dst
}
