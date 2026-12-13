<script lang="ts">
  import { onMount } from 'svelte';
  import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, Container, Cpu, ListTree, MemoryStick, Pause, Play, Search, Flame } from '@lucide/svelte';
  import { APIError, getProcesses } from '../lib/api';
  import ProcContainers from '../lib/ProcContainers.svelte';
  import { live } from '../lib/live.svelte';
  import { route } from '../lib/route.svelte';
  import type { Process, ProcessList } from '../lib/types';
  import { age, bytes, percent } from '../lib/units';

  /** How often the list is fetched, and how many rows show before "Show all". */
  const POLL_MS = 2000;
  const FIRST_ROWS = 50;

  let data = $state<ProcessList | null>(null);
  let error = $state('');
  let paused = $state(false);

  // The view: the processes (#/processes) or, when picontrol may ask
  // Docker, the containers (#/processes/containers). #/processes/search/<q>
  // opens the processes searched, as the Network screen and the containers
  // link; #/processes/<q>, the older form, still does.
  const dockerOK = $derived(live.info?.docker === 'ok');
  const view = $derived(route.sub === 'containers' && dockerOK ? 'containers' : 'processes');
  function searchOf(sub: string): string | null {
    if (sub === '' || sub === 'containers') return null;
    return sub.startsWith('search/') ? sub.slice('search/'.length) : sub;
  }
  let query = $state(searchOf(route.sub) ?? '');
  $effect(() => {
    const q = searchOf(route.sub);
    if (q !== null) {
      query = q;
      open = null;
    }
  });
  let showAll = $state(false);
  /** The PID whose details are open. */
  let open = $state<number | null>(null);

  type Key = 'cpu' | 'mem' | 'name' | 'pid';
  let sort = $state<{ key: Key; desc: boolean }>({ key: 'cpu', desc: true });

  let loading = false;
  async function load() {
    if (loading || paused || document.hidden || view !== 'processes') return;
    loading = true;
    try {
      data = await getProcesses();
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

  // At once when the processes are shown again, not at the next tick.
  $effect(() => {
    if (view === 'processes') load();
  });

  function togglePause() {
    paused = !paused;
    if (!paused) load();
  }

  function sortBy(key: Key) {
    if (sort.key === key) sort.desc = !sort.desc;
    else sort = { key, desc: key === 'cpu' || key === 'mem' };
  }

  const compare: Record<Key, (a: Process, b: Process) => number> = {
    cpu: (a, b) => a.cpu_percent - b.cpu_percent || a.rss - b.rss,
    mem: (a, b) => a.rss - b.rss,
    name: (a, b) => a.name.localeCompare(b.name),
    pid: (a, b) => a.pid - b.pid,
  };

  /** "pid:123" and "ppid:123" select by PID; other text searches. */
  function matches(p: Process, q: string): boolean {
    const m = q.match(/^(pid|ppid):(\d+)$/);
    if (m) return (m[1] === 'pid' ? p.pid : p.ppid) === Number(m[2]);
    return [p.name, p.cmdline, p.user ?? String(p.uid), p.unit ?? '', p.container ?? '', p.container_name ?? ''].some((s) => s.toLowerCase().includes(q));
  }

  const rows = $derived.by(() => {
    if (!data) return [];
    const q = query.trim().toLowerCase();
    const dir = sort.desc ? -1 : 1;
    const by = compare[sort.key];
    return data.processes.filter((p) => !q || matches(p, q)).sort((a, b) => dir * by(a, b) || a.pid - b.pid);
  });
  const shown = $derived(showAll || query.trim() ? rows : rows.slice(0, FIRST_ROWS));
  const busiest = $derived(data?.processes.reduce<Process | null>((top, p) => (!top || p.cpu_percent > top.cpu_percent ? p : top), null));
  const hasChildren = $derived(new Set(data?.processes.map((p) => p.ppid)));

  /** One full core is a quarter of the Pi 5's CPU. */
  function cpuColor(p: number): string {
    return p >= 50 ? 'progress-error' : p >= 25 ? 'progress-warning' : '';
  }

  const states: Record<string, string> = {
    R: 'running',
    S: 'sleeping',
    D: 'waiting for I/O',
    Z: 'zombie',
    T: 'stopped',
    t: 'stopped by a debugger',
    I: 'idle',
    X: 'dead',
  };

  function showOnly(q: string) {
    query = q;
    open = null;
  }
</script>

{#snippet head(key: Key, label: string, cls = '')}
  <th class={cls} aria-sort={sort.key === key ? (sort.desc ? 'descending' : 'ascending') : undefined}>
    <button class="inline-flex items-center gap-1 cursor-pointer hover:text-base-content" class:text-base-content={sort.key === key} onclick={() => sortBy(key)}>
      {label}
      {#if sort.key === key}
        {#if sort.desc}<ArrowDown class="size-3" />{:else}<ArrowUp class="size-3" />{/if}
      {/if}
    </button>
  </th>
{/snippet}

{#snippet badge(p: Process)}
  {#if p.container}
    <span class="badge badge-soft badge-info badge-sm gap-1 max-w-40" title="Container {p.container_name ?? p.container}">
      <Container class="size-3 shrink-0" /><span class="truncate">{p.container_name ?? p.container.slice(0, 7)}</span>
    </span>
  {:else if p.unit}
    <span class="badge badge-soft badge-sm max-w-40" title={p.unit}><span class="truncate">{p.unit.replace(/\.service$/, '')}</span></span>
  {/if}
{/snippet}

{#if dockerOK}
  <div role="tablist" class="tabs tabs-box mb-4 w-fit">
    <a role="tab" href="#/processes" class="tab gap-2" class:tab-active={view === 'processes'} aria-selected={view === 'processes'}>
      <ListTree class="size-4" />Processes
    </a>
    <a role="tab" href="#/processes/containers" class="tab gap-2" class:tab-active={view === 'containers'} aria-selected={view === 'containers'}>
      <Container class="size-4" />Containers
    </a>
  </div>
{/if}

{#if view === 'containers'}
  <ProcContainers />
{:else}
  <div class="stats stats-vertical sm:stats-horizontal sm:auto-cols-fr w-full bg-base-100 shadow-sm">
    <div class="stat">
      <div class="stat-figure"><ListTree class="size-8" /></div>
      <div class="stat-title">Processes</div>
      <div class="stat-value tabular-nums">{data?.total ?? '–'}</div>
      <div class="stat-desc">{data ? `${data.threads} threads` : ''}</div>
    </div>
    <div class="stat">
      <div class="stat-figure"><Cpu class="size-8" /></div>
      <div class="stat-title">CPU</div>
      <div class="stat-value tabular-nums">{percent(live.status?.cpu_percent)}</div>
      <div class="stat-desc"><progress class="progress" value={live.status?.cpu_percent ?? 0} max="100"></progress></div>
    </div>
    <div class="stat">
      <div class="stat-figure"><MemoryStick class="size-8" /></div>
      <div class="stat-title">Memory</div>
      <div class="stat-value tabular-nums">{percent(live.status?.memory?.percent)}</div>
      <div class="stat-desc">{live.status?.memory ? `${bytes(live.status.memory.used)} of ${bytes(live.status.memory.total)}` : ''}</div>
    </div>
    <div class="stat">
      <div class="stat-figure"><Flame class="size-8" /></div>
      <div class="stat-title">Busiest</div>
      <div class="stat-value text-2xl truncate" title={busiest?.cmdline}>{busiest?.name ?? '–'}</div>
      <div class="stat-desc tabular-nums">{busiest ? `${busiest.cpu_percent.toFixed(1)} % CPU` : ''}</div>
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm mt-4">
    <div class="card-body p-4 gap-3">
      <div class="flex flex-col sm:flex-row sm:items-center gap-2">
        <label class="input input-sm w-full sm:w-80">
          <Search class="size-4 opacity-50" />
          <input type="search" placeholder="Name, command, user, unit…" bind:value={query} aria-label="Search processes" />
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

      {#if !data}
        {#if !error}<div class="flex justify-center py-16"><span class="loading loading-spinner loading-lg"></span></div>{/if}
      {:else}
        <div class="overflow-x-auto -mx-4">
          <table class="table table-sm tabular-nums">
            <thead>
              <tr>
                {@render head('name', 'Process', 'w-full')}
                <th class="hidden md:table-cell">Unit</th>
                <th class="hidden sm:table-cell">User</th>
                {@render head('cpu', 'CPU', 'text-right')}
                {@render head('mem', 'Memory', 'text-right')}
                {@render head('pid', 'PID', 'hidden md:table-cell text-right')}
              </tr>
            </thead>
            <tbody>
              {#each shown as p (p.pid)}
                <tr class="hover:bg-base-200" class:bg-base-200={open === p.pid}>
                  <td class="max-w-0">
                    <button class="flex w-full min-w-0 cursor-pointer items-start gap-1 text-left" onclick={() => (open = open === p.pid ? null : p.pid)} aria-expanded={open === p.pid}>
                      {#if open === p.pid}<ChevronDown class="size-4 mt-0.5 shrink-0 opacity-50" />{:else}<ChevronRight class="size-4 mt-0.5 shrink-0 opacity-50" />{/if}
                      <span class="min-w-0 flex-1">
                        <span class="flex items-center gap-2">
                          <span class="font-medium truncate">{p.name}</span>
                          {#if p.state === 'Z' || p.state === 'D'}<span class="badge badge-soft badge-warning badge-xs">{states[p.state]}</span>{/if}
                          <span class="md:hidden">{@render badge(p)}</span>
                        </span>
                        <span class="block font-mono text-xs opacity-60 truncate" title={p.cmdline}>{p.cmdline || '–'}</span>
                      </span>
                    </button>
                  </td>
                  <td class="hidden md:table-cell">{@render badge(p)}</td>
                  <td class="hidden sm:table-cell whitespace-nowrap">
                    {#if p.user}{p.user}{:else}<span class="font-mono opacity-70" title="No name for this UID">{p.uid}</span>{/if}
                  </td>
                  <td class="text-right whitespace-nowrap">
                    <div>{p.cpu_percent.toFixed(1)} %</div>
                    <progress class="progress {cpuColor(p.cpu_percent)} w-16 h-1" value={p.cpu_percent} max="100"></progress>
                  </td>
                  <td class="text-right whitespace-nowrap">
                    <div>{bytes(p.rss)}</div>
                    <div class="text-xs opacity-60">{p.mem_percent.toFixed(1)} %</div>
                  </td>
                  <td class="hidden md:table-cell text-right opacity-70">{p.pid}</td>
                </tr>
                {#if open === p.pid}
                  <tr class="bg-base-200">
                    <td colspan="6" class="max-w-0">
                      <!-- Lined up with the name, after the chevron. -->
                      <div class="pl-5">
                        <dl class="grid grid-cols-2 sm:grid-cols-4 gap-x-6 gap-y-2 text-sm">
                          <div><dt class="text-xs opacity-60">PID</dt><dd>{p.pid}</dd></div>
                          <div>
                            <dt class="text-xs opacity-60">Parent</dt>
                            <dd>
                              {#if p.ppid > 0}
                                <button class="link" onclick={() => showOnly(`pid:${p.ppid}`)}>{data.processes.find((q) => q.pid === p.ppid)?.name ?? 'PID'} {p.ppid}</button>
                              {:else}–{/if}
                            </dd>
                          </div>
                          <div><dt class="text-xs opacity-60">User</dt><dd>{p.user ?? '–'} <span class="opacity-60">({p.uid})</span></dd></div>
                          <div><dt class="text-xs opacity-60">State</dt><dd>{states[p.state] ?? p.state}</dd></div>
                          <div><dt class="text-xs opacity-60">Started</dt><dd title={new Date(p.start).toLocaleString()}>{age(p.start)} ago</dd></div>
                          <div><dt class="text-xs opacity-60">Threads</dt><dd>{p.threads}</dd></div>
                          <div><dt class="text-xs opacity-60">Nice</dt><dd>{p.nice}</dd></div>
                          <div>
                            <dt class="text-xs opacity-60">{p.container ? 'Container' : 'Unit'}</dt>
                            <dd class="truncate">{p.container_name ?? p.container ?? p.unit ?? '–'}</dd>
                          </div>
                        </dl>
                        {#if p.cmdline}
                          <pre class="mt-3 rounded-box bg-base-100 p-2 font-mono text-xs whitespace-pre-wrap break-all">{p.cmdline}</pre>
                        {/if}
                        {#if hasChildren.has(p.pid)}
                          <button class="btn btn-xs mt-3" onclick={() => showOnly(`ppid:${p.pid}`)}>Show its child processes</button>
                        {/if}
                      </div>
                    </td>
                  </tr>
                {/if}
              {:else}
                <tr><td colspan="6" class="text-center opacity-60 py-6">No process matches “{query}”.</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
        {#if shown.length < rows.length}
          <button class="btn btn-sm btn-ghost self-center" onclick={() => (showAll = true)}>Show all {rows.length}</button>
        {/if}
      {/if}
    </div>
  </div>
{/if}
