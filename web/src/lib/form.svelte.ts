import { untrack } from 'svelte';
import { APIError, patchConfig } from './api';
import { live } from './live.svelte';
import type { Config, FieldError, Patch } from './types';

function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v));
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function equal(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

/**
 * Returns the JSON merge patch (RFC 7396) that turns base into next: objects
 * recurse, anything else that changed is sent whole, and keys that next
 * drops are sent as null. Returns undefined when nothing changed.
 */
export function diff(base: unknown, next: unknown): unknown {
  if (isObject(base) && isObject(next)) {
    const patch: Patch = {};
    for (const k of Object.keys(next)) {
      const d = k in base ? diff(base[k], next[k]) : next[k];
      if (d !== undefined) patch[k] = d;
    }
    for (const k of Object.keys(base)) {
      if (!(k in next)) patch[k] = null;
    }
    return Object.keys(patch).length ? patch : undefined;
  }
  return equal(base, next) ? undefined : next;
}

/**
 * A screen's editable copy of the config. While it has no unsaved changes
 * it follows the live config; save sends only what the screen changed.
 * Create it in a component's script: it sets up effects.
 */
export class ConfigForm {
  base = $state<Config>(clone(live.config!));
  draft = $state<Config>(clone(live.config!));
  dirty = $derived(!equal(this.base, this.draft));
  saving = $state(false);
  errors = $state<FieldError[]>([]);
  error = $state<string | null>(null);
  saved = $state(false);

  constructor(opts: { autosaveMs?: number } = {}) {
    $effect(() => {
      const c = live.config;
      if (c && untrack(() => !this.dirty && !this.saving)) {
        this.base = clone(c);
        this.draft = clone(c);
      }
    });
    if (opts.autosaveMs !== undefined) {
      const ms = opts.autosaveMs;
      $effect(() => {
        if (!this.dirty) return;
        JSON.stringify(this.draft); // track every field of the draft
        const t = setTimeout(() => this.save(), ms);
        return () => clearTimeout(t);
      });
    }
  }

  async save() {
    const patch = diff(this.base, this.draft);
    if (patch === undefined) return;
    const sent = clone(this.draft);
    this.saving = true;
    this.saved = false;
    try {
      const cfg = await patchConfig(patch as Patch);
      live.setConfig(cfg);
      this.errors = [];
      this.error = null;
      this.base = clone(cfg);
      // Changes made while the request was out stay in the draft.
      if (equal(this.draft, sent)) this.draft = clone(cfg);
      this.saved = true;
      setTimeout(() => (this.saved = false), 2000);
    } catch (e) {
      this.errors = e instanceof APIError ? e.fields : [];
      this.error = e instanceof Error ? e.message : String(e);
    } finally {
      this.saving = false;
    }
  }

  reset() {
    this.draft = clone(this.base);
    this.errors = [];
    this.error = null;
  }

  /** The validation message for a config path, such as "fan.trips_c[2]". */
  fieldError(path: string): string | undefined {
    return this.errors.find((e) => e.path === path)?.message;
  }
}
