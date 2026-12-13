<script lang="ts">
  import { Boxes, Cable, EthernetPort, Route, ShieldCheck, Wifi, WifiOff } from '@lucide/svelte';
  import { history, WINDOWS } from './history.svelte';
  import { live } from './live.svelte';
  import TimeChart from './TimeChart.svelte';
  import type { NetInterface, NetworkInfo } from './types';
  import { bitrate, bytes } from './units';

  let { net }: { net: NetworkInfo } = $props();

  const physical = $derived(net.interfaces.filter((i) => i.physical));
  const virtual = $derived(net.interfaces.filter((i) => !i.physical && i.kind !== 'veth'));
  const veths = $derived(net.interfaces.filter((i) => i.kind === 'veth'));
  /** The veths summed into one row. */
  const vethTotal = $derived({
    up: veths.filter((i) => i.state === 'up').length,
    rx: veths.reduce((n, i) => n + i.rx.bytes, 0),
    tx: veths.reduce((n, i) => n + i.tx.bytes, 0),
  });

  /** WireGuard reports "unknown" while it works; it has no carrier of its own. */
  const isUp = (i: NetInterface) => (i.state === 'up' || i.state === 'unknown') && i.carrier;

  function downText(i: NetInterface): string {
    if (i.kind === 'ethernet' && !i.carrier) return 'No cable';
    if (i.kind === 'wifi') return 'Not connected';
    return i.state === 'down' ? 'Down' : i.state;
  }

  function speed(mbps: number): string {
    return mbps >= 1000 ? `${mbps / 1000} Gb/s` : `${mbps} Mb/s`;
  }

  /** Words and bars for a Wi-Fi signal level. */
  function signal(dbm: number): { text: string; bars: number } {
    if (dbm >= -55) return { text: 'Excellent', bars: 4 };
    if (dbm >= -65) return { text: 'Good', bars: 3 };
    if (dbm >= -75) return { text: 'Fair', bars: 2 };
    return { text: 'Weak', bars: 1 };
  }

  const kindLabel: Record<string, string> = {
    ethernet: 'Ethernet',
    wifi: 'Wi-Fi',
    vpn: 'WireGuard',
    bridge: 'Bridge',
    virtual: 'Virtual',
    veth: 'Container link',
  };

  /** The live rates, from the status the WebSocket sends each second. */
  const rate = (i: NetInterface) => live.status?.network.find((r) => r.interface === i.name);

  // The traffic chart: the physical interfaces' total, from the history.
  const h = $derived(history.data);
  let span = $state(900);
  /** The y-axis top: the span's highest rate rounded up to 1, 2 or 5 × 10ⁿ, at least 1 Mb/s. */
  const chartMax = $derived.by(() => {
    const from = (h.time.at(-1) ?? 0) - span;
    let top = 0;
    h.time.forEach((t, k) => {
      if (t >= from) top = Math.max(top, h.net_rx_bps[k] ?? 0, h.net_tx_bps[k] ?? 0);
    });
    let max = 1e6;
    while (max < top) {
      const lead = max / 10 ** Math.floor(Math.log10(max) + 1e-9);
      max *= lead === 2 ? 2.5 : 2;
    }
    return max;
  });

  /** "a", "a and b", "a, b and c". */
  const and = (list: string[]) => (list.length < 2 ? list.join('') : `${list.slice(0, -1).join(', ')} and ${list.at(-1)}`);

  /** The note under the chart, naming only what this Pi has. */
  const chartNote = $derived.by(() => {
    if (!physical.length) return '';
    const names = physical.map((i) => i.name);
    const first = names.length === 1 ? `The traffic of ${names[0]}.` : `${and(names)} together.`;
    const crossing: string[] = [];
    if (net.interfaces.some((i) => i.kind === 'vpn')) crossing.push("WireGuard's");
    if (veths.length) crossing.push("containers'");
    else if (net.interfaces.some((i) => i.kind === 'bridge')) crossing.push("bridges'");
    if (!crossing.length) return first;
    return `${first} ${and(crossing)} traffic passes through ${names.length === 1 ? 'it' : 'them'}, so it's included.`;
  });

  const v4 = (i: NetInterface) => i.addresses.filter((a) => !a.addr.includes(':'));
  const v6 = (i: NetInterface) => i.addresses.filter((a) => a.addr.includes(':'));
  const problems = (i: NetInterface) => i.rx.errors + i.tx.errors + i.rx.dropped + i.tx.dropped;
</script>

{#snippet addressList(list: NetInterface['addresses'])}
  {#each list as a (a.addr)}
    <div class="font-mono text-xs leading-5 break-all" class:opacity-60={a.scope === 'link'} title={a.scope === 'link' ? 'Link-local' : undefined}>
      {a.addr}<span class="opacity-50">/{a.prefix_len}</span>
    </div>
  {/each}
{/snippet}

<div class="grid gap-4 sm:grid-cols-2 items-start">
  {#each physical as i (i.name)}
    {@const up = isUp(i)}
    <div class="card bg-base-100 shadow-sm">
      <div class="card-body p-4 gap-4">
        <div class="flex items-center gap-3">
          <div class="rounded-box p-2 {up ? 'bg-success/10 text-success' : 'bg-base-200 opacity-60'}">
            {#if i.kind === 'wifi'}
              {#if up}<Wifi class="size-5" />{:else}<WifiOff class="size-5" />{/if}
            {:else}
              <EthernetPort class="size-5" />
            {/if}
          </div>
          <div class="min-w-0">
            <h2 class="font-semibold leading-tight">{kindLabel[i.kind] ?? i.kind}</h2>
            <div class="font-mono text-xs opacity-60">{i.name}</div>
          </div>
          <div class="ml-auto text-right text-sm">
            {#if up}
              {#if i.wifi}
                {@const s = signal(i.wifi.signal_dbm)}
                <div class="flex items-center justify-end gap-2">
                  <span class="inline-flex items-end gap-0.5 h-3.5" aria-hidden="true">
                    {#each [1, 2, 3, 4] as b (b)}
                      <span class="w-1 rounded-sm {b <= s.bars ? 'bg-success' : 'bg-base-300'}" style="height: {b * 25}%"></span>
                    {/each}
                  </span>
                  {s.text}
                </div>
                <div class="text-xs opacity-60 tabular-nums">{i.wifi.signal_dbm} dBm</div>
              {:else}
                <div class="text-success">Connected</div>
                {#if i.speed_mbps}<div class="text-xs opacity-60">{speed(i.speed_mbps)}{i.duplex === 'half' ? ', half duplex' : ''}</div>{/if}
              {/if}
            {:else}
              <div class="opacity-60">{downText(i)}</div>
            {/if}
          </div>
        </div>

        {#if up}
          <dl class="grid grid-cols-[5.5rem_1fr] gap-x-3 gap-y-2 text-sm">
            {#if v4(i).length}
              <dt class="opacity-60">IPv4</dt>
              <dd>{@render addressList(v4(i))}</dd>
            {/if}
            {#if v6(i).length}
              <dt class="opacity-60">IPv6</dt>
              <dd>{@render addressList(v6(i))}</dd>
            {/if}
            <dt class="opacity-60">MAC</dt>
            <dd class="font-mono text-xs leading-5">{i.mac ?? '–'}</dd>
            <dt class="opacity-60">MTU</dt>
            <dd class="tabular-nums">{i.mtu}</dd>
            {#if problems(i) > 0}
              <dt class="opacity-60">Problems</dt>
              <dd class="text-warning tabular-nums" title="Since boot">
                {i.rx.errors + i.tx.errors} errors, {i.rx.dropped + i.tx.dropped} dropped
              </dd>
            {/if}
          </dl>

          {@const r = rate(i)}
          <div class="grid grid-cols-2 border-t border-base-200 pt-3 tabular-nums">
            <div>
              <div class="text-xs opacity-60">Receiving</div>
              <div class="text-lg font-semibold">{bitrate(r?.rx_bps)}</div>
              <div class="text-xs opacity-60">{bytes(i.rx.bytes)} since boot</div>
            </div>
            <div>
              <div class="text-xs opacity-60">Sending</div>
              <div class="text-lg font-semibold">{bitrate(r?.tx_bps)}</div>
              <div class="text-xs opacity-60">{bytes(i.tx.bytes)} since boot</div>
            </div>
          </div>
        {:else if i.mac}
          <div class="text-xs opacity-60">MAC <span class="font-mono">{i.mac}</span></div>
        {/if}
      </div>
    </div>
  {/each}
</div>

<div class="card bg-base-100 shadow-sm mt-4">
  <div class="card-body p-4 gap-3">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
      <h2 class="font-semibold">Traffic</h2>
      <span class="flex items-center gap-1 text-sm"><span class="w-3 h-0.5 bg-primary"></span>Received</span>
      <span class="flex items-center gap-1 text-sm"><span class="w-3 h-0.5 bg-accent"></span>Sent</span>
      <div class="join ml-auto">
        {#each WINDOWS as w (w.s)}
          <button class="btn btn-sm join-item" class:btn-active={span === w.s} onclick={() => (span = w.s)}>{w.label}</button>
        {/each}
      </div>
    </div>
    <TimeChart
      label="Traffic of the Pi's own interfaces in bits per second"
      times={h.time}
      {span}
      gap={3 * h.interval_s}
      min={0}
      max={chartMax}
      ticks={[0, chartMax / 2, chartMax]}
      format={(v) => (v === 0 ? '0' : bitrate(v))}
      series={[
        { label: 'Received', values: h.net_rx_bps, class: 'stroke-primary', format: bitrate },
        { label: 'Sent', values: h.net_tx_bps, class: 'stroke-accent', format: bitrate },
      ]}
    />
    {#if chartNote}<p class="text-xs opacity-60">{chartNote}</p>{/if}
  </div>
</div>

{#if net.gateways.length || net.dns.length}
  <div class="card bg-base-100 shadow-sm mt-4">
    <div class="card-body p-4 gap-3">
      <h2 class="font-semibold flex items-center gap-2"><Route class="size-4 opacity-60" />Gateway & DNS</h2>
      <dl class="grid grid-cols-[5.5rem_1fr] gap-x-3 gap-y-2 text-sm">
        <dt class="opacity-60">Gateway</dt>
        <dd>
          {#each net.gateways as g (g.addr)}
            <div class="font-mono text-xs leading-5 break-all">{g.addr.replace(/%.*$/, '')} <span class="font-sans opacity-60">via {g.interface}</span></div>
          {:else}
            <span class="opacity-60">None</span>
          {/each}
        </dd>
        <dt class="opacity-60">DNS</dt>
        <dd>
          {#each net.dns as d (d)}
            <div class="font-mono text-xs leading-5 break-all">{d}</div>
          {:else}
            <span class="opacity-60">None</span>
          {/each}
        </dd>
      </dl>
    </div>
  </div>
{/if}

{#if virtual.length || veths.length}
  <details class="collapse collapse-arrow bg-base-100 shadow-sm mt-4">
    <summary class="collapse-title font-semibold flex items-center gap-2">
      Virtual interfaces
      <span class="badge badge-ghost badge-sm">{virtual.length + veths.length}</span>
    </summary>
    <div class="collapse-content">
      <div class="overflow-x-auto -mx-4">
        <table class="table table-sm">
          <thead>
            <tr>
              <th>Interface</th>
              <th>State</th>
              <th class="w-full">Addresses</th>
              <th class="text-right">Received</th>
              <th class="text-right">Sent</th>
            </tr>
          </thead>
          <tbody class="tabular-nums">
            {#each virtual as i (i.name)}
              {@const r = rate(i)}
              <tr>
                <td class="align-top whitespace-nowrap">
                  <div class="flex items-center gap-3">
                    {#if i.kind === 'vpn'}<ShieldCheck class="size-6 shrink-0 opacity-60" />{:else}<Cable class="size-6 shrink-0 opacity-60" />{/if}
                    <div>
                      <div class="font-mono text-sm">{i.name}</div>
                      <div class="text-xs opacity-60">{kindLabel[i.kind] ?? i.kind}</div>
                    </div>
                  </div>
                </td>
                <td class="align-top">
                  <span class="badge badge-sm {isUp(i) ? 'badge-success badge-soft' : 'badge-ghost'}">{isUp(i) ? 'up' : 'down'}</span>
                </td>
                <td class="align-top max-w-0">
                  {#if i.addresses.length}{@render addressList(i.addresses)}{:else}<span class="opacity-60">–</span>{/if}
                </td>
                <td class="align-top text-right whitespace-nowrap">
                  {bytes(i.rx.bytes)}
                  {#if r}<div class="text-xs opacity-60">{bitrate(r.rx_bps)}</div>{/if}
                </td>
                <td class="align-top text-right whitespace-nowrap">
                  {bytes(i.tx.bytes)}
                  {#if r}<div class="text-xs opacity-60">{bitrate(r.tx_bps)}</div>{/if}
                </td>
              </tr>
            {/each}
            {#if veths.length}
              <tr>
                <td class="align-top whitespace-nowrap">
                  <div class="flex items-center gap-3">
                    <Boxes class="size-6 shrink-0 opacity-60" />
                    <div>
                      <div class="text-sm">{veths.length} container links</div>
                      <div class="text-xs opacity-60">veth</div>
                    </div>
                  </div>
                </td>
                <td class="align-top"><span class="badge badge-sm badge-ghost">{vethTotal.up} up</span></td>
                <td class="align-top text-xs opacity-60">Join containers to the bridges</td>
                <td class="align-top text-right whitespace-nowrap">{bytes(vethTotal.rx)}</td>
                <td class="align-top text-right whitespace-nowrap">{bytes(vethTotal.tx)}</td>
              </tr>
            {/if}
          </tbody>
        </table>
      </div>
    </div>
  </details>
{/if}
