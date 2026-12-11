package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/cpufan"
	"github.com/stefankn/picontrol/internal/hw/evdev"
	"github.com/stefankn/picontrol/internal/hw/gpio"
	"github.com/stefankn/picontrol/internal/hw/hat"
	"github.com/stefankn/picontrol/internal/hw/sysfs"
	"github.com/stefankn/picontrol/internal/hw/ws2812"
)

// probe prints the hardware picontrol finds. It only reads, needs no root
// and doesn't touch the config, so it can run beside other software.
func probe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	watch := fs.Duration("watch", 0, "repeat the status line at this interval, such as 1s")
	root := fs.String("root", "/", "filesystem root to read sysfs from (for testing)")
	fs.Parse(args)

	out := os.Stdout
	h, err := hat.Detect(*root)
	switch {
	case err != nil:
		fmt.Fprintf(out, "HAT:          error: %v\n", err)
	case !h.Found:
		fmt.Fprintln(out, "HAT:          not found")
	default:
		fmt.Fprintf(out, "HAT:          %s (product_id %d, product_ver %d)\n", h.PartNumber, h.ProductID, h.ProductVer)
		fmt.Fprintf(out, "Fan LED:      %s\n", expected(h.HasFanLED()))
		fmt.Fprintf(out, "Vibration:    %s\n", expected(h.HasVibrationSwitch()))
	}

	fan, err := cpufan.Open(*root)
	if err != nil {
		fmt.Fprintf(out, "Thermal zone: not found (%v)\n", err)
		printCaseFan(out)
		printLEDs(*root, out)
		printOLED(*root, out)
		printButton(*root, out)
		return nil
	}
	zone := fan.Zone()
	if fan.FellBack {
		zone += " (no zone of type cpu-thermal; using this one)"
	}
	fmt.Fprintf(out, "Thermal zone: %s\n", zone)

	if trips, err := fan.Trips(); err != nil {
		fmt.Fprintf(out, "Trips:        error: %v\n", err)
	} else {
		fmt.Fprintln(out, "Trips:")
		for _, t := range trips {
			fmt.Fprintf(out, "  %d  %-9s %6.1f °C  hyst %.1f °C\n", t.Index, t.Type, t.TempC, t.HystC)
		}
	}

	if fan.HasFan() {
		maxStep, err := fan.MaxStep()
		fmt.Fprintf(out, "CPU fan:      %s, max_state %s\n", fan.CoolingDevice(), valueOr(maxStep, err))
	} else {
		fmt.Fprintln(out, "CPU fan:      not found")
	}
	printCaseFan(out)
	printLEDs(*root, out)
	printOLED(*root, out)
	printButton(*root, out)

	printStatus(out, fan)
	if *watch <= 0 {
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	tick := time.NewTicker(*watch)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			printStatus(out, fan)
		}
	}
}

func printStatus(out io.Writer, fan *cpufan.Fan) {
	temp := "error"
	if t, err := fan.TempC(); err == nil {
		temp = fmt.Sprintf("%.1f °C", t)
	}
	if !fan.HasFan() {
		fmt.Fprintf(out, "%s  temp %s\n", time.Now().Format("15:04:05"), temp)
		return
	}
	step, stepErr := fan.Step()
	rpm, rpmErr := fan.RPM()
	fmt.Fprintf(out, "%s  temp %s  step %s  rpm %s\n",
		time.Now().Format("15:04:05"), temp, valueOr(step, stepErr), valueOr(rpm, rpmErr))
}

// printCaseFan describes the case fan line, with the default chip label and
// pin, without requesting it.
func printCaseFan(out io.Writer) {
	d := config.Default()
	li, err := gpio.Info(d.Hardware.GPIOChipLabel, d.Fan.CaseFanPin)
	if err != nil {
		fmt.Fprintf(out, "Case fan:     error: %v\n", err)
		return
	}
	dir := "input"
	if li.Output {
		dir = "output"
	}
	user := "free"
	if li.Used {
		user = fmt.Sprintf("used by %q", li.Consumer)
	}
	fmt.Fprintf(out, "Case fan:     %s line %d, %s, %s\n", li.Chip, li.Offset, dir, user)
}

// printLEDs says whether the LEDs' SPI device exists, and the largest
// frame spidev takes.
func printLEDs(root string, out io.Writer) {
	dev := config.Default().LEDs.SPIDevice
	state := "present"
	if _, err := os.Stat(filepath.Join(root, dev)); err != nil {
		state = "missing (SPI not enabled?)"
	}
	buf := "unknown"
	if n, err := sysfs.ReadInt(filepath.Join(root, ws2812.BufSizePath)); err == nil {
		buf = fmt.Sprintf("%d bytes, up to %d LEDs", n, (n-ws2812.FrameSize(0))/24)
	}
	fmt.Fprintf(out, "LEDs:         %s %s, spidev buffer %s\n", dev, state, buf)
}

// printOLED says whether the OLED's I2C bus exists. It doesn't talk to
// the display.
func printOLED(root string, out io.Writer) {
	o := config.Default().OLED
	dev := fmt.Sprintf("/dev/i2c-%d", o.I2CBus)
	state := "present"
	if _, err := os.Stat(filepath.Join(root, dev)); err != nil {
		state = "missing (I2C not enabled?)"
	}
	fmt.Fprintf(out, "OLED:         %s %s, display expected at %#x\n", dev, state, o.Address)
}

// printButton finds the power button's event node and checks that it can
// be read. It doesn't grab the device, so presses still reach their usual
// reader.
func printButton(root string, out io.Writer) {
	name := config.Default().Button.DeviceName
	path, err := evdev.Find(root, name)
	if err != nil {
		fmt.Fprintf(out, "Button:       %s not found (%v)\n", name, err)
		return
	}
	state := "readable"
	if err := evdev.CanRead(filepath.Join(root, path)); err != nil {
		state = fmt.Sprintf("not readable (%v)", err)
	}
	fmt.Fprintf(out, "Button:       %s at %s, %s\n", name, path, state)
}

func expected(b bool) string {
	if b {
		return "expected on this revision"
	}
	return "not on this revision"
}

func valueOr(n int, err error) string {
	if err != nil {
		return "error (" + err.Error() + ")"
	}
	return fmt.Sprint(n)
}
