<script lang="ts">
  import { ChevronUp, ChevronDown } from '@lucide/svelte';
  import { ConfigForm } from '../lib/form.svelte';
  import { live } from '../lib/live.svelte';
  import SaveBar from '../lib/SaveBar.svelte';
  import type { OLEDPage } from '../lib/types';

  const form = new ConfigForm();
  const oled = $derived(form.draft.oled);

  const pageNames: Record<string, [string, string]> = {
    mix: ['Overview', 'An IP address, CPU use and temperature, memory'],
    performance: ['Performance', 'CPU use, temperature, memory and fan speed'],
    ips: ['Network', 'The IP addresses, three at a time'],
    disk: ['Disks', 'The use of each disk, three at a time'],
  };

  // Custom pages are made through the API for now; they are listed here as
  // custom:<name>.
  const CUSTOM = 'custom:';
  const customIds = $derived(Object.keys(oled.custom_pages).map((name) => CUSTOM + name));

  function label(id: OLEDPage): [string, string] {
    if (id.startsWith(CUSTOM)) {
      const n = oled.custom_pages[id.slice(CUSTOM.length)]?.elements.length ?? 0;
      return [id.slice(CUSTOM.length), `Custom page · ${n} ${n === 1 ? 'element' : 'elements'}`];
    }
    return pageNames[id] ?? [id, ''];
  }

  // The shown pages in their order, then the hidden ones.
  const rows = $derived([
    ...oled.pages.map((p) => ({ id: p, shown: true })),
    ...[...live.info!.allowed.oled_pages, ...customIds]
      .filter((p) => !oled.pages.includes(p))
      .map((p) => ({ id: p, shown: false })),
  ]);

  function toggle(id: OLEDPage, shown: boolean) {
    const pages = form.draft.oled.pages;
    form.draft.oled.pages = shown ? [...pages, id] : pages.filter((p) => p !== id);
  }

  function move(i: number, by: number) {
    const pages = [...form.draft.oled.pages];
    [pages[i], pages[i + by]] = [pages[i + by], pages[i]];
    form.draft.oled.pages = pages;
  }

  const err = (k: string) => form.fieldError('oled.' + k);

  // The config has no sleep switch: a timeout of 0 means the display never
  // sleeps. The toggle sets 0 and brings back the last timeout when turned on.
  const DEFAULT_SLEEP_S = 10;
  let lastSleepS = $state(DEFAULT_SLEEP_S);
  $effect.pre(() => {
    if (oled.sleep_timeout_s > 0) lastSleepS = oled.sleep_timeout_s;
  });
  const sleepOn = $derived(oled.sleep_timeout_s !== 0);
  function setSleepOn(on: boolean) {
    form.draft.oled.sleep_timeout_s = on ? lastSleepS : 0;
  }
  // While sleep is off, the field shows the timeout it would come back with.
  function getSleepSeconds() {
    return sleepOn ? oled.sleep_timeout_s : lastSleepS;
  }
  function setSleepSeconds(s: number) {
    form.draft.oled.sleep_timeout_s = s;
  }
</script>

<div class="flex flex-col gap-4">
  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <div class="flex items-center justify-between">
        <h2 class="card-title text-base">OLED display</h2>
        <label class="label gap-2">
          <input type="checkbox" class="toggle toggle-primary" bind:checked={form.draft.oled.enable} />
          {oled.enable ? 'On' : 'Off'}
        </label>
      </div>

      <div class="grid sm:grid-cols-2 gap-x-6">
        <fieldset class="fieldset" disabled={!oled.enable}>
          <legend class="fieldset-legend">Rotation</legend>
          <select class="select w-full" bind:value={form.draft.oled.rotation}>
            {#each live.info!.allowed.oled_rotations as r}
              <option value={r}>{r === 0 ? 'Normal' : `Turned ${r}°`}</option>
            {/each}
          </select>
          {#if err('rotation')}<p class="label text-error">{err('rotation')}</p>{/if}
        </fieldset>

        <fieldset class="fieldset" disabled={!oled.enable}>
          <legend class="fieldset-legend">Scroll every</legend>
          <label class="input w-full" class:input-error={err('scroll_interval_s')}>
            <input type="number" min="1" bind:value={form.draft.oled.scroll_interval_s} />
            <span class="opacity-60">s</span>
          </label>
          <p class="label whitespace-normal">
            {#if err('scroll_interval_s')}<span class="text-error">{err('scroll_interval_s')}</span>
            {:else}How long each group of IPs or disks is shown.{/if}
          </p>
        </fieldset>
      </div>
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm">
    <fieldset class="card-body p-4" disabled={!oled.enable}>
      <h2 class="card-title text-base">Sleep</h2>
      <div class="flex items-center justify-between gap-4 py-2">
        <label for="sleep-on">
          <div>Sleep</div>
          <div class="text-xs opacity-60">Turn the display off after a while. The power button wakes it.</div>
        </label>
        <input id="sleep-on" type="checkbox" class="toggle toggle-primary" bind:checked={() => sleepOn, setSleepOn} />
      </div>
      <div class="flex items-center justify-between gap-4 py-2 border-t border-base-200" class:opacity-50={!sleepOn}>
        <label for="sleep-after">Sleep after</label>
        <label class="input w-32" class:input-error={err('sleep_timeout_s')}>
          <input id="sleep-after" type="number" min="1" max="3600" disabled={!sleepOn} bind:value={getSleepSeconds, setSleepSeconds} />
          <span class="opacity-60">s</span>
        </label>
      </div>
      {#if err('sleep_timeout_s')}<p class="text-error text-sm">{err('sleep_timeout_s')}</p>{/if}
    </fieldset>
  </div>

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">Pages</h2>
      <p class="text-sm opacity-70">The display shows the ticked pages in this order. The button actions on the System tab move between them.</p>
      <ul class="list">
        {#each rows as row, i (row.id)}
          <li class="list-row items-center py-2" class:opacity-50={!row.shown}>
            <input
              type="checkbox"
              class="checkbox checkbox-primary"
              checked={row.shown}
              disabled={row.shown && oled.pages.length === 1}
              onchange={(e) => toggle(row.id, e.currentTarget.checked)}
              aria-label="Show {label(row.id)[0]}"
            />
            <div>
              <div>{label(row.id)[0]}</div>
              <div class="text-xs opacity-60">{label(row.id)[1]}</div>
              {#if row.shown && err(`pages[${i}]`)}<div class="text-xs text-error">{err(`pages[${i}]`)}</div>{/if}
            </div>
            {#if row.shown}
              <div class="flex">
                <button class="btn btn-ghost btn-square btn-sm" aria-label="Move up" disabled={i === 0} onclick={() => move(i, -1)}>
                  <ChevronUp class="size-4" />
                </button>
                <button
                  class="btn btn-ghost btn-square btn-sm"
                  aria-label="Move down"
                  disabled={i === oled.pages.length - 1}
                  onclick={() => move(i, 1)}
                >
                  <ChevronDown class="size-4" />
                </button>
              </div>
            {:else}
              <div></div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if err('pages')}<p class="text-error text-sm">{err('pages')}</p>{/if}
    </div>
  </div>

  <SaveBar {form} />
</div>
