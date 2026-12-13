/** Converts °C to the unit the config asks for. */
export function toUnit(c: number, unit: string): number {
  return unit === 'F' ? (c * 9) / 5 + 32 : c;
}

/** Converts a value in the config's unit back to °C. */
export function fromUnit(v: number, unit: string): number {
  return unit === 'F' ? ((v - 32) * 5) / 9 : v;
}

/** Formats a temperature in °C in the given unit, such as "48.3 °C". */
export function temperature(c: number | null | undefined, unit: string, digits = 1): string {
  if (c == null) return '–';
  return `${toUnit(c, unit).toFixed(digits)} °${unit}`;
}

/** Rounds to a tenth, for values shown in an input. */
export function tenth(v: number): number {
  return Math.round(v * 10) / 10;
}

/** Formats bytes in binary units, such as "3.7 GiB". */
export function bytes(n: number): string {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${n.toFixed(i === 0 || n >= 100 ? 0 : 1)} ${units[i]}`;
}

/** Formats bits per second in decimal units, as link speeds are: "850 kb/s", "12.3 Mb/s". */
export function bitrate(bps: number | null | undefined): string {
  if (bps == null) return '–';
  const units = ['b/s', 'kb/s', 'Mb/s', 'Gb/s'];
  let i = 0;
  while (bps >= 1000 && i < units.length - 1) {
    bps /= 1000;
    i++;
  }
  return `${bps.toFixed(i === 0 || bps >= 100 ? 0 : 1)} ${units[i]}`;
}

/** Rounds top up to 1, 2 or 5 × 10ⁿ, at least floor: a chart axis's top. */
export function niceMax(top: number, floor: number): number {
  let max = floor;
  while (max < top) {
    const lead = max / 10 ** Math.floor(Math.log10(max) + 1e-9);
    max *= lead === 2 ? 2.5 : 2;
  }
  return max;
}

export function percent(p: number | null | undefined): string {
  return p == null ? '–' : `${p.toFixed(0)} %`;
}

/** How long ago an ISO time was, such as "3 d 4 h" or "12 min". */
export function age(iso: string): string {
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000);
  if (s < 60) return `${Math.floor(s)} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
  return `${Math.floor(s / 86400)} d ${Math.floor((s % 86400) / 3600)} h`;
}
