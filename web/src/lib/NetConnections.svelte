<script lang="ts">
  // The Network screen's Connections tab: the open TCP connections, grouped
  // by the other end, the port and the owner on the Pi.
  import { ArrowDownLeft, ArrowUpRight, House, Search } from '@lucide/svelte';
  import OwnerCell from './OwnerCell.svelte';
  import { bitrate, bytes } from './units';
  import type { Connection, ConnectionList } from './types';

  let { data }: { data: ConnectionList } = $props();

  let query = $state('');
  let showLocal = $state(false);

  const dirs = {
    in: { icon: ArrowDownLeft, title: 'Incoming: to a port the Pi listens on' },
    out: { icon: ArrowUpRight, title: 'Outgoing: from the Pi to another machine' },
    local: { icon: House, title: 'Within the Pi: both ends are on it' },
  } as const;

  function matches(c: Connection, q: string): boolean {
    return [c.remote, String(c.port), c.direction, c.unit ?? '', c.container ?? '', c.container_name ?? '', c.user ?? String(c.uid), ...c.processes].some((s) =>
      s.toLowerCase().includes(q),
    );
  }

  const rows = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return data.connections.filter((c) => (showLocal || c.direction !== 'local') && (!q || matches(c, q)));
  });

  const counts = $derived.by(() => {
    const sum = (dir: string) => data.connections.filter((c) => c.direction === dir).reduce((n, c) => n + c.count, 0);
    const hosts = (dir: string) => new Set(data.connections.filter((c) => c.direction === dir).map((c) => c.remote)).size;
    return { in: sum('in'), out: sum('out'), local: sum('local'), hostsIn: hosts('in'), hostsOut: hosts('out') };
  });

  const total = (c: Connection) => (c.rx_bytes == null || c.tx_bytes == null ? null : c.rx_bytes + c.tx_bytes);
  const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;
</script>

<div class="stats stats-vertical sm:stats-horizontal sm:auto-cols-fr w-full bg-base-100 shadow-sm">
  <div class="stat">
    <div class="stat-figure"><ArrowDownLeft class="size-8" /></div>
    <div class="stat-title">Incoming</div>
    <div class="stat-value tabular-nums">{counts.in}</div>
    <div class="stat-desc">from {plural(counts.hostsIn, 'machine')}</div>
  </div>
  <div class="stat">
    <div class="stat-figure"><ArrowUpRight class="size-8" /></div>
    <div class="stat-title">Outgoing</div>
    <div class="stat-value tabular-nums">{counts.out}</div>
    <div class="stat-desc">to {plural(counts.hostsOut, 'machine')}</div>
  </div>
  <div class="stat">
    <div class="stat-figure"><House class="size-8" /></div>
    <div class="stat-title">Within the Pi</div>
    <div class="stat-value tabular-nums">{counts.local}</div>
    <div class="stat-desc">each end counted</div>
  </div>
</div>

<div class="card bg-base-100 shadow-sm mt-4">
  <div class="card-body p-4 gap-3">
    <div class="flex flex-col sm:flex-row sm:items-center gap-2">
      <label class="input input-sm w-full sm:w-80">
        <Search class="size-4 opacity-50" />
        <input type="search" placeholder="Address, port, service, process…" bind:value={query} aria-label="Search connections" />
      </label>
      <label class="flex items-center gap-2 text-sm sm:ml-auto cursor-pointer">
        <input type="checkbox" class="toggle toggle-sm" bind:checked={showLocal} />
        Show connections within the Pi
      </label>
    </div>

    <div class="overflow-x-auto -mx-4">
      <table class="table table-sm">
        <thead>
          <tr>
            <th>Other end</th>
            <th class="text-right">Port</th>
            <th class="w-full">Service on the Pi</th>
            <th class="text-right">Traffic</th>
            <th class="hidden sm:table-cell">User</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as c (`${c.direction}/${c.remote}/${c.port}/${c.uid}/${c.unit}/${c.container}`)}
            {@const Dir = dirs[c.direction].icon}
            {@const sum = total(c)}
            <tr class="hover:bg-base-200">
              <td class="align-top whitespace-nowrap">
                <div class="flex items-center gap-2">
                  <span title={dirs[c.direction].title}><Dir class="size-4 opacity-70" /></span>
                  <span class="font-mono text-xs">{c.remote}</span>
                </div>
                {#if c.count > 1}<div class="text-xs opacity-60 ml-6 mt-0.5">{c.count} connections</div>{/if}
              </td>
              <td class="text-right align-top">
                <span class="font-medium tabular-nums">{c.port}</span>
              </td>
              <td class="max-w-0 align-top">
                <OwnerCell unit={c.unit} container={c.container} containerName={c.container_name} processes={c.processes} match={c.match} />
                <div class="text-xs opacity-60 sm:hidden mt-0.5">{c.user ?? `UID ${c.uid}`}</div>
              </td>
              <td class="text-right align-top whitespace-nowrap tabular-nums">
                {#if c.rx_bps == null || c.tx_bps == null}
                  <div class="opacity-60" title="New since the last list: its rate shows at the next">–</div>
                {:else}
                  <div title="Received ↓, sent ↑ over the last seconds">↓ {bitrate(c.rx_bps)} <span class="ml-1">↑ {bitrate(c.tx_bps)}</span></div>
                {/if}
                {#if sum != null}<div class="text-xs opacity-60 mt-0.5">{bytes(sum)} in all</div>{/if}
              </td>
              <td class="hidden sm:table-cell align-top whitespace-nowrap">
                {#if c.user}{c.user}{:else}<span class="font-mono opacity-70" title="No name for this UID">{c.uid}</span>{/if}
              </td>
            </tr>
          {:else}
            <tr>
              <td colspan="5" class="text-center opacity-60 py-6">
                {query ? `No connection matches “${query}”.` : 'No open connections.'}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <p class="text-xs opacity-60">
      Open TCP connections, refreshed every 5 seconds: short ones in between don't show. Containers with their own network show only
      what Docker forwards for them.
    </p>
  </div>
</div>
