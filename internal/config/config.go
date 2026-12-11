// Package config loads, validates and saves picontrol's JSON config file,
// and tells subscribers when it changes.
package config

import "maps"

// Config is the whole config file. Each section belongs to one driver.
type Config struct {
	// TemperatureUnit is "C" or "F". It affects the OLED and the UI.
	TemperatureUnit string   `json:"temperature_unit"`
	Server          Server   `json:"server"`
	Hardware        Hardware `json:"hardware"`
	Fan             Fan      `json:"fan"`
	LEDs            LEDs     `json:"leds"`
	OLED            OLED     `json:"oled"`
	Button          Button   `json:"button"`
	Updates         Updates  `json:"updates"`
}

// Server configures the web server.
type Server struct {
	// Listen is the address the HTTP server listens on, such as ":8081".
	Listen string `json:"listen"`
}

// Updates configures the check for new releases (D14).
type Updates struct {
	// Check asks GitHub for the latest release every few hours, so the UI
	// can tell when a new version is out. Off means no requests to GitHub.
	Check bool `json:"check"`
}

// Hardware holds settings shared by several drivers, and the features that
// only some HAT revisions have.
type Hardware struct {
	// GPIOChipLabel finds the GPIO chip of the 40-pin header by its label.
	GPIOChipLabel string `json:"gpio_chip_label"`
	// FanLED turns the fan LED on or off. Nil means: detect from the HAT revision.
	FanLED    *bool `json:"fan_led"`
	FanLEDPin int   `json:"fan_led_pin"`
	// VibrationSwitch turns the tap-to-wake switch on or off. Nil means:
	// detect from the HAT revision.
	VibrationSwitch *bool `json:"vibration_switch"`
	VibrationPin    int   `json:"vibration_pin"`
}

// Fan configures the CPU fan curve and the case fans.
type Fan struct {
	// TripsC are the temperatures, in °C, at which the CPU fan goes to
	// steps 1 to 4. They are written to the kernel's active trip points.
	TripsC [4]float64 `json:"trips_c"`
	// CaseFanMode is the lowest fan step (0–4) at which the case fans run.
	CaseFanMode int `json:"case_fan_mode"`
	CaseFanPin  int `json:"case_fan_pin"`
}

// LEDs configures the WS2812 LEDs.
type LEDs struct {
	Enable bool `json:"enable"`
	// Color is "#rrggbb".
	Color      string `json:"color"`
	Brightness int    `json:"brightness"`
	Style      string `json:"style"`
	Speed      int    `json:"speed"`
	Count      int    `json:"count"`
	// Positions is the physical order of the LEDs. Empty means 0..Count-1.
	Positions []int  `json:"positions"`
	SPIDevice string `json:"spi_device"`
}

// OLED configures the SSD1306 display.
type OLED struct {
	Enable          bool     `json:"enable"`
	Rotation        int      `json:"rotation"`
	SleepTimeoutS   int      `json:"sleep_timeout_s"`
	ScrollIntervalS int      `json:"scroll_interval_s"`
	Pages           []string `json:"pages"`
	I2CBus          int      `json:"i2c_bus"`
	Address         int      `json:"address"`
}

// Button configures the power button.
type Button struct {
	Enable     bool   `json:"enable"`
	DeviceName string `json:"device_name"`
	// Actions maps a gesture to an action.
	Actions map[string]string `json:"actions"`
}

// Allowed values.
var (
	TemperatureUnits = []string{"C", "F"}
	LEDStyles        = []string{"solid", "breathing", "flow", "flow_reverse", "rainbow", "rainbow_reverse", "hue_cycle"}
	// OLEDRotations has no 90 or 270: the 128×64 screen would need portrait
	// layouts, and SunFounder's driver only turns it by 180° too.
	OLEDRotations  = []int{0, 180}
	OLEDPages      = []string{"mix", "performance", "ips", "disk"}
	ButtonGestures = []string{"click", "double_click", "long_press", "long_press_released"}
	ButtonActions  = []string{"none", "oled_next", "oled_prev", "show_shutdown_screen", "shutdown", "reboot"}
)

// Clone returns a deep copy of c that shares no memory with it.
func (c Config) Clone() Config {
	c.Hardware.FanLED = cloneBool(c.Hardware.FanLED)
	c.Hardware.VibrationSwitch = cloneBool(c.Hardware.VibrationSwitch)
	if c.LEDs.Positions != nil {
		c.LEDs.Positions = append([]int{}, c.LEDs.Positions...)
	}
	if c.OLED.Pages != nil {
		c.OLED.Pages = append([]string{}, c.OLED.Pages...)
	}
	c.Button.Actions = maps.Clone(c.Button.Actions)
	return c
}

func cloneBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}
