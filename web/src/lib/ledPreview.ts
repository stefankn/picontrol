// The LED effects in the browser, ported from Frame in
// internal/control/leds.go. Keep the two in step.

export type RGB = [number, number, number];

export interface LEDSettings {
  color: string;
  brightness: number; // 0–100
  style: string;
  speed: number; // 0–100
  count: number;
  positions: number[];
}

interface Effect {
  slow: number; // seconds per frame at speed 0
  fast: number; // seconds per frame at speed 100
  frames: number; // frames per cycle; 0 means the LED count
}

const effects: Record<string, Effect> = {
  breathing: { slow: 0.1, fast: 0.001, frames: 200 },
  flow: { slow: 0.5, fast: 0.1, frames: 0 },
  flow_reverse: { slow: 0.5, fast: 0.1, frames: 0 },
  rainbow: { slow: 0.1, fast: 0.005, frames: 360 },
  rainbow_reverse: { slow: 0.1, fast: 0.005, frames: 360 },
  hue_cycle: { slow: 0.1, fast: 0.005, frames: 360 },
};

function parseColor(s: string): RGB {
  const n = parseInt(s.slice(1), 16);
  return Number.isNaN(n) ? [0, 0, 0] : [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

const scale = (c: RGB, f: number): RGB => [Math.trunc(c[0] * f), Math.trunc(c[1] * f), Math.trunc(c[2] * f)];

function hsv(h: number, v: number): RGB {
  h %= 360;
  if (h < 0) h += 360;
  const sector = Math.floor(h / 60);
  const f = h / 60 - sector;
  const up = f;
  const down = 1 - f;
  const [r, g, b] = [
    [1, up, 0],
    [down, 1, 0],
    [0, 1, up],
    [0, down, 1],
    [up, 0, 1],
    [1, 0, down],
  ][Math.min(sector, 5)];
  return [Math.trunc(r * v * 255), Math.trunc(g * v * 255), Math.trunc(b * v * 255)];
}

/** The LED colours t seconds after the effect started; LED i is the i-th in the chain. */
export function frame(c: LEDSettings, t: number): RGB[] {
  const count = Math.max(1, c.count);
  const out: RGB[] = Array.from({ length: count }, () => [0, 0, 0]);
  const b = c.brightness / 100;
  const e = effects[c.style];
  if (!e) {
    out.fill(scale(parseColor(c.color), b));
    return out;
  }
  const perFrame = e.slow + ((e.fast - e.slow) * c.speed) / 100;
  const k = Math.floor(t / perFrame) % (e.frames || count);
  let order = c.positions.length === count ? [...c.positions] : out.map((_, i) => i);
  if (c.style === 'flow_reverse' || c.style === 'rainbow_reverse') order = order.reverse();

  switch (c.style) {
    case 'breathing': {
      const level = k > 100 ? 200 - k : k;
      out.fill(scale(parseColor(c.color), (b * level) / 100));
      break;
    }
    case 'flow':
    case 'flow_reverse':
      out[order[k]] = scale(parseColor(c.color), b);
      break;
    case 'rainbow':
    case 'rainbow_reverse':
      order.forEach((led, i) => (out[led] = hsv((i * 360) / count + k, b)));
      break;
    case 'hue_cycle':
      out.fill(hsv(k, b));
      break;
  }
  return out;
}
