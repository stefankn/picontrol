<script lang="ts">
  // The header's power menu: restart picontrol, reboot or shut down the Pi,
  // each after a confirmation dialog.
  import { RotateCcw, RefreshCw, Power, CircleExclamationPoint } from '@lucide/svelte';
  import { system } from './api';
  import { live } from './live.svelte';

  type Action = 'restart' | 'reboot' | 'poweroff';
  const actions: Record<Action, { label: string; title: string; text: string; button: string; danger: boolean }> = {
    restart: {
      label: 'Restart picontrol',
      title: 'Restart picontrol?',
      text: 'The service stops and systemd starts it again. This page reconnects by itself.',
      button: 'Restart',
      danger: false,
    },
    reboot: {
      label: 'Reboot',
      title: 'Reboot the Pi?',
      text: 'Everything running on the Pi restarts.',
      button: 'Reboot',
      danger: true,
    },
    poweroff: {
      label: 'Shut down',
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
    // The dropdown stays open while it has the focus.
    (document.activeElement as HTMLElement | null)?.blur();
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
</script>

<div class="dropdown dropdown-end">
  <div tabindex="0" role="button" class="btn btn-ghost btn-circle btn-sm" aria-label="Power" title="Power">
    <Power class="size-5" />
  </div>
  <ul tabindex="-1" class="dropdown-content menu bg-base-100 rounded-box z-10 mt-2 w-52 p-2 shadow-sm">
    <li><button onclick={() => ask('restart')}><RotateCcw class="size-4" />{actions.restart.label}</button></li>
    <li><button onclick={() => ask('reboot')}><RefreshCw class="size-4" />{actions.reboot.label}</button></li>
    <li><button class="text-error" onclick={() => ask('poweroff')}><Power class="size-4" />{actions.poweroff.label}</button></li>
  </ul>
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
