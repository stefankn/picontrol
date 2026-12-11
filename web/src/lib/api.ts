import type { Config, FieldError, History, Info, Patch, UpdateState } from './types';

/** An error answer from the API. fields lists invalid config values. */
export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly fields: FieldError[] = [],
  ) {
    super(message);
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
  }
  // The server (D6) wants a JSON content type on every write, bodiless or not.
  if (method !== 'GET') {
    init.headers = { 'Content-Type': method === 'PATCH' ? 'application/merge-patch+json' : 'application/json' };
  }
  let res: Response;
  try {
    res = await fetch('api/' + path, init);
  } catch {
    throw new APIError('picontrol is not reachable', 0);
  }
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new APIError(data?.error ?? `${res.status} ${res.statusText}`, res.status, data?.errors ?? []);
  }
  return data as T;
}

export const getInfo = () => call<Info>('GET', 'info');
export const getUpdate = () => call<UpdateState>('GET', 'update');
/** Looks for a newer release now; waits for GitHub. */
export const checkUpdate = () => call<UpdateState>('POST', 'update/check');
/** The status samples of the last hour, those at or after from (unix seconds) if given. */
export const getHistory = (from?: number) => call<History>('GET', 'history' + (from === undefined ? '' : `?from=${from}`));
export const getConfig = () => call<Config>('GET', 'config');
export const patchConfig = (patch: Patch) => call<Config>('PATCH', 'config', patch);
export const system = (action: 'poweroff' | 'reboot' | 'restart') =>
  call<{ status: string }>('POST', 'system/' + action);
