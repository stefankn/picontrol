import { getInfo, getUpdate } from './api';
import { history } from './history.svelte';
import type { Config, Info, Status, UpdateState, WSMessage } from './types';

/**
 * The live state from picontrol: the WebSocket sends the config on connect
 * and after every change, and the status once a second (internal/web/hub.go).
 */
class Live {
  status = $state<Status | null>(null);
  config = $state<Config | null>(null);
  info = $state<Info | null>(null);
  /** The last lookup of the latest release (D14). */
  update = $state<UpdateState | null>(null);
  connected = $state(false);
  /** Set by the System screen while picontrol or the Pi restarts. */
  expectingRestart = $state<'restart' | 'reboot' | 'poweroff' | null>(null);

  #ws: WebSocket | null = null;
  #retry = 500;

  start() {
    this.#connect();
    // picontrol looks for a new release every few hours; ask it now and then
    // so a page left open sees one too.
    setInterval(() => this.#fetchUpdate(), 30 * 60 * 1000);
  }

  #fetchUpdate() {
    getUpdate().then((u) => (this.update = u)).catch(() => {});
  }

  /** Puts a config from a PATCH answer in place before the WebSocket echoes it. */
  setConfig(c: Config) {
    this.config = c;
  }

  #connect() {
    const url = new URL('api/ws', location.href);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(url);
    this.#ws = ws;

    ws.onopen = () => {
      this.connected = true;
      this.#retry = 500;
      // The version changes after an update and restart, so fetch it on
      // every connect.
      getInfo().then((i) => (this.info = i)).catch(() => {});
      this.#fetchUpdate();
      history.load();
      if (this.expectingRestart !== 'poweroff') {
        this.expectingRestart = null;
      }
    };
    ws.onmessage = (ev) => {
      const m: WSMessage = JSON.parse(ev.data);
      if (m.type === 'status') {
        this.status = m.status;
        history.add(m.status);
      }
      else if (m.type === 'config') this.config = m.config;
    };
    ws.onclose = () => {
      if (this.#ws !== ws) return;
      this.connected = false;
      history.disconnected();
      setTimeout(() => this.#connect(), this.#retry);
      this.#retry = Math.min(this.#retry * 2, 5000);
    };
  }
}

export const live = new Live();
