// Mirrors of the Go types the API sends. Keep them in step with
// internal/config/config.go, internal/web/status.go and internal/web/server.go.

export interface Config {
  temperature_unit: 'C' | 'F';
  server: { listen: string };
  hardware: {
    gpio_chip_label: string;
    fan_led: boolean | null;
    fan_led_pin: number;
    vibration_switch: boolean | null;
    vibration_pin: number;
  };
  fan: {
    /** °C at which the CPU fan goes to steps 1 to 4. */
    trips_c: [number, number, number, number];
    /** Lowest fan step (0–4) at which the case fans run. */
    case_fan_mode: number;
    case_fan_pin: number;
  };
  leds: {
    enable: boolean;
    color: string;
    brightness: number;
    style: string;
    speed: number;
    count: number;
    positions: number[];
    spi_device: string;
  };
  oled: {
    enable: boolean;
    rotation: number;
    sleep_timeout_s: number;
    scroll_interval_s: number;
    pages: string[];
    i2c_bus: number;
    address: number;
  };
  button: {
    enable: boolean;
    device_name: string;
    actions: Record<string, string>;
  };
}

export interface Status {
  time: string;
  temperature_c: number | null;
  cpu_fan: {
    present: boolean;
    step: number | null;
    max_step: number | null;
    rpm: number | null;
  };
  case_fans: { on: boolean | null };
  cpu_percent: number | null;
  memory: { total: number; used: number; percent: number } | null;
  disks: Disk[];
  ips: IP[];
}

export interface Disk {
  name: string;
  kind: 'sd' | 'nvme' | 'usb' | string;
  root: boolean;
  total: number;
  used: number;
  percent: number;
}

export interface IP {
  interface: string;
  addr: string;
  wifi: boolean;
}

export interface Allowed {
  temperature_units: string[];
  led_styles: string[];
  oled_rotations: number[];
  oled_pages: string[];
  button_gestures: string[];
  button_actions: string[];
}

export interface Info {
  version: string;
  hat: string;
  fan_led: boolean;
  vibration_switch: boolean;
  allowed: Allowed;
}

export interface FieldError {
  path: string;
  message: string;
}

/** A JSON merge patch (RFC 7396) of the config. */
export type Patch = { [key: string]: unknown };
