<script lang="ts">
  import { onMount } from 'svelte';
  import { ArrowLeftRight, EthernetPort, Globe, House, Network, Search, Boxes } from '@lucide/svelte';
  import { APIError, getConnections, getNetwork, getPorts } from '../lib/api';
  import { route } from '../lib/route.svelte';
  import NetConnections from '../lib/NetConnections.svelte';
  import NetInterfaces from '../lib/NetInterfaces.svelte';
  import OwnerCell from '../lib/OwnerCell.svelte';
  import type { ConnectionList, NetworkInfo, Port, PortList } from '../lib/types';

  /** How often the open tab's data is fetched. */
  const POLL_MS = 5000;

  let data = $state<PortList | null>(null);
  let error = $state('');
  let net = $state<NetworkInfo | null>(null);
  let netError = $state('');
  let conns = $state<ConnectionList | null>(null);
  let connsError = $state('');
  let query = $state('');
  let showLocal = $state(true);

  // The view: the ports (#/network), the interfaces (#/network/interfaces)
  // or the connections (#/network/connections). Each fetches only its own
  // data; the ports and connections cost a walk of /proc.
  const view = $derived(route.sub === 'interfaces' || route.sub === 'connections' ? route.sub : 'ports');

  const message = (e: unknown) => (e instanceof APIError ? e.message : String(e));
  let loadingNet = false;
  let loadingPorts = false;
  let loadingConns = false;
  async function load() {
    if (document.hidden) return;
    if (view === 'interfaces' && !loadingNet) {
      loadingNet = true;
      try {
        [net, netError] = [await getNetwork(), ''];
      } catch (e) {
        netError = message(e);
      } finally {
        loadingNet = false;
      }
    } else if (view === 'connections' && !loadingConns) {
      loadingConns = true;
      try {
        [conns, connsError] = [await getConnections(), ''];
      } catch (e) {
        connsError = message(e);
      } finally {
        loadingConns = false;
      }
    } else if (view === 'ports' && !loadingPorts) {
      loadingPorts = true;
      try {
        [data, error] = [await getPorts(), ''];
      } catch (e) {
        error = message(e);
      } finally {
        loadingPorts = false;
      }
    }
  }

  // At once when the view changes, not at the next tick.
  $effect(() => {
    void view;
    load();
  });

  onMount(() => {
    const timer = setInterval(load, POLL_MS);
    const onVisible = () => document.hidden || load();
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  const isLoopback = (a: string) => a.startsWith('127.') || a === '::1';
  const isAny = (a: string) => a === '0.0.0.0' || a === '::';
  /** Listens only on the Pi itself, not reachable from the network. */
  const localOnly = (p: Port) => p.addresses.every(isLoopback);

  function families(p: Port): string[] {
    const v4 = p.dual_stack || p.addresses.some((a) => a.includes('.'));
    const v6 = p.addresses.some((a) => a.includes(':'));
    return [...(v4 ? ['IPv4'] : []), ...(v6 ? ['IPv6'] : [])];
  }

  function matches(p: Port, q: string): boolean {
    return [String(p.port), p.protocol, p.unit ?? '', p.container ?? '', p.container_name ?? '', p.user ?? String(p.uid), ...p.processes, ...p.addresses].some((s) =>
      s.toLowerCase().includes(q),
    );
  }

  const rows = $derived.by(() => {
    if (!data) return [];
    const q = query.trim().toLowerCase();
    return data.ports.filter((p) => (showLocal || !localOnly(p)) && (!q || matches(p, q)));
  });
  const counts = $derived.by(() => {
    const ports = data?.ports ?? [];
    const owners = new Set(ports.map((p) => p.container ?? p.unit).filter(Boolean));
    return {
      tcp: ports.filter((p) => p.protocol === 'tcp').length,
      udp: ports.filter((p) => p.protocol === 'udp').length,
      open: ports.filter((p) => !localOnly(p)).length,
      local: ports.filter(localOnly).length,
      owners: owners.size,
    };
  });
</script>

<div role="tablist" class="tabs tabs-box mb-4 w-fit">
  <a role="tab" href="#/network" class="tab gap-2" class:tab-active={view === 'ports'} aria-selected={view === 'ports'}>
    <Network class="size-4" />Ports
  </a>
  <a role="tab" href="#/network/interfaces" class="tab gap-2" class:tab-active={view === 'interfaces'} aria-selected={view === 'interfaces'}>
    <EthernetPort class="size-4" />Interfaces
  </a>
  <a role="tab" href="#/network/connections" class="tab gap-2" class:tab-active={view === 'connections'} aria-selected={view === 'connections'}>
    <ArrowLeftRight class="size-4" />Connections
  </a>
</div>

{#if view === 'connections'}
  {#if connsError}
    <div role="alert" class="alert alert-error alert-soft mb-4"><span>{connsError}</span></div>
  {/if}
  {#if conns}
    <NetConnections data={conns} />
  {:else if !connsError}
    <div class="flex justify-center py-16"><span class="loading loading-spinner loading-lg"></span></div>
  {/if}
{:else if view === 'interfaces'}
  {#if netError}
    <div role="alert" class="alert alert-error alert-soft mb-4"><span>{netError}</span></div>
  {/if}
  {#if net}
    <NetInterfaces {net} />
  {:else if !netError}
    <div class="flex justify-center py-16"><span class="loading loading-spinner loading-lg"></span></div>
  {/if}
{:else}
  <div class="stats stats-vertical sm:stats-horizontal sm:auto-cols-fr w-full bg-base-100 shadow-sm">
    <div class="stat">
      <div class="stat-figure"><Network class="size-8" /></div>
      <div class="stat-title">Listening ports</div>
      <div class="stat-value tabular-nums">{data?.ports.length ?? '–'}</div>
      <div class="stat-desc">{data ? `${counts.tcp} TCP, ${counts.udp} UDP` : ''}</div>
    </div>
    <div class="stat">
      <div class="stat-figure"><Globe class="size-8" /></div>
      <div class="stat-title">Open to the network</div>
      <div class="stat-value tabular-nums">{data ? counts.open : '–'}</div>
      <div class="stat-desc">{data ? `${counts.local} on the Pi only` : ''}</div>
    </div>
    <div class="stat">
      <div class="stat-figure"><Boxes class="size-8" /></div>
      <div class="stat-title">Services</div>
      <div class="stat-value tabular-nums">{data ? counts.owners : '–'}</div>
      <div class="stat-desc">units and containers</div>
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm mt-4">
    <div class="card-body p-4 gap-3">
      <div class="flex flex-col sm:flex-row sm:items-center gap-2">
        <label class="input input-sm w-full sm:w-80">
          <Search class="size-4 opacity-50" />
          <input type="search" placeholder="Port, service, process, user…" bind:value={query} aria-label="Search ports" />
        </label>
        <label class="flex items-center gap-2 text-sm sm:ml-auto cursor-pointer">
          <input type="checkbox" class="toggle toggle-sm" bind:checked={showLocal} />
          Show ports on the Pi only
        </label>
      </div>

      {#if error}
        <div role="alert" class="alert alert-error alert-soft"><span>{error}</span></div>
      {/if}

      {#if !data}
        {#if !error}<div class="flex justify-center py-16"><span class="loading loading-spinner loading-lg"></span></div>{/if}
      {:else}
        <div class="overflow-x-auto -mx-4">
          <table class="table table-sm">
            <thead>
              <tr>
                <th class="text-right">Port</th>
                <th>Protocol</th>
                <th class="w-full">Service</th>
                <th>Reach</th>
                <th class="hidden sm:table-cell">User</th>
              </tr>
            </thead>
            <tbody>
              {#each rows as p (`${p.protocol}/${p.port}/${p.uid}/${p.unit}/${p.container}`)}
                <tr class="hover:bg-base-200">
                  <td class="text-right align-top whitespace-nowrap">
                    <span class="font-medium tabular-nums">{p.port}</span>
                  </td>
                  <td class="align-top">
                    <span class="badge badge-ghost badge-sm uppercase">{p.protocol}</span>
                  </td>
                  <td class="max-w-0 align-top">
                    <OwnerCell unit={p.unit} container={p.container} containerName={p.container_name} processes={p.processes} match={p.match} />
                    <div class="text-xs opacity-60 sm:hidden mt-0.5">{p.user ?? `UID ${p.uid}`}</div>
                  </td>
                  <td class="align-top whitespace-nowrap">
                    {#if p.addresses.some(isAny)}
                      <div class="flex items-center gap-1"><Globe class="size-3.5 opacity-60" />All interfaces</div>
                    {:else if localOnly(p)}
                      <div class="flex items-center gap-1"><House class="size-3.5 opacity-60" />The Pi only</div>
                    {:else}
                      {#each p.addresses as a (a)}<div class="font-mono text-xs">{a}</div>{/each}
                    {/if}
                    <div class="flex gap-1 mt-0.5">
                      {#each families(p) as f (f)}<span class="badge badge-ghost badge-xs">{f}</span>{/each}
                    </div>
                  </td>
                  <td class="hidden sm:table-cell align-top whitespace-nowrap">
                    {#if p.user}{p.user}{:else}<span class="font-mono opacity-70" title="No name for this UID">{p.uid}</span>{/if}
                  </td>
                </tr>
              {:else}
                <tr><td colspan="5" class="text-center opacity-60 py-6">{query ? `No port matches “${query}”.` : 'No ports.'}</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
        <p class="text-xs opacity-60">
          TCP ports show the service the kernel reports. For UDP it only reports the user, so the service is inferred and marked “likely”.
        </p>
      {/if}
    </div>
  </div>
{/if}
