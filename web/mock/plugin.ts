// A stand-in for picontrol's API, for `npm run dev` on a machine without the
// Pi. It keeps the config in memory, checks a few values the way
// internal/config/validate.go does, and makes up a status once a second.
// OLED previews come from `picontrol render`, which it builds with Go on
// start, so they are exact. It is not part of the build.

import { execFile, spawn } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { mkdir, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import type { IncomingMessage, ServerResponse } from 'node:http';
import type { Plugin } from 'vite';
import { WebSocketServer, type WebSocket } from 'ws';

type Obj = { [k: string]: unknown };

// Copied from internal/config/defaults.go.
function defaults(): Obj {
  return {
    temperature_unit: 'C',
    server: { listen: ':8081' },
    hardware: { gpio_chip_label: 'pinctrl-rp1', fan_led: null, fan_led_pin: 5, vibration_switch: null, vibration_pin: 26 },
    fan: { trips_c: [50, 60, 67.5, 75], case_fan_mode: 0, case_fan_pin: 6 },
    leds: {
      enable: true,
      color: '#0a1aff',
      brightness: 50,
      style: 'breathing',
      speed: 50,
      count: 4,
      positions: [],
      spi_device: '/dev/spidev0.0',
    },
    oled: {
      enable: true,
      rotation: 0,
      sleep_timeout_s: 10,
      scroll_interval_s: 3,
      pages: ['mix', 'performance', 'ips', 'disk'],
      i2c_bus: 1,
      address: 0x3c,
      custom_pages: {},
    },
    button: {
      enable: true,
      device_name: 'pwr_button',
      actions: {
        click: 'oled_next',
        double_click: 'oled_prev',
        long_press: 'show_shutdown_screen',
        long_press_released: 'shutdown',
      },
    },
    updates: { check: true },
  };
}

const allowed = {
  temperature_units: ['C', 'F'],
  led_styles: ['solid', 'breathing', 'flow', 'flow_reverse', 'rainbow', 'rainbow_reverse', 'hue_cycle'],
  oled_rotations: [0, 180],
  oled_pages: ['mix', 'performance', 'ips', 'disk', 'traffic'],
  // Copied from internal/config/config.go.
  oled_element_types: ['text', 'icon', 'bar', 'line', 'rect'],
  oled_icons: ['cpu', 'temp', 'ram', 'fan', 'lan', 'wifi', 'error', 'power', 'sd', 'nvme', 'usb', 'cpu_small', 'temp_small', 'ram_small'],
  oled_placeholders: ['cpu', 'temp', 'mem', 'mem_used', 'fan_rpm', 'ip', 'hostname', 'uptime', 'time', 'date', 'disk', 'net_rx', 'net_tx', 'containers', 'containers_unhealthy', 'var'],
  oled_text_aligns: ['left', 'center', 'right'],
  oled_text_overflows: ['clip', 'scroll', 'shrink'],
  oled_bar_values: ['cpu', 'mem', 'disk'],
  button_gestures: ['click', 'double_click', 'long_press', 'long_press_released'],
  button_actions: ['none', 'oled_next', 'oled_prev', 'show_shutdown_screen', 'shutdown', 'reboot', 'leds_toggle', 'oled_toggle', 'leds_oled_toggle'],
};

// MOCK_DOCKER=denied (or absent, error) shows the UI without access to Docker.
const docker = process.env.MOCK_DOCKER ?? 'ok';
const info = { version: 'mock', hat: '0306V10', fan_led: false, vibration_switch: false, fan_hyst_c: [5, 5, 5, 5], allowed, docker };
const updateState = {
  current: 'mock',
  checked: true,
  latest: 'v9.9.9',
  available: true,
  url: 'https://github.com/stefankn/picontrol/releases',
};

const isObj = (v: unknown): v is Obj => typeof v === 'object' && v !== null && !Array.isArray(v);

// RFC 7396, with null putting the default back, as config.Store.Patch does.
function merge(target: Obj, patch: Obj, dflt: Obj): Obj {
  const out: Obj = { ...target };
  for (const [k, v] of Object.entries(patch)) {
    if (v === null) {
      // Back to the default, or gone if there is none (a custom page).
      if (k in dflt) out[k] = structuredClone(dflt[k]);
      else delete out[k];
    }
    else if (isObj(v) && isObj(out[k])) out[k] = merge(out[k] as Obj, v, (dflt[k] as Obj) ?? {});
    else out[k] = v;
  }
  return out;
}

// Some of internal/config/validate.go: enough to see errors in the UI.
function validate(c: any): { path: string; message: string }[] {
  const errs: { path: string; message: string }[] = [];
  const add = (path: string, message: string) => errs.push({ path, message });
  const range = (path: string, n: number, lo: number, hi: number) => {
    if (!Number.isInteger(n) || n < lo || n > hi) add(path, `must be between ${lo} and ${hi}`);
  };
  if (!allowed.temperature_units.includes(c.temperature_unit)) add('temperature_unit', 'must be one of C, F');
  c.fan.trips_c.forEach((t: number, i: number) => {
    const path = `fan.trips_c[${i}]`;
    if (typeof t !== 'number' || t < 30 || t > 90) add(path, 'must be between 30 and 90 °C');
    else if (i > 0 && t <= c.fan.trips_c[i - 1]) add(path, 'must be higher than the previous trip');
  });
  range('fan.case_fan_mode', c.fan.case_fan_mode, 0, 4);
  if (!/^#[0-9a-fA-F]{6}$/.test(c.leds.color)) add('leds.color', 'must be #rrggbb');
  range('leds.brightness', c.leds.brightness, 0, 100);
  range('leds.speed', c.leds.speed, 0, 100);
  if (!allowed.led_styles.includes(c.leds.style)) add('leds.style', 'must be one of ' + allowed.led_styles.join(', '));
  if (!allowed.oled_rotations.includes(c.oled.rotation)) add('oled.rotation', 'must be 0 or 180');
  range('oled.sleep_timeout_s', c.oled.sleep_timeout_s, 0, 3600);
  if (!(c.oled.scroll_interval_s >= 1)) add('oled.scroll_interval_s', 'must be at least 1');
  if (!c.oled.pages.length) add('oled.pages', 'must list at least one page');
  c.oled.pages.forEach((p: string, i: number) => {
    const path = `oled.pages[${i}]`;
    if (p.startsWith('custom:')) {
      if (!(p.slice('custom:'.length) in c.oled.custom_pages)) add(path, "names a custom page that doesn't exist");
    } else if (!allowed.oled_pages.includes(p)) add(path, 'must be one of ' + allowed.oled_pages.join(', ') + ', or custom:<name>');
    else if (c.oled.pages.indexOf(p) < i) add(path, 'is listed twice');
  });
  for (const [g, a] of Object.entries(c.button.actions)) {
    if (!allowed.button_actions.includes(a as string)) add('button.actions.' + g, 'must be one of ' + allowed.button_actions.join(', '));
  }
  return errs;
}

// picontrol render, built once from the Go sources for exact OLED previews.
const repo = fileURLToPath(new URL('../../', import.meta.url));
const cache = fileURLToPath(new URL('../node_modules/.cache/picontrol-render/', import.meta.url));
let renderBin: Promise<string> | null = null;
function buildRender(): Promise<string> {
  renderBin ??= mkdir(cache, { recursive: true }).then(
    () =>
      new Promise((resolve, reject) => {
        const out = cache + 'picontrol';
        execFile('go', ['build', '-o', out, './cmd/picontrol'], { cwd: repo }, (err, _stdout, stderr) => {
          if (err) {
            renderBin = null; // try again on the next preview
            reject(new Error(`building picontrol render failed (is Go installed?): ${stderr || err.message}`));
          } else resolve(out);
        });
      }),
  );
  return renderBin;
}

// Draws a render request with the mock's config and variables; the answer
// is {status, body}, as the API would send it.
async function render(reqBody: string, config: Obj, vars: Record<string, string>): Promise<{ status: number; body: unknown }> {
  const bin = await buildRender();
  const cfgPath = cache + 'config.json';
  await writeFile(cfgPath, JSON.stringify(config));
  return new Promise((resolve, reject) => {
    const p = spawn(bin, ['render', '-http', '-config', cfgPath, '-vars', JSON.stringify(vars)]);
    let out = '';
    let errOut = '';
    p.stdout.on('data', (d) => (out += d));
    p.stderr.on('data', (d) => (errOut += d));
    p.on('error', reject);
    p.on('close', (code) => {
      if (code !== 0) return reject(new Error(errOut.trim() || `picontrol render exited with ${code}`));
      resolve(JSON.parse(out));
    });
    p.stdin.end(reqBody);
  });
}

export function mockBackend(): Plugin {
  let config = defaults();
  // Variables, as if a radio script had set them.
  let vars: Record<string, string> = { artist: 'Daft Punk', title: 'Something About Us (Love Theme)' };
  // A custom page, as if one had been added through the API.
  (config.oled as any).custom_pages = {
    home: {
      elements: [
        { type: 'text', x: 64, y: 0, size: 14, align: 'center', text: '{hostname}' },
        { type: 'line', x: 0, y: 19, x2: 127, y2: 19 },
        { type: 'text', x: 0, y: 26, size: 14, text: '{cpu}  {temp}' },
        { type: 'bar', x: 0, y: 52, w: 128, h: 8, value: 'mem' },
      ],
    },
  };
  let temp = 48;
  let cpu = 10;
  let down = 0; // ms timestamp until which the mock pretends to be restarting
  const clients = new Set<WebSocket>();

  const send = (ws: WebSocket, m: Obj) => ws.send(JSON.stringify(m));
  const broadcast = (m: Obj) => clients.forEach((ws) => send(ws, m));

  // Traffic in bits/s: a background of a few Mb/s and, now and then, a
  // download of 30 to 60 s at 100 to 300 Mb/s.
  let rx = 2e6;
  let tx = 3e5;
  let burst = 0;
  let burstRate = 0;
  function traffic(): Obj[] {
    rx = Math.min(8e6, Math.max(2e5, rx * (0.85 + Math.random() * 0.3)));
    tx = Math.min(2e6, Math.max(5e4, tx * (0.85 + Math.random() * 0.3)));
    if (burst > 0) burst--;
    else if (Math.random() < 0.002) [burst, burstRate] = [30 + Math.floor(Math.random() * 30), 1e8 + Math.random() * 2e8];
    const eth = rx + (burst > 0 ? burstRate * (0.9 + Math.random() * 0.2) : 0);
    const r = (v: number) => Math.round(v);
    return [
      { interface: 'eth0', kind: 'ethernet', physical: true, rx_bps: r(eth), tx_bps: r(tx + (burst > 0 ? eth * 0.02 : 0)) },
      { interface: 'wlan0', kind: 'wifi', physical: true, rx_bps: r(Math.random() * 4e3), tx_bps: r(Math.random() * 2e3) },
      { interface: 'wg0', kind: 'vpn', physical: false, rx_bps: r(rx * 0.1), tx_bps: r(tx * 0.4) },
    ];
  }

  function status(at = Date.now()): Obj {
    temp = Math.min(85, Math.max(38, temp + (Math.random() - 0.5) * 1.5));
    cpu = Math.min(100, Math.max(1, cpu + (Math.random() - 0.5) * 8));
    const trips = (config.fan as any).trips_c as number[];
    const step = trips.filter((t) => temp >= t).length;
    const mem = 8 * 2 ** 30;
    const used = mem * (0.22 + Math.random() * 0.02);
    return {
      time: new Date(at).toISOString(),
      temperature_c: Math.round(temp * 20) / 20,
      cpu_fan: { present: true, step, max_step: 4, rpm: [0, 2100, 3400, 4600, 5900][step] + Math.round(Math.random() * 60) },
      case_fans: { on: step >= (config.fan as any).case_fan_mode },
      cpu_percent: cpu,
      memory: { total: mem, used, percent: (used / mem) * 100 },
      disks: [
        { name: 'nvme0n1', kind: 'nvme', root: true, total: 500e9, used: 61e9, percent: 12.2 },
        { name: 'sda', kind: 'usb', root: false, total: 64e9, used: 40e9, percent: 62.5 },
      ],
      ips: [
        { interface: 'eth0', addr: '192.168.1.42', wifi: false },
        { interface: 'wlan0', addr: '192.168.1.43', wifi: true },
      ],
      network: traffic(),
    };
  }

  // The last hour of statuses, like internal/history: filled once a second,
  // emptied by a restart, and prefilled so the charts have something to show.
  const KEEP = 3600;
  let past: Obj[] = [];
  for (let i = KEEP - 1; i > 0; i--) past.push(status(Date.now() - i * 1000));
  let latest = status();
  past.push(latest);

  /** The traffic of the physical interfaces, as internal/web's toSample sums it. */
  function physicalSum(st: Obj, key: string): number | null {
    const phys = (st.network as Obj[]).filter((r) => r.physical);
    if (!phys.length || phys.some((r) => r[key] == null)) return null;
    return phys.reduce((n, r) => n + (r[key] as number), 0);
  }

  function historyAnswer(from: number, to: number): Obj {
    const sel = past.filter((st) => {
      const t = Math.floor(Date.parse(st.time as string) / 1000);
      return t >= from && t <= to;
    });
    const tenth = (v: number | null) => (v == null ? null : Math.round(v * 10) / 10);
    return {
      interval_s: 1,
      time: sel.map((st) => Math.floor(Date.parse(st.time as string) / 1000)),
      temperature_c: sel.map((st) => tenth(st.temperature_c as number)),
      cpu_percent: sel.map((st) => tenth(st.cpu_percent as number)),
      memory_percent: sel.map((st) => tenth((st.memory as Obj).percent as number)),
      fan_step: sel.map((st) => (st.cpu_fan as Obj).step),
      fan_rpm: sel.map((st) => (st.cpu_fan as Obj).rpm),
      case_fans_on: sel.map((st) => (st.case_fans as Obj).on),
      net_rx_bps: sel.map((st) => physicalSum(st, 'rx_bps')),
      net_tx_bps: sel.map((st) => physicalSum(st, 'tx_bps')),
    };
  }

  // Made-up processes for GET /api/processes, with CPU use that wanders
  // so the sorting moves. CPU is a share of all four cores, as picontrol
  // measures it.
  const boot = Date.now() - 3 * 86400e3;
  const procs: Obj[] = [
    ['systemd', '/sbin/init splash', 0, 'root', null, 0.1, 14],
    ['systemd-journal', '/usr/lib/systemd/systemd-journald', 0, 'root', 'systemd-journald.service', 0.1, 38],
    ['containerd', '/usr/bin/containerd', 0, 'root', 'containerd.service', 0.2, 54],
    ['dockerd', '/usr/bin/dockerd -H fd:// --containerd=/run/containerd/containerd.sock', 0, 'root', 'docker.service', 0.1, 118],
    ['mariadbd', '/usr/sbin/mariadbd', 1000, 'stefan', 'mariadb.service', 0.4, 193],
    ['pihole-FTL', '/usr/bin/pihole-FTL -f', 999, 'pihole', 'pihole-FTL.service', 0.2, 59],
    ['redis-server', '/usr/bin/redis-server 127.0.0.1:6379', 998, 'dnsmasq', 'redis-server.service', 0.1, 27],
    ['picontrol', '/usr/local/bin/picontrol -config /etc/picontrol/config.json -state-dir /var/lib/picontrol', 997, 'picontrol', 'picontrol.service', 0.4, 17],
    ['sshd', 'sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups', 0, 'root', 'ssh.service', 0, 9],
    ['sshd-session', 'sshd-session: stefan@pts/0', 1000, 'stefan', null, 0, 11],
    ['bash', '-bash', 1000, 'stefan', null, 0, 5],
    ['NetworkManager', '/usr/sbin/NetworkManager --no-daemon', 0, 'root', 'NetworkManager.service', 0.05, 21],
    ['avahi-daemon', 'avahi-daemon: running [pi.local]', 105, 'avahi', 'avahi-daemon.service', 0.02, 4],
    ['cron', '/usr/sbin/cron -f', 0, 'root', 'cron.service', 0, 3],
    ['finch-radio', 'node /app/dist/server.js', 65499, null, 'docker', 0.15, 33],
    ['ffmpeg', 'ffmpeg -re -i http://stream.example/radio.mp3 -c:a aac -b:a 128k -f hls /data/hls/radio.m3u8', 65499, null, 'docker', 1.0, 99],
    ['ffmpeg', 'ffmpeg -i http://stream.example/jazz.mp3 -c:a aac -b:a 96k -f hls /data/hls/jazz.m3u8', 65499, null, 'docker', 0.4, 98],
    ['containerd-shim', '/usr/bin/containerd-shim-runc-v2 -namespace moby -id 3f9a1c2b7d4e -address /run/containerd/containerd.sock', 0, 'root', 'docker.service', 0.02, 12],
    ['polkitd', '/usr/lib/polkit-1/polkitd --no-debug', 997, 'polkitd', 'polkit.service', 0, 10],
    ['dbus-daemon', '/usr/bin/dbus-daemon --system --address=systemd: --nofork --nopidfile --systemd-activation --syslog-only', 101, 'messagebus', 'dbus.service', 0.01, 6],
  ].map(([name, cmdline, uid, user, unit, cpu, mib], i) => ({
    pid: [1, 312, 819, 1104, 2476, 1099, 1787, 732892, 701, 733010, 733022, 640, 655, 610, 726816, 726828, 733596, 726790, 690, 630][i],
    ppid: i === 0 ? 0 : 1,
    name,
    cmdline,
    uid,
    user,
    state: 'S',
    threads: 1 + ((i * 7) % 12),
    nice: name === 'ffmpeg' ? 5 : 0,
    start: new Date(name === 'bash' || name === 'sshd-session' ? Date.now() - 40 * 60e3 : boot + i * 2000).toISOString(),
    cpu_percent: cpu as number,
    rss: (mib as number) * 2 ** 20,
    mem_percent: 0,
    unit: unit === 'docker' ? null : unit,
    container: unit === 'docker' ? '3f9a1c2b7d4e' : null,
    container_name: unit === 'docker' && docker === 'ok' ? 'finch-radio' : null,
  }));
  for (const p of procs) if (['bash', 'sshd-session'].includes(p.name as string)) p.ppid = 701;
  procs.find((p) => p.name === 'bash')!.ppid = 733010;

  function processesAnswer(): Obj {
    const mem = 8 * 2 ** 30;
    const list = procs.map((p) => {
      const cpu = Math.max(0, (p.cpu_percent as number) * (0.4 + Math.random() * 1.2));
      return {
        ...p,
        state: cpu > 0.8 ? 'R' : 'S',
        cpu_percent: Math.round(cpu * 10) / 10,
        mem_percent: Math.round(((p.rss as number) / mem) * 1000) / 10,
      };
    });
    list.sort((a, b) => b.cpu_percent - a.cpu_percent);
    return {
      time: new Date().toISOString(),
      total: list.length,
      threads: list.reduce((n, p) => n + ((p as Obj).threads as number), 0),
      processes: list,
    };
  }

  // GET /api/connections: the tested Pi's connections (/proc/net/tcp) and
  // a few more, with bytes that grow at a wandering rate between lists.
  type MockConn = { direction: string; remote: string; port: number; count: number; uid: number; unit: string | null; processes: string[]; bps: [number, number]; bytes: [number, number] };
  const conns: MockConn[] = [
    { direction: 'in', remote: '192.168.0.134', port: 22, count: 2, uid: 0, unit: 'ssh.service', processes: ['sshd', 'sshd-session'], bps: [3e3, 40e3], bytes: [180e3, 2.4e6] },
    { direction: 'in', remote: '192.168.0.134', port: 8081, count: 1, uid: 986, unit: 'picontrol.service', processes: ['picontrol'], bps: [2e3, 25e3], bytes: [40e3, 900e3] },
    { direction: 'in', remote: '192.168.0.57', port: 8080, count: 3, uid: 995, unit: 'pihole-FTL.service', processes: ['pihole-FTL'], bps: [1e3, 12e3], bytes: [22e3, 640e3] },
    { direction: 'in', remote: '2a02:a46b:1c2e:1:5d1:9f3c:a2b:71e0', port: 443, count: 1, uid: 990, unit: 'caddy.service', processes: ['caddy'], bps: [8e3, 1.2e6], bytes: [90e3, 48e6] },
    { direction: 'out', remote: '192.168.0.250', port: 25520, count: 1, uid: 65499, unit: null, processes: [], bps: [0, 0], bytes: [3e3, 1e3] },
    { direction: 'out', remote: '151.101.2.132', port: 443, count: 2, uid: 0, unit: 'packagekit.service', processes: ['packagekitd'], bps: [9e6, 60e3], bytes: [210e6, 1.1e6] },
    { direction: 'out', remote: '9.9.9.9', port: 853, count: 1, uid: 0, unit: 'unbound.service', processes: ['unbound'], bps: [800, 400], bytes: [61e3, 18e3] },
    { direction: 'local', remote: '127.0.0.1', port: 5335, count: 1, uid: 995, unit: 'pihole-FTL.service', processes: ['pihole-FTL'], bps: [200, 100], bytes: [4e3, 2e3] },
    { direction: 'local', remote: '127.0.0.1', port: 5335, count: 1, uid: 0, unit: 'unbound.service', processes: ['unbound'], bps: [100, 200], bytes: [2e3, 4e3] },
  ];
  let connsAt = 0;
  function connectionsList(): Obj {
    const now = Date.now();
    const dt = connsAt ? (now - connsAt) / 1000 : 0;
    connsAt = now;
    const list = conns.map((c) => {
      const rate = c.bps.map((b) => (dt ? b * (0.4 + Math.random() * 1.2) : NaN)) as [number, number];
      if (dt) c.bytes = [c.bytes[0] + (rate[0] * dt) / 8, c.bytes[1] + (rate[1] * dt) / 8];
      return {
        direction: c.direction,
        remote: c.remote,
        port: c.port,
        count: c.count,
        uid: c.uid,
        user: users[c.uid] ?? null,
        unit: c.unit,
        container: null,
        container_name: null,
        processes: c.processes,
        match: c.unit ? 'exact' : 'none',
        rx_bytes: Math.round(c.bytes[0]),
        tx_bytes: Math.round(c.bytes[1]),
        rx_bps: dt ? Math.round(rate[0]) : null,
        tx_bps: dt ? Math.round(rate[1]) : null,
      };
    });
    const busy = (c: Obj) => ((c.rx_bps as number) ?? 0) + ((c.tx_bps as number) ?? 0);
    list.sort((a, b) => busy(b) - busy(a));
    return { time: new Date().toISOString(), connections: list };
  }

  // GET /api/ports: the tested Pi's listening ports (ss -tulpen), with
  // the owners picontrol would find.
  const users: Record<number, string> = { 0: 'root', 104: 'avahi', 986: 'picontrol', 990: 'caddy', 991: 'finch-studio', 993: 'linnet', 994: 'calibre-web', 995: 'pihole' };
  const portsList: Obj[] = (
    [
      ['tcp', 22, ['0.0.0.0', '::'], false, 0, 'ssh.service', ['sshd'], 'exact'],
      ['tcp', 53, ['0.0.0.0', '::'], false, 995, 'pihole-FTL.service', ['pihole-FTL'], 'exact'],
      ['udp', 53, ['0.0.0.0', '::'], false, 995, 'pihole-FTL.service', ['pihole-FTL'], 'likely'],
      ['tcp', 80, ['::'], true, 990, 'caddy.service', ['caddy'], 'exact'],
      ['udp', 123, ['0.0.0.0', '::'], false, 0, null, [], 'none'],
      ['tcp', 443, ['::'], true, 990, 'caddy.service', ['caddy'], 'exact'],
      ['udp', 443, ['::'], false, 990, 'caddy.service', ['caddy'], 'likely'],
      ['udp', 546, ['fe80::a632:78de:69e6:c677'], false, 0, null, [], 'none'],
      ['tcp', 631, ['127.0.0.1', '::1'], false, 0, 'cups.service', ['cupsd'], 'exact'],
      ['tcp', 2019, ['127.0.0.1'], false, 990, 'caddy.service', ['caddy'], 'exact'],
      ['udp', 5335, ['127.0.0.1'], false, 0, 'unbound.service', ['unbound'], 'likely'],
      ['tcp', 5335, ['127.0.0.1'], false, 0, 'unbound.service', ['unbound'], 'exact'],
      ['udp', 5353, ['0.0.0.0', '::'], false, 104, 'avahi-daemon.service', ['avahi-daemon'], 'likely'],
      ['tcp', 6060, ['0.0.0.0', '::'], false, 0, 'docker.service', ['containerd-shim', 'docker-proxy', 'dockerd'], 'exact'],
      ['tcp', 8080, ['0.0.0.0', '::'], false, 995, 'pihole-FTL.service', ['pihole-FTL'], 'exact'],
      ['tcp', 8081, ['::'], true, 986, 'picontrol.service', ['picontrol'], 'exact'],
      ['tcp', 8083, ['0.0.0.0', '::'], false, 994, 'calibre-web.service', ['python3'], 'exact'],
      ['tcp', 25521, ['::'], true, 65499, null, ['finch-radio'], 'exact'],
      ['tcp', 25522, ['::'], true, 991, 'finch-studio.service', ['finch-studio'], 'exact'],
      ['tcp', 25530, ['::'], true, 993, 'linnet-server.service', ['linnet-server'], 'exact'],
      ['udp', 40061, ['0.0.0.0'], false, 104, 'avahi-daemon.service', ['avahi-daemon'], 'likely'],
      ['udp', 51820, ['0.0.0.0', '::'], false, 0, null, [], 'none'],
    ] as [string, number, string[], boolean, number, string | null, string[], string][]
  ).map(([protocol, port, addresses, dual_stack, uid, unit, processes, match]) => ({
    protocol,
    port,
    addresses,
    dual_stack,
    uid,
    user: users[uid] ?? null,
    unit,
    container: port === 25521 ? '3f9a1c2b7d4e' : port === 6060 && docker === 'ok' ? 'c1a90ef004c4' : null,
    container_name: docker !== 'ok' ? null : port === 25521 ? 'finch-radio' : port === 6060 ? 'booklore' : null,
    processes,
    match,
  }));

  // GET /api/containers: the tested Pi's containers and a few more, with
  // figures that wander.
  const containers: Obj[] = [
    {
      id: '3f9a1c2b7d4e8a6f0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f708192a3b4c5d6', name: 'finch-radio', image: 'ghcr.io/example/finch-radio:2.4',
      project: 'finch', service: 'radio', state: 'running', health: 'healthy', exit_code: 0, restart_count: 0, restart_policy: 'unless-stopped',
      created: new Date(boot - 9 * 86400e3).toISOString(), started: new Date(boot + 30e3).toISOString(), finished: null,
      network_mode: 'host', ports: [], networks: [],
      base: { cpu: 1.6, mem: 230, pids: 41, rx: null, tx: null, read: 2e3, write: 40e3 },
    },
    {
      id: 'c1a90ef004c461ee0c38bd4ff98f7ce52ed8c12ad6016ffddc5cbf99b2426d7a', name: 'booklore', image: 'booklore/booklore:latest',
      project: 'booklore', service: 'booklore', state: 'running', health: null, exit_code: 0, restart_count: 0, restart_policy: 'unless-stopped',
      created: new Date(boot - 2 * 86400e3).toISOString(), started: new Date(boot + 40e3).toISOString(), finished: null,
      network_mode: 'booklore_default',
      ports: [{ protocol: 'tcp', private: 6060, public: 6060, ip: '0.0.0.0' }],
      networks: [{ name: 'booklore_default', ipv4: '172.18.0.3', ipv6: null }],
      base: { cpu: 0.8, mem: 610, pids: 26, rx: 40e3, tx: 120e3, read: 1e3, write: 3e3 },
    },
    {
      id: 'c01147f1685f9643a00bbc7b762087593275fe71d9926f7d2589d53756f27400', name: 'mariadb', image: 'mariadb:11',
      project: 'booklore', service: 'mariadb', state: 'running', health: 'healthy', exit_code: 0, restart_count: 1, restart_policy: 'unless-stopped',
      created: new Date(boot - 2 * 86400e3).toISOString(), started: new Date(boot + 35e3).toISOString(), finished: new Date(boot + 20e3).toISOString(),
      network_mode: 'booklore_default',
      ports: [{ protocol: 'tcp', private: 3306, public: null, ip: null }],
      networks: [{ name: 'booklore_default', ipv4: '172.18.0.2', ipv6: null }],
      base: { cpu: 0.4, mem: 180, pids: 9, rx: 30e3, tx: 25e3, read: 500, write: 12e3 },
    },
    {
      id: '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef', name: 'backup', image: 'alpine:3.21',
      project: null, service: null, state: 'exited', health: null, exit_code: 1, restart_count: 0, restart_policy: 'no',
      created: new Date(boot - 5 * 86400e3).toISOString(), started: new Date(Date.now() - 8 * 3600e3).toISOString(),
      finished: new Date(Date.now() - 8 * 3600e3 + 95e3).toISOString(), network_mode: 'bridge', ports: [],
      networks: [{ name: 'bridge', ipv4: null, ipv6: null }], base: null,
    },
  ];
  const totals = new Map<string, [number, number, number, number]>();
  function containersAnswer(): Obj {
    if (docker !== 'ok') return { time: new Date().toISOString(), access: docker, containers: [] };
    const w = () => 0.4 + Math.random() * 1.2;
    const list = containers.map(({ base, ...c }) => {
      if (!base) return { ...c, stats: null };
      const b = base as Obj;
      const t = totals.get(c.id as string) ?? [3e9, 7e8, 2.1e8, 3.3e8];
      const rate = { rx: b.rx == null ? null : (b.rx as number) * w(), tx: b.tx == null ? null : (b.tx as number) * w(), read: (b.read as number) * w(), write: (b.write as number) * w() };
      const next: [number, number, number, number] = [t[0] + rate.read * 2, t[1] + rate.write * 2, t[2] + ((rate.rx ?? 0) * 2) / 8, t[3] + ((rate.tx ?? 0) * 2) / 8];
      totals.set(c.id as string, next);
      const mem = ((b.mem as number) + Math.random() * 10) * 2 ** 20;
      return {
        ...c,
        stats: {
          cpu_percent: Math.round((b.cpu as number) * w() * 10) / 10,
          memory: Math.round(mem),
          mem_percent: Math.round((mem / (8 * 2 ** 30)) * 1000) / 10,
          memory_limit: null,
          pids: b.pids,
          read_bytes: Math.round(next[0]),
          write_bytes: Math.round(next[1]),
          read_bytes_per_s: Math.round(rate.read),
          write_bytes_per_s: Math.round(rate.write),
          rx_bytes: rate.rx == null ? null : Math.round(next[2]),
          tx_bytes: rate.tx == null ? null : Math.round(next[3]),
          rx_bps: rate.rx == null ? null : Math.round(rate.rx),
          tx_bps: rate.tx == null ? null : Math.round(rate.tx),
        },
      };
    });
    return { time: new Date().toISOString(), access: docker, containers: list };
  }

  // GET /api/network: the tested Pi's interfaces (ip -br addr), with Wi-Fi
  // connected for the signal, and traffic that grows on each call.
  const counters = (bytes: number) => ({ bytes, packets: Math.round(bytes / 900), errors: 0, dropped: 0 });
  const addr = (a: string) => {
    const [ip, len] = a.split('/');
    return { addr: ip, prefix_len: Number(len), scope: ip.startsWith('fe80:') ? 'link' : 'global' };
  };
  const nic = (name: string, kind: string, physical: boolean, up: boolean, mac: string | null, addrs: string[], rx: number, tx: number, extra: Obj = {}): Obj => ({
    name,
    kind,
    physical,
    state: up ? 'up' : 'down',
    carrier: up,
    speed_mbps: null,
    duplex: null,
    mtu: 1500,
    mac,
    addresses: addrs.map(addr),
    rx: counters(rx),
    tx: counters(tx),
    wifi: null,
    ...extra,
  });
  let netCalls = 0;
  function networkAnswer(): Obj {
    const g = ++netCalls * 2 ** 20;
    return {
      time: new Date().toISOString(),
      interfaces: [
        nic('eth0', 'ethernet', true, true, '2c:cf:67:e2:b2:5e', ['192.168.0.222/24', 'fdf0:98fc:76ec:437e:a838:864c:762:6ce1/64', 'fe80::a632:78de:69e6:c677/64'], 412 * 2 ** 30 + 3 * g, 38 * 2 ** 30 + g, {
          speed_mbps: 1000,
          duplex: 'full',
          rx: { bytes: 412 * 2 ** 30 + 3 * g, packets: 310_000_000, errors: 0, dropped: 1204 },
        }),
        nic('wlan0', 'wifi', true, true, '2c:cf:67:e2:b2:5f', ['192.168.0.223/24'], 52 * 2 ** 20, 9 * 2 ** 20, { wifi: { signal_dbm: -58 } }),
        nic('wg0', 'vpn', false, true, null, ['10.192.49.1/24'], 3 * 2 ** 30, 7 * 2 ** 30, { state: 'unknown', mtu: 1420 }),
        nic('br-1be2f696a249', 'bridge', false, false, '3a:c6:fc:19:f3:6d', ['10.0.2.1/24'], 0, 0),
        nic('br-bc1bc759d968', 'bridge', false, true, '26:7f:b4:ff:85:1f', ['172.20.0.1/16', 'fe80::247f:b4ff:feff:851f/64'], 2 * 2 ** 30 + g, 5 * 2 ** 30, {}),
        nic('docker0', 'bridge', false, false, '3a:21:f4:a9:52:9f', ['10.0.0.1/24'], 0, 0),
        nic('veth7a0ca9b', 'veth', false, true, 'ae:aa:e0:57:aa:ba', ['fe80::acaa:e0ff:fe57:aaba/64'], 900 * 2 ** 20, 2 * 2 ** 30),
        nic('vethd5a9677', 'veth', false, true, '7e:e8:3c:52:42:64', ['fe80::7ce8:3cff:fe52:4264/64'], 1.1 * 2 ** 30 + g, 3 * 2 ** 30),
      ],
      gateways: [{ interface: 'eth0', addr: '192.168.0.1' }],
      dns: ['192.168.0.1', 'fe80::ca54:4bff:fe92:e710%eth0'],
    };
  }

  function json(res: ServerResponse, code: number, body: unknown) {
    res.statusCode = code;
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify(body));
  }

  async function body(req: IncomingMessage): Promise<string> {
    let s = '';
    for await (const chunk of req) s += chunk;
    return s;
  }

  return {
    name: 'picontrol-mock',
    configureServer(server) {
      const wss = new WebSocketServer({ noServer: true });
      server.httpServer?.on('upgrade', (req, socket, head) => {
        if (!req.url?.endsWith('/api/ws')) return; // Vite's own HMR socket
        if (Date.now() < down) return void socket.destroy();
        wss.handleUpgrade(req, socket, head, (ws) => {
          clients.add(ws);
          ws.on('close', () => clients.delete(ws));
          send(ws, { type: 'config', config });
          send(ws, { type: 'status', status: latest });
        });
      });
      const timer = setInterval(() => {
        if (Date.now() < down) return; // restarting: no samples, a gap in the charts
        latest = status();
        past.push(latest);
        if (past.length > KEEP) past.shift();
        broadcast({ type: 'status', status: latest });
      }, 1000);
      server.httpServer?.on('close', () => clearInterval(timer));
      buildRender().catch((e) => server.config.logger.warn(String(e))); // ahead of the first preview

      server.middlewares.use('/api', async (req, res) => {
        const path = req.url?.split('?')[0] ?? '';
        if (Date.now() < down) return json(res, 503, { error: 'restarting' });
        if (req.method === 'GET' && path === '/info') return json(res, 200, info);
        if (req.method === 'GET' && path === '/config') return json(res, 200, config);
        if (req.method === 'GET' && path === '/update') {
          const on = (config.updates as Obj).check;
          return json(res, 200, on ? updateState : { current: 'mock', checked: false, available: false });
        }
        if (req.method === 'POST' && path === '/update/check') {
          if (!(config.updates as Obj).check) return json(res, 409, { error: 'checking for new versions is off' });
          await new Promise((r) => setTimeout(r, 800)); // GitHub takes a moment
          return json(res, 200, updateState);
        }
        if (req.method === 'GET' && path === '/status') return json(res, 200, latest);
        if (req.method === 'GET' && path === '/processes') return json(res, 200, processesAnswer());
        if (req.method === 'GET' && path === '/containers') return json(res, 200, containersAnswer());
        if (req.method === 'GET' && path === '/network') return json(res, 200, networkAnswer());
        if (req.method === 'GET' && path === '/ports') return json(res, 200, { time: new Date().toISOString(), ports: portsList });
        if (req.method === 'GET' && path === '/connections') return json(res, 200, connectionsList());
        if (req.method === 'POST' && path === '/oled/render') {
          try {
            const ans = await render(await body(req), config, vars);
            return json(res, ans.status, ans.body);
          } catch (e) {
            return json(res, 503, { error: e instanceof Error ? e.message : String(e) });
          }
        }
        if (req.method === 'GET' && path === '/oled/vars') {
          return json(res, 200, { vars: Object.fromEntries(Object.entries(vars).map(([k, v]) => [k, { value: v }])) });
        }
        if (req.method === 'PATCH' && path === '/oled/vars') {
          let patch: any;
          try {
            patch = JSON.parse(await body(req));
          } catch {
            return json(res, 400, { error: 'the patch is not valid JSON' });
          }
          for (const [k, v] of Object.entries(patch?.vars ?? {})) {
            if (v === null) delete vars[k];
            else vars[k] = String(v);
          }
          return json(res, 200, { vars: Object.fromEntries(Object.entries(vars).map(([k, v]) => [k, { value: v }])) });
        }
        if (req.method === 'GET' && path === '/history') {
          const q = new URL(req.url ?? '', 'http://mock').searchParams;
          const num = (name: string, def: number) => (q.has(name) ? Number(q.get(name)) : def);
          const from = num('from', -Infinity);
          const to = num('to', Infinity);
          if (!Number.isInteger(from) && from !== -Infinity) return json(res, 400, { error: 'from must be unix seconds' });
          if (!Number.isInteger(to) && to !== Infinity) return json(res, 400, { error: 'to must be unix seconds' });
          if (from > to) return json(res, 400, { error: 'from is after to' });
          return json(res, 200, historyAnswer(from, to));
        }
        if (req.method === 'GET' && path === '/openapi.yaml') {
          // Read on every request, so the docs page shows edits to the spec.
          const spec = readFileSync(new URL('../../internal/web/openapi.yaml', import.meta.url), 'utf8');
          res.setHeader('Content-Type', 'application/yaml');
          return res.end(spec.replace('\n  version: dev\n', '\n  version: "mock"\n'));
        }
        if (req.method === 'PATCH' && path === '/config') {
          let patch: unknown;
          try {
            patch = JSON.parse(await body(req));
          } catch {
            return json(res, 400, { error: 'the patch is not valid JSON' });
          }
          if (!isObj(patch)) return json(res, 400, { error: 'the patch must be a JSON object' });
          const next = merge(config, patch, defaults());
          const errors = validate(next);
          if (errors.length) return json(res, 400, { error: 'invalid config', errors });
          config = next;
          broadcast({ type: 'config', config });
          return json(res, 200, config);
        }
        const m = path.match(/^\/system\/(\w+)$/);
        if (req.method === 'POST' && m) {
          if (!['poweroff', 'reboot', 'restart'].includes(m[1])) {
            return json(res, 404, { error: `unknown system action ${m[1]}; use poweroff, reboot or restart` });
          }
          // Pretend to go away: restart 3 s, reboot 15 s, power off 60 s.
          const ms = { restart: 3000, reboot: 15000, poweroff: 60000 }[m[1]]!;
          setTimeout(() => {
            down = Date.now() + ms;
            if (m[1] === 'restart') past = []; // picontrol's history lives in memory
            clients.forEach((ws) => ws.terminate());
          }, 300);
          return json(res, 202, { status: m[1] === 'restart' ? 'restarting' : m[1] + ' started' });
        }
        json(res, 404, { error: `no such API route: ${req.method} /api${path}` });
      });
    },
  };
}
