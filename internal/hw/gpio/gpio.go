// Package gpio drives single GPIO lines through the GPIO character device.
// The chip is found by its label, because its number changes between
// kernels (pinctrl-rp1 is gpiochip15 on the owner's Pi 5).
package gpio

// Line is an output line held by picontrol until Close.
type Line interface {
	// Set drives the line high (true) or low (false).
	Set(on bool) error
	// Close releases the line. The kernel decides what the pin does after.
	Close() error
}

// LineInfo describes a line without requesting it.
type LineInfo struct {
	Chip     string // such as "gpiochip15"
	Offset   int
	Used     bool
	Consumer string // who holds the line, when Used
	Output   bool
}
