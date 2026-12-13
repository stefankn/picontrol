<script lang="ts">
  // The Containers tab of the Processes screen: the Docker containers,
  // grouped by Compose project, with their figures.
  import { onMount } from 'svelte';
  import { Boxes, ChevronDown, ChevronRight, Container as ContainerIcon, Cpu, HeartPulse, MemoryStick, Pause, Play, Search } from '@lucide/svelte';
  import { APIError, getContainers } from './api';
  import type { Container, ContainerList } from './types';
  import { age, bitrate, bytes } from './units';

  /** How often the list is fetched. */
  const POLL_MS = 2000;

  let data = $state<ContainerList | null>(null);
  let error = $state('');
  let paused = $state(false);
  let query = $state('');
  /** The ID whose details are open. */
  let open = $state<string | null>(null);

  let loading = false;
  async function load() {
    if (loading || paused || document.hidden) return;
    loading = true;
    try {
      data = await getContainers();
      error = '';
    } catch (e) {
      error = e instanceof APIError ? e.message : String(e);
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    load();
    const timer = setInterval(load, POLL_MS);
    const onVisible = () => document.hidden || load();
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  function togglePause() {
    paused = !paused;
    if (!paused) load();
  }

  function matches(c: Container, q: string): boolean {
    return [c.name, c.image, c.project ?? '', c.service ?? '', c.id, c.state, c.health ?? ''].some((s) => s.toLowerCase().includes(q));
  }

  const rows = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return (data?.containers ?? []).filter((c) => !q || matches(c, q));
  });

  /** The rows by Compose project, in name order; those without one last. */
  const groups = $derived.by(() => {
    const by = new Map<string, Container[]>();
    for (const c of rows) {
      const key = c.project ?? '';
      by.set(key, [...(by.get(key) ?? []), c]);
    }
    return [...by.entries()].sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)));
  });
  const anyProject = $derived(groups.some(([p]) => p !== ''));

  const summary = $derived.by(() => {
    const list = data?.containers ?? [];
    const running = list.filter((c) => c.state === 'running');
    const sum = (f: (c: Container) => number | null | undefined) => running.reduce((t, c) => t + (f(c) ?? 0), 0);
    return {
      running: running.length,
      total: list.length,
      cpu: sum((c) => c.stats?.cpu_percent),
      memory: sum((c) => c.stats?.memory),
      unhealthy: list.filter((c) => c.health === 'unhealthy').length,
      restarting: list.filter((c) => c.state === 'restarting').length,
    };
  });

  /** The state badge's text and colour. */
  function stateBadge(c: Container): { text: string; cls: string } {
    switch (c.state) {
      case 'running':
        return { text: 'running', cls: 'badge-success' };
      case 'restarting':
        return { text: 'restarting', cls: 'badge-warning' };
      case 'paused':
        return { text: 'paused', cls: 'badge-neutral' };
      case 'exited':
        return c.exit_code === 0 ? { text: 'exited', cls: 'badge-ghost' } : { text: `exited (${c.exit_code})`, cls: 'badge-error' };
      case 'dead':
        return { text: 'dead', cls: 'badge-error' };
    }
    return { text: c.state, cls: 'badge-ghost' };
  }

  const healthBadge: Record<string, string> = {
    healthy: 'badge-success',
    unhealthy: 'badge-error',
    starting: 'badge-info',
  };

  /** One full core is a quarter of the Pi 5's CPU. */
  function cpuColor(p: number): string {
    return p >= 50 ? 'progress-error' : p >= 25 ? 'progress-warning' : '';
  }

  function since(c: Container): string {
    if (c.state === 'running' && c.started) return `up ${age(c.started)}`;
    if (c.finished) return `${age(c.finished)} ago`;
    return `created ${age(c.created)} ago`;
  }

  const rate = (b: number | null | undefined) => (b == null ? '–' : `${bytes(b)}/s`);
</script>

<div class="stats stats-vertical sm:stats-horizontal sm:auto-cols-fr w-full bg-base-100 shadow-sm">
  <div class="stat">
    <div class="stat-figure"><Boxes class="size-8" /></div>
    <div class="stat-title">Running</div>
    <div class="stat-value tabular-nums">{data ? `${summary.running} / ${summary.total}` : '–'}</div>
    <div class="stat-desc">{summary.restarting ? `${summary.restarting} restarting` : 'containers'}</div>
  </div>
  <div class="stat">
    <div class="stat-figure"><Cpu class="size-8" /></div>
    <div class="stat-title">CPU</div>
    <div class="stat-value tabular-nums">{data ? `${summary.cpu.toFixed(1)} %` : '–'}</div>
    <div class="stat-desc">of all cores, together</div>
  </div>
  <div class="stat">
    <div class="stat-figure"><MemoryStick class="size-8" /></div>
    <div class="stat-title">Memory</div>
    <div class="stat-value tabular-nums">{data ? bytes(summary.memory) : '–'}</div>
    <div class="stat-desc">together</div>
  </div>
  <div class="stat">
    <div class="stat-figure"><HeartPulse class="size-8" /></div>
    <div class="stat-title">Unhealthy</div>
    <div class="stat-value tabular-nums" class:text-error={summary.unhealthy > 0}>{data ? summary.unhealthy : '–'}</div>
    <div class="stat-desc">failing their health check</div>
  </div>
</div>

<div class="card bg-base-100 shadow-sm mt-4">
  <div class="card-body p-4 gap-3">
    <div class="flex flex-col sm:flex-row sm:items-center gap-2">
      <label class="input input-sm w-full sm:w-80">
        <Search class="size-4 opacity-50" />
        <input type="search" placeholder="Name, image, project…" bind:value={query} aria-label="Search containers" />
      </label>
      <div class="flex items-center gap-3 sm:ml-auto">
        <span class="text-xs opacity-60">
          {#if paused}paused{:else if data}every {POLL_MS / 1000} s{/if}
        </span>
        <button class="btn btn-sm" onclick={togglePause} aria-pressed={paused}>
          {#if paused}<Play class="size-4" />Resume{:else}<Pause class="size-4" />Pause{/if}
        </button>
      </div>
    </div>

    {#if error}
      <div role="alert" class="alert alert-error alert-soft"><span>{error}</span></div>
    {/if}
    {#if data && data.access !== 'ok'}
      <div role="alert" class="alert alert-warning alert-soft">
        <span>picontrol can't ask Docker any more ({data.access}). Is Docker running?</span>
      </div>
    {/if}

    {#if !data}
      {#if !error}<div class="flex justify-center py-16"><span class="loading loading-spinner loading-lg"></span></div>{/if}
    {:else}
      <div class="overflow-x-auto -mx-4">
        <table class="table table-sm tabular-nums">
          <thead>
            <tr>
              <th class="w-full">Container</th>
              <th class="hidden sm:table-cell">State</th>
              <th class="text-right">CPU</th>
              <th class="text-right">Memory</th>
              <th class="hidden md:table-cell text-right">Network</th>
              <th class="hidden lg:table-cell text-right">Disk</th>
            </tr>
          </thead>
          <tbody>
            {#each groups as [project, list] (project)}
              {#if anyProject}
                <tr>
                  <th colspan="6" class="bg-base-200/50 text-xs font-semibold">
                    {project || 'Not in a Compose project'}
                    <span class="font-normal opacity-60 ml-1">{list.length}</span>
                  </th>
                </tr>
              {/if}
              {#each list as c (c.id)}
                {@const st = stateBadge(c)}
                <tr class="hover:bg-base-200" class:bg-base-200={open === c.id} class:opacity-60={c.state !== 'running' && open !== c.id}>
                  <td class="max-w-0">
                    <button class="flex w-full min-w-0 cursor-pointer items-start gap-1 text-left" onclick={() => (open = open === c.id ? null : c.id)} aria-expanded={open === c.id}>
                      {#if open === c.id}<ChevronDown class="size-4 mt-0.5 shrink-0 opacity-50" />{:else}<ChevronRight class="size-4 mt-0.5 shrink-0 opacity-50" />{/if}
                      <span class="min-w-0 flex-1">
                        <span class="flex items-center gap-2">
                          <span class="font-medium truncate">{c.name}</span>
                          {#if c.health}<span class="badge badge-soft badge-xs {healthBadge[c.health] ?? ''}">{c.health}</span>{/if}
                          <span class="sm:hidden badge badge-soft badge-xs {st.cls}">{st.text}</span>
                        </span>
                        <span class="block font-mono text-xs opacity-60 truncate" title={c.image}>{c.image}</span>
                      </span>
                    </button>
                  </td>
                  <td class="hidden sm:table-cell whitespace-nowrap">
                    <span class="badge badge-soft badge-sm {st.cls}">{st.text}</span>
                    <div class="text-xs opacity-60 mt-0.5">{since(c)}</div>
                  </td>
                  <td class="text-right whitespace-nowrap">
                    {#if c.stats?.cpu_percent != null}
                      <div>{c.stats.cpu_percent.toFixed(1)} %</div>
                      <progress class="progress {cpuColor(c.stats.cpu_percent)} w-16 h-1" value={c.stats.cpu_percent} max="100"></progress>
                    {:else}<span class="opacity-60">–</span>{/if}
                  </td>
                  <td class="text-right whitespace-nowrap">
                    {#if c.stats?.memory != null}
                      <div>{bytes(c.stats.memory)}</div>
                      <div class="text-xs opacity-60">
                        {#if c.stats.memory_limit != null}of {bytes(c.stats.memory_limit)}{:else if c.stats.mem_percent != null}{c.stats.mem_percent.toFixed(1)} %{/if}
                      </div>
                    {:else}<span class="opacity-60">–</span>{/if}
                  </td>
                  <td class="hidden md:table-cell text-right whitespace-nowrap">
                    {#if c.stats?.rx_bps != null || c.stats?.tx_bps != null}
                      <div title="Received ↓, sent ↑ over the last seconds">↓ {bitrate(c.stats?.rx_bps)}</div>
                      <div class="text-xs opacity-60">↑ {bitrate(c.stats?.tx_bps)}</div>
                    {:else if c.network_mode === 'host'}
                      <span class="opacity-60" title="It uses the Pi's own network: its traffic is the Pi's">host</span>
                    {:else}<span class="opacity-60">–</span>{/if}
                  </td>
                  <td class="hidden lg:table-cell text-right whitespace-nowrap">
                    {#if c.stats?.read_bytes_per_s != null || c.stats?.write_bytes_per_s != null}
                      <div title="Read, written over the last seconds">R {rate(c.stats?.read_bytes_per_s)}</div>
                      <div class="text-xs opacity-60">W {rate(c.stats?.write_bytes_per_s)}</div>
                    {:else}<span class="opacity-60">–</span>{/if}
                  </td>
                </tr>
                {#if open === c.id}
                  <tr class="bg-base-200">
                    <td colspan="6" class="max-w-0">
                      <!-- Lined up with the name, after the chevron. -->
                      <div class="pl-5">
                        <dl class="grid grid-cols-2 sm:grid-cols-4 gap-x-6 gap-y-2 text-sm">
                          <div><dt class="text-xs opacity-60">ID</dt><dd class="font-mono truncate" title={c.id}>{c.id.slice(0, 12)}</dd></div>
                          <div>
                            <dt class="text-xs opacity-60">Compose</dt>
                            <dd class="truncate">{c.project ? `${c.project} / ${c.service ?? '–'}` : '–'}</dd>
                          </div>
                          <div><dt class="text-xs opacity-60">State</dt><dd>{st.text}, {since(c)}</dd></div>
                          <div>
                            <dt class="text-xs opacity-60">Restarts</dt>
                            <dd>{c.restart_count} <span class="opacity-60">(policy {c.restart_policy || 'no'})</span></dd>
                          </div>
                          <div><dt class="text-xs opacity-60">Processes and threads</dt><dd>{c.stats?.pids ?? '–'}</dd></div>
                          <div>
                            <dt class="text-xs opacity-60">Disk since start</dt>
                            <dd>
                              {#if c.stats?.read_bytes != null}read {bytes(c.stats.read_bytes)}, written {bytes(c.stats.write_bytes ?? 0)}{:else}–{/if}
                            </dd>
                          </div>
                          <div>
                            <dt class="text-xs opacity-60">Network since start</dt>
                            <dd>
                              {#if c.stats?.rx_bytes != null}↓ {bytes(c.stats.rx_bytes)} ↑ {bytes(c.stats.tx_bytes ?? 0)}{:else}–{/if}
                            </dd>
                          </div>
                          <div><dt class="text-xs opacity-60">Created</dt><dd title={new Date(c.created).toLocaleString()}>{age(c.created)} ago</dd></div>
                          <div class="col-span-2">
                            <dt class="text-xs opacity-60">Networks</dt>
                            <dd>
                              {#each c.networks as n (n.name)}
                                <div class="truncate">{n.name} <span class="font-mono text-xs opacity-70">{[n.ipv4, n.ipv6].filter(Boolean).join(' ')}</span></div>
                              {:else}{c.network_mode || '–'}{/each}
                            </dd>
                          </div>
                          <div class="col-span-2">
                            <dt class="text-xs opacity-60">Ports</dt>
                            <dd class="flex flex-wrap gap-1">
                              {#each c.ports as p (`${p.protocol}/${p.private}/${p.public}/${p.ip}`)}
                                <span class="badge badge-ghost badge-sm font-mono" title={p.public ? `Published on the Pi${p.ip && p.ip !== '0.0.0.0' && p.ip !== '::' ? ` at ${p.ip}` : ''}` : 'Only within Docker'}>
                                  {#if p.public}{p.public} → {/if}{p.private}/{p.protocol}
                                </span>
                              {:else}–{/each}
                            </dd>
                          </div>
                        </dl>
                        {#if c.state === 'running'}
                          <a class="btn btn-xs mt-3" href="#/processes/search/{c.id.slice(0, 12)}"><ContainerIcon class="size-3" />Show its processes</a>
                        {/if}
                      </div>
                    </td>
                  </tr>
                {/if}
              {/each}
            {:else}
              <tr>
                <td colspan="6" class="text-center opacity-60 py-6">{query ? `No container matches “${query}”.` : 'No containers.'}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <p class="text-xs opacity-60">
        Memory is the resident memory of each container's processes, unless the kernel runs with the memory controller. Network traffic is
        a container's own network; those on the Pi's network show "host".
      </p>
    {/if}
  </div>
</div>
