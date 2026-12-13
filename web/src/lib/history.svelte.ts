import { getHistory } from './api';
import { niceMax } from './units';
import type { History, Status } from './types';

/** How much history the UI keeps: what picontrol keeps (internal/history). */
export const KEEP_S = 3600;

/** The spans the history charts can show. */
export const WINDOWS = [
  { s: 300, label: '5 min' },
  { s: 900, label: '15 min' },
  { s: 3600, label: '1 h' },
];

function empty(): History {
  return {
    interval_s: 1,
    time: [],
    temperature_c: [],
    cpu_percent: [],
    memory_percent: [],
    fan_step: [],
    fan_rpm: [],
    case_fans_on: [],
    net_rx_bps: [],
    net_tx_bps: [],
  };
}

/** The traffic charts' axis top: the highest rate in the last span seconds, rounded up, at least 1 Mb/s. */
export function trafficMax(h: History, span: number): number {
  const from = (h.time.at(-1) ?? 0) - span;
  let top = 0;
  h.time.forEach((t, k) => {
    if (t >= from) top = Math.max(top, h.net_rx_bps[k] ?? 0, h.net_tx_bps[k] ?? 0);
  });
  return niceMax(top, 1e6);
}

const columns = ['time', 'temperature_c', 'cpu_percent', 'memory_percent', 'fan_step', 'fan_rpm', 'case_fans_on', 'net_rx_bps', 'net_tx_bps'] as const;

/** The traffic of the Pi's own interfaces, as picontrol sums it for its history (internal/web/history.go). */
export function physicalSum(s: Status, key: 'rx_bps' | 'tx_bps'): number | null {
  const phys = s.network.filter((r) => r.physical);
  if (!phys.length || phys.some((r) => r[key] == null)) return null;
  return phys.reduce((n, r) => n + (r[key] ?? 0), 0);
}

/**
 * The last hour of status samples, in the API's shape: one array per
 * value. It loads from GET /api/history on every WebSocket connect, then
 * grows by the status messages, so it costs one request per connect.
 */
class HistoryStore {
  /** Replaced, not changed, on every update, so charts follow it. */
  data = $state.raw<History>(empty());

  /** Unix seconds of the newest sample before the last connect. */
  #since: number | undefined;

  /** Fetches what the UI hasn't seen; called when the WebSocket opens. */
  load() {
    const since = this.#since;
    getHistory(since === undefined ? undefined : since + 1)
      .then((h) => this.#merge(h, since))
      .catch(() => {});
  }

  /** Remembers where this connection's samples start; called on close. */
  disconnected() {
    const t = this.data.time;
    if (t.length) this.#since = t[t.length - 1];
  }

  /** Adds a status message's values as the newest sample. */
  add(s: Status) {
    const t = Math.floor(Date.parse(s.time) / 1000);
    const d = this.data;
    if (d.time.length && t <= d.time[d.time.length - 1]) return;
    d.time.push(t);
    d.temperature_c.push(s.temperature_c);
    d.cpu_percent.push(s.cpu_percent);
    d.memory_percent.push(s.memory?.percent ?? null);
    d.fan_step.push(s.cpu_fan.step);
    d.fan_rpm.push(s.cpu_fan.rpm);
    d.case_fans_on.push(s.case_fans.on);
    d.net_rx_bps.push(physicalSum(s, 'rx_bps'));
    d.net_tx_bps.push(physicalSum(s, 'tx_bps'));
    this.#publish(d);
  }

  /**
   * Puts fetched samples before the ones the WebSocket has sent since the
   * connect, which may have come first.
   */
  #merge(h: History, since: number | undefined) {
    const d = this.data;
    let at = d.time.length;
    while (at > 0 && (since === undefined || d.time[at - 1] > since)) at--;
    const firstLive = at < d.time.length ? d.time[at] : Infinity;
    let n = 0;
    while (n < h.time.length && h.time[n] < firstLive) n++;
    for (const c of columns) {
      (d[c] as unknown[]).splice(at, 0, ...(h[c] as unknown[]).slice(0, n));
    }
    d.interval_s = h.interval_s;
    this.#publish(d);
  }

  /** Drops samples older than KEEP_S and hands out a new object. */
  #publish(d: History) {
    const newest = d.time[d.time.length - 1];
    let drop = 0;
    while (drop < d.time.length && d.time[drop] < newest - KEEP_S) drop++;
    if (drop > 0) for (const c of columns) (d[c] as unknown[]).splice(0, drop);
    this.data = { ...d };
  }
}

export const history = new HistoryStore();
