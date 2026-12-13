import type { Config, ConnectionList, ContainerList, FieldError, History, Info, OLEDRenderAnswer, OLEDRenderRequest, OLEDVars, Patch, NetworkInfo, PortList, ProcessList, UpdateState } from './types';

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
  // The server wants a JSON content type on every write, bodiless or not.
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
/** The running processes, busiest first. */
export const getProcesses = () => call<ProcessList>('GET', 'processes');
export const getContainers = () => call<ContainerList>('GET', 'containers');
/** The ports the Pi listens on, with their owners. */
export const getPorts = () => call<PortList>('GET', 'ports');
export const getConnections = () => call<ConnectionList>('GET', 'connections');
/** The network interfaces, default gateways and DNS servers. */
export const getNetwork = () => call<NetworkInfo>('GET', 'network');
export const getConfig = () => call<Config>('GET', 'config');
export const patchConfig = (patch: Patch) => call<Config>('PATCH', 'config', patch);
/** Draws an OLED page, saved or not, as the display would. */
export const renderOLED = (req: OLEDRenderRequest) => call<OLEDRenderAnswer>('POST', 'oled/render', req);
/** The variables scripts have set for custom pages. */
export const getOLEDVars = () => call<OLEDVars>('GET', 'oled/vars');
export const system = (action: 'poweroff' | 'reboot' | 'restart') =>
  call<{ status: string }>('POST', 'system/' + action);
