<script lang="ts">
  import { ArrowDownToLine, ArrowUpFromLine, Thermometer, Fan, Wind, Cpu, MemoryStick, HardDrive, Usb, Wifi, EthernetPort } from '@lucide/svelte';
  import FanHistory from '../lib/FanHistory.svelte';
  import { history, physicalSum, trafficMax, WINDOWS } from '../lib/history.svelte';
  import { live } from '../lib/live.svelte';
  import TimeChart from '../lib/TimeChart.svelte';
  import { bitrate, bytes, percent, temperature } from '../lib/units';

  const s = $derived(live.status);
  const unit = $derived(live.config!.temperature_unit);
  const fan = $derived(s?.cpu_fan);
  const h = $derived(history.data);
  const gap = $derived(3 * h.interval_s);
  let span = $state(900);

  /** The RPM axis: up to the fastest speed in the hour, in thousands. */
  const rpmMax = $derived(Math.max(1000, Math.ceil(Math.max(0, ...h.fan_rpm.map((r) => r ?? 0)) / 1000) * 1000));
  const rpmTicks = $derived.by(() => {
    const step = rpmMax > 4000 ? 2000 : 1000;
    const out: number[] = [];
    for (let v = 0; v <= rpmMax; v += step) out.push(v);
    return out;
  });
  // The Pi's own interfaces together, as the Network screen's chart.
  const rx = $derived(s ? physicalSum(s, 'rx_bps') : null);
  const tx = $derived(s ? physicalSum(s, 'tx_bps') : null);
  const TRAFFIC_SPAN = 300;
  const trafficTop = $derived(trafficMax(h, TRAFFIC_SPAN));
  const diskIcon = { nvme: HardDrive, usb: Usb, sd: MemoryStick } as Record<string, typeof Fan>;
</script>

{#if !s}
  <div class="flex justify-center py-24"><span class="loading loading-spinner loading-lg"></span></div>
{:else}
  <div class="stats stats-vertical lg:stats-horizontal lg:auto-cols-fr w-full bg-base-100 shadow-sm">
    <div class="stat">
      <div class="stat-figure"><Thermometer class="size-8" /></div>
      <div class="stat-title">CPU temperature</div>
      <div class="stat-value tabular-nums">{temperature(s.temperature_c, unit)}</div>
    </div>

    <div class="stat">
      <div class="stat-figure">
        <Fan class="size-8 {fan?.step ? 'animate-spin' : ''}" style="animation-duration: {fan?.step ? 1.6 / fan.step : 0}s" />
      </div>
      <div class="stat-title">CPU fan</div>
      {#if fan?.present}
        <div class="stat-value tabular-nums">{fan.rpm ?? '–'} <span class="text-base font-normal">rpm</span></div>
        <div class="stat-desc">step {fan.step ?? '–'} of {fan.max_step ?? '–'}</div>
      {:else}
        <div class="stat-value">–</div>
        <div class="stat-desc">no fan found</div>
      {/if}
    </div>

    <div class="stat">
      <div class="stat-figure"><Wind class="size-8" /></div>
      <div class="stat-title">Case fans</div>
      <div class="stat-value flex items-center gap-3">
        {#if s.case_fans.on == null}–{:else if s.case_fans.on}<span class="status status-success status-lg"></span>on{:else}<span class="status status-lg"></span>off{/if}
      </div>
    </div>

    <div class="stat">
      <div class="stat-figure"><Cpu class="size-8" /></div>
      <div class="stat-title">CPU</div>
      <div class="stat-value tabular-nums">{percent(s.cpu_percent)}</div>
      <div class="stat-desc"><progress class="progress" value={s.cpu_percent ?? 0} max="100"></progress></div>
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
          <progress class="progress" value={s.memory?.percent ?? 0} max="100"></progress>
        </div>
        {#each s.disks as d (d.name)}
          {@const Icon = diskIcon[d.kind] ?? HardDrive}
          <div>
            <div class="flex items-center gap-2 text-sm">
              <Icon class="size-4 opacity-70" />
              <span class="flex-1">{d.name}{#if d.root}<span class="badge badge-ghost badge-xs ml-2">root</span>{/if}</span>
              <span class="tabular-nums opacity-70">{bytes(d.used)} of {bytes(d.total)}</span>
            </div>
            <progress class="progress {d.percent > 90 ? 'progress-error' : ''}" value={d.percent} max="100"></progress>
          </div>
        {:else}
          <div class="text-sm opacity-70">No disks found.</div>
        {/each}
      </div>
    </div>

    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4 gap-3">
        <div class="flex items-center">
          <h2 class="card-title text-base flex-1">Network</h2>
          <a href="#/network/interfaces" class="link link-hover text-sm">Details →</a>
        </div>
        <div class="grid grid-cols-2 tabular-nums">
          <div>
            <div class="flex items-center gap-1 text-xs opacity-60"><ArrowDownToLine class="size-3.5" />Receiving</div>
            <div class="text-xl font-semibold">{bitrate(rx)}</div>
          </div>
          <div>
            <div class="flex items-center gap-1 text-xs opacity-60"><ArrowUpFromLine class="size-3.5" />Sending</div>
            <div class="text-xl font-semibold">{bitrate(tx)}</div>
          </div>
        </div>
        <TimeChart
          label="Traffic over the last 5 minutes in bits per second"
          times={h.time}
          span={TRAFFIC_SPAN}
          {gap}
          min={0}
          max={trafficTop}
          ticks={[0, trafficTop]}
          format={(v) => (v === 0 ? '0' : bitrate(v))}
          noTimeAxis
          height={70}
          series={[
            { label: 'Received', values: h.net_rx_bps, class: 'stroke-primary', format: bitrate },
            { label: 'Sent', values: h.net_tx_bps, class: 'stroke-accent', format: bitrate },
          ]}
        />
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

  <div class="card bg-base-100 shadow-sm mt-4">
    <div class="card-body p-4 gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="card-title text-base flex-1">History</h2>
        <div class="join">
          {#each WINDOWS as w}
            <button class="btn btn-sm join-item" class:btn-active={span === w.s} onclick={() => (span = w.s)}>
              {w.label}
            </button>
          {/each}
        </div>
      </div>
      <FanHistory {span} {unit} maxStep={fan?.max_step ?? 4} />
      <div class="grid md:grid-cols-2 gap-4">
        <div>
          <div class="text-sm mb-1">CPU fan speed</div>
          <TimeChart
            label="CPU fan speed in rpm"
            times={h.time}
            {span}
            {gap}
            min={0}
            max={rpmMax}
            ticks={rpmTicks}
            format={(v) => (v === 0 ? '0' : `${v / 1000}k`)}
            series={[
              { label: 'Fan speed', values: h.fan_rpm, class: 'stroke-secondary', format: (v) => `${Math.round(v)} rpm` },
            ]}
          />
        </div>
        <div>
          <div class="flex flex-wrap gap-x-4 text-sm mb-1">
            <span class="flex items-center gap-1"><span class="w-3 h-0.5 bg-primary"></span>CPU</span>
            <span class="flex items-center gap-1"><span class="w-3 h-0.5 bg-accent"></span>Memory</span>
          </div>
          <TimeChart
            label="CPU and memory use in percent"
            times={h.time}
            {span}
            {gap}
            min={0}
            max={100}
            ticks={[0, 50, 100]}
            format={(v) => `${v}%`}
            series={[
              { label: 'CPU', values: h.cpu_percent, class: 'stroke-primary', format: percent },
              { label: 'Memory', values: h.memory_percent, class: 'stroke-accent', format: percent },
            ]}
          />
        </div>
      </div>
    </div>
  </div>
{/if}
