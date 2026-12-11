// The types the API sends, from api.gen.ts, which `just gen-types` generates
// from internal/web/openapi.yaml (D15). Change the spec, not api.gen.ts.

import type { components } from './api.gen';

type Schemas = components['schemas'];

export type Config = Schemas['Config'];
export type Status = Schemas['Status'];
export type History = Schemas['History'];
export type Disk = Schemas['Disk'];
export type IP = Schemas['IP'];
export type Allowed = Schemas['Allowed'];
export type Info = Schemas['Info'];
export type UpdateState = Schemas['UpdateState'];
export type FieldError = Schemas['FieldError'];
export type OLEDPage = Schemas['OLEDPage'];
export type WSMessage = Schemas['WSMessage'];

/** A JSON merge patch (RFC 7396) of the config. */
export type Patch = Schemas['ConfigPatch'];
