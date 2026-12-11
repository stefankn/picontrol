<script lang="ts">
  import { RotateCcw, RefreshCw, Power, CircleExclamationPoint } from '@lucide/svelte';
  import { system } from '../lib/api';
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

  type Action = 'restart' | 'reboot' | 'poweroff';
  const actions: Record<Action, { title: string; text: string; button: string; danger: boolean }> = {
    restart: {
      title: 'Restart picontrol?',
      text: 'The service stops and systemd starts it again. This page reconnects by itself.',
      button: 'Restart',
      danger: false,
    },
    reboot: { title: 'Reboot the Pi?', text: 'Everything running on the Pi restarts.', button: 'Reboot', danger: true },
    poweroff: {
      title: 'Shut down the Pi?',
      text: 'The Pi stays off until it is switched on again with the power button.',
      button: 'Shut down',
      danger: true,
    },
  };

  let dialog: HTMLDialogElement;
  let pending = $state<Action>('restart');
  let busy = $state(false);
  let error = $state<string | null>(null);

  function ask(a: Action) {
    pending = a;
    error = null;
    dialog.showModal();
  }

  async function confirm() {
    busy = true;
    try {
      await system(pending);
      live.expectingRestart = pending;
      dialog.close();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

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
    </div>
  </div>

  <SaveBar {form} />

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">About</h2>
      <dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-sm">
        <dt class="opacity-70">Version</dt><dd class="font-mono">{info.version}</dd>
        <dt class="opacity-70">HAT</dt><dd class="font-mono">{info.hat || 'not found'}</dd>
        <dt class="opacity-70">Fan LED</dt><dd>{yesNo(info.fan_led)}</dd>
        <dt class="opacity-70">Vibration switch</dt><dd>{yesNo(info.vibration_switch)}</dd>
      </dl>
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">Power</h2>
      <div class="flex flex-wrap gap-2">
        <button class="btn" onclick={() => ask('restart')}><RotateCcw class="size-4" />Restart picontrol</button>
        <button class="btn btn-warning btn-soft" onclick={() => ask('reboot')}><RefreshCw class="size-4" />Reboot</button>
        <button class="btn btn-error btn-soft" onclick={() => ask('poweroff')}><Power class="size-4" />Shut down</button>
      </div>
    </div>
  </div>
</div>

<dialog bind:this={dialog} class="modal">
  <div class="modal-box">
    <h3 class="text-lg font-bold">{actions[pending].title}</h3>
    <p class="py-4">{actions[pending].text}</p>
    {#if error}
      <div role="alert" class="alert alert-error alert-soft"><CircleExclamationPoint class="size-5" />{error}</div>
    {/if}
    <div class="modal-action">
      <form method="dialog"><button class="btn btn-ghost" disabled={busy}>Cancel</button></form>
      <button class="btn {actions[pending].danger ? 'btn-error' : 'btn-primary'}" disabled={busy} onclick={confirm}>
        {#if busy}<span class="loading loading-spinner loading-sm"></span>{/if}
        {actions[pending].button}
      </button>
    </div>
  </div>
  <form method="dialog" class="modal-backdrop"><button>close</button></form>
</dialog>
