// The types the API sends, from api.gen.ts, which `just gen-types` generates
// from internal/web/openapi.yaml. Change the spec, not api.gen.ts.

import type { components } from './api.gen';

type Schemas = components['schemas'];

export type Config = Schemas['Config'];
export type Status = Schemas['Status'];
export type History = Schemas['History'];
export type Disk = Schemas['Disk'];
export type IP = Schemas['IP'];
export type Process = Schemas['Process'];
export type ProcessList = Schemas['ProcessList'];
export type Container = Schemas['Container'];
export type ContainerList = Schemas['ContainerList'];
export type Port = Schemas['Port'];
export type PortList = Schemas['PortList'];
export type Connection = Schemas['Connection'];
export type ConnectionList = Schemas['ConnectionList'];
export type NetworkInfo = Schemas['NetworkInfo'];
export type NetInterface = Schemas['NetInterface'];
export type Allowed = Schemas['Allowed'];
export type Info = Schemas['Info'];
export type UpdateState = Schemas['UpdateState'];
export type FieldError = Schemas['FieldError'];
export type OLEDPage = Schemas['OLEDPage'];
export type WSMessage = Schemas['WSMessage'];
export type OLEDCustomPage = Schemas['OLEDCustomPage'];
export type OLEDElement = Schemas['OLEDElement'];
export type OLEDRenderRequest = Schemas['OLEDRenderRequest'];
export type OLEDRenderAnswer = Schemas['OLEDRenderAnswer'];
export type OLEDVars = Schemas['OLEDVars'];

/** A JSON merge patch (RFC 7396) of the config. */
export type Patch = Schemas['ConfigPatch'];
