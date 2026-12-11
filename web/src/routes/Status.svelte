<script lang="ts">
  import { Thermometer, Fan, Wind, Cpu, MemoryStick, HardDrive, Usb, Wifi, EthernetPort } from '@lucide/svelte';
  import { live } from '../lib/live.svelte';
  import { bytes, percent, temperature } from '../lib/units';

  const s = $derived(live.status);
  const unit = $derived(live.config!.temperature_unit);
  const fan = $derived(s?.cpu_fan);
  const diskIcon = { nvme: HardDrive, usb: Usb, sd: MemoryStick } as Record<string, typeof Fan>;
</script>

{#if !s}
  <div class="flex justify-center py-24"><span class="loading loading-spinner loading-lg"></span></div>
{:else}
  <div class="grid grid-cols-2 lg:grid-cols-4 gap-4">
    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4">
        <div class="flex items-center gap-2 text-sm opacity-70"><Thermometer class="size-4" />CPU temperature</div>
        <div class="text-3xl font-semibold tabular-nums">{temperature(s.temperature_c, unit)}</div>
      </div>
    </div>

    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4">
        <div class="flex items-center gap-2 text-sm opacity-70">
          <Fan class="size-4 {fan?.step ? 'animate-spin' : ''}" style="animation-duration: {fan?.step ? 1.6 / fan.step : 0}s" />
          CPU fan
        </div>
        {#if fan?.present}
          <div class="text-3xl font-semibold tabular-nums">{fan.rpm ?? '–'} <span class="text-base font-normal opacity-70">rpm</span></div>
          <div class="text-sm opacity-70">step {fan.step ?? '–'} of {fan.max_step ?? '–'}</div>
        {:else}
          <div class="text-lg opacity-70">no fan found</div>
        {/if}
      </div>
    </div>

    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4">
        <div class="flex items-center gap-2 text-sm opacity-70"><Wind class="size-4" />Case fans</div>
        <div class="text-3xl font-semibold">
          {#if s.case_fans.on == null}–{:else if s.case_fans.on}<span class="text-success">on</span>{:else}off{/if}
        </div>
      </div>
    </div>

    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4">
        <div class="flex items-center gap-2 text-sm opacity-70"><Cpu class="size-4" />CPU</div>
        <div class="text-3xl font-semibold tabular-nums">{percent(s.cpu_percent)}</div>
        <progress class="progress progress-primary" value={s.cpu_percent ?? 0} max="100"></progress>
      </div>
    </div>
  </div>

  <div class="grid md:grid-cols-2 gap-4 mt-4">
    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4 gap-3">
        <h2 class="card-title text-base">Storage</h2>
        <div>
          <div class="flex items-center gap-2 text-sm">
            <MemoryStick class="size-4 opacity-70" /><span class="flex-1">Memory</span>
            {#if s.memory}<span class="tabular-nums opacity-70">{bytes(s.memory.used)} of {bytes(s.memory.total)}</span>{/if}
          </div>
          <progress class="progress progress-primary" value={s.memory?.percent ?? 0} max="100"></progress>
        </div>
        {#each s.disks as d (d.name)}
          {@const Icon = diskIcon[d.kind] ?? HardDrive}
          <div>
            <div class="flex items-center gap-2 text-sm">
              <Icon class="size-4 opacity-70" />
              <span class="flex-1">{d.name}{#if d.root}<span class="badge badge-ghost badge-xs ml-2">root</span>{/if}</span>
              <span class="tabular-nums opacity-70">{bytes(d.used)} of {bytes(d.total)}</span>
            </div>
            <progress class="progress {d.percent > 90 ? 'progress-error' : 'progress-primary'}" value={d.percent} max="100"></progress>
          </div>
        {:else}
          <div class="text-sm opacity-70">No disks found.</div>
        {/each}
      </div>
    </div>

    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4 gap-3">
        <h2 class="card-title text-base">Network</h2>
        {#each s.ips as ip (ip.interface + ip.addr)}
          {@const Icon = ip.wifi ? Wifi : EthernetPort}
          <div class="flex items-center gap-2 text-sm">
            <Icon class="size-4 opacity-70" />
            <span class="w-16 opacity-70">{ip.interface}</span>
            <span class="font-mono">{ip.addr}</span>
          </div>
        {:else}
          <div class="text-sm opacity-70">No network address.</div>
        {/each}
      </div>
    </div>
  </div>
{/if}
