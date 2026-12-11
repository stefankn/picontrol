<script lang="ts">
  import { ConfigForm } from '../lib/form.svelte';
  import { live } from '../lib/live.svelte';
  import SaveBar from '../lib/SaveBar.svelte';

  const form = new ConfigForm();
  const info = $derived(live.info!);

  const gestureNames: Record<string, string> = {
    click: 'Click',
    double_click: 'Double click',
    long_press: 'Hold for 2 seconds',
    long_press_released: 'Release after holding',
  };
  const actionNames: Record<string, string> = {
    none: 'Nothing',
    oled_next: 'Next display page',
    oled_prev: 'Previous display page',
    show_shutdown_screen: 'Show "power off" on the display',
    shutdown: 'Shut down',
    reboot: 'Reboot',
  };

  const yesNo = (b: boolean) => (b ? 'yes' : 'no');
</script>

<div class="flex flex-col gap-4">
  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <div class="flex items-center justify-between">
        <h2 class="card-title text-base">Power button</h2>
        <label class="label gap-2">
          <input type="checkbox" class="toggle toggle-primary" bind:checked={form.draft.button.enable} />
          {form.draft.button.enable ? 'On' : 'Off'}
        </label>
      </div>
      {#if !form.draft.button.enable}
        <p class="text-sm opacity-70">When it's off, picontrol leaves the button to the system, which handles it as usual.</p>
      {/if}
      <div class="grid sm:grid-cols-2 gap-x-6">
        {#each info.allowed.button_gestures as g}
          {@const err = form.fieldError('button.actions.' + g)}
          <fieldset class="fieldset" disabled={!form.draft.button.enable}>
            <legend class="fieldset-legend">{gestureNames[g] ?? g}</legend>
            <select
              class="select w-full"
              class:select-error={err}
              bind:value={() => form.draft.button.actions[g] ?? 'none', (v) => (form.draft.button.actions[g] = v)}
            >
              {#each info.allowed.button_actions as a}
                <option value={a}>{actionNames[a] ?? a}</option>
              {/each}
            </select>
            {#if err}<p class="label text-error">{err}</p>{/if}
          </fieldset>
        {/each}
      </div>
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">General</h2>
      <fieldset class="fieldset max-w-xs">
        <legend class="fieldset-legend">Temperature unit</legend>
        <div class="join">
          {#each info.allowed.temperature_units as u}
            <input
              type="radio"
              class="join-item btn"
              name="unit"
              aria-label="°{u}"
              value={u}
              bind:group={form.draft.temperature_unit}
            />
          {/each}
        </div>
        <p class="label">Used here and on the display.</p>
      </fieldset>
      <fieldset class="fieldset">
        <legend class="fieldset-legend">New versions</legend>
        <label class="label gap-2">
          <input type="checkbox" class="toggle toggle-primary" bind:checked={form.draft.updates.check} />
          Check for new versions
        </label>
        <p class="label">Asks GitHub for the latest release every few hours. Nothing else is sent.</p>
      </fieldset>
    </div>
  </div>

  <SaveBar {form} />

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">About</h2>
      <dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-sm">
        <dt class="opacity-70">Version</dt>
        <dd>
          <span class="font-mono">{info.version}</span>
          {#if live.update?.available}
            <a class="link link-info ml-2" href={live.update.url} target="_blank" rel="noopener noreferrer">
              {live.update.latest} available
            </a>
            <p class="text-xs opacity-70">Install it on the Pi with <code class="font-mono">sudo picontrol update</code>.</p>
          {/if}
        </dd>
        <dt class="opacity-70">HAT</dt><dd class="font-mono">{info.hat || 'not found'}</dd>
        <dt class="opacity-70">Fan LED</dt><dd>{yesNo(info.fan_led)}</dd>
        <dt class="opacity-70">Vibration switch</dt><dd>{yesNo(info.vibration_switch)}</dd>
        <dt class="opacity-70">Project</dt>
        <dd>
          <a class="link link-primary" href="https://github.com/stefankn/picontrol" target="_blank" rel="noopener noreferrer">
            github.com/stefankn/picontrol
          </a>
        </dd>
        <dt class="opacity-70">API</dt>
        <dd>
          <a class="link link-primary" href="api-docs.html" target="_blank" rel="noopener">Documentation</a>
        </dd>
      </dl>
    </div>
  </div>
</div>

