package config

// Default returns the config used when the file is missing, and for every
// key the file leaves out. The values match SunFounder's pironman5 1.2.7
// for the first Pironman 5 revision (see docs/research.md).
func Default() Config {
	return Config{
		TemperatureUnit: "C",
		Server: Server{
			Listen: ":8081",
		},
		Hardware: Hardware{
			GPIOChipLabel: "pinctrl-rp1",
			FanLEDPin:     5,
			VibrationPin:  26,
		},
		Fan: Fan{
			TripsC:      [4]float64{50, 60, 67.5, 75},
			CaseFanMode: 0,
			CaseFanPin:  6,
		},
		LEDs: LEDs{
			Enable:     true,
			Color:      "#0a1aff",
			Brightness: 50,
			Style:      "breathing",
			Speed:      50,
			Count:      4,
			Positions:  []int{},
			SPIDevice:  "/dev/spidev0.0",
		},
		OLED: OLED{
			Enable:          true,
			Rotation:        0,
			SleepTimeoutS:   10,
			ScrollIntervalS: 3,
			Pages:           []string{"mix", "performance", "ips", "disk"},
			I2CBus:          1,
			Address:         0x3C,
			CustomPages:     map[string]OLEDCustomPage{},
		},
		Button: Button{
			Enable:     true,
			DeviceName: "pwr_button",
			Actions: map[string]string{
				"click":               "oled_next",
				"double_click":        "oled_prev",
				"long_press":          "show_shutdown_screen",
				"long_press_released": "shutdown",
			},
		},
		Updates: Updates{
			Check: true,
		},
	}
}
