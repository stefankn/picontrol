<script lang="ts">
  import { onMount, type Component } from 'svelte';
  import { Activity, Fan, Lightbulb, ListTree, Monitor, Network, Settings, LoaderCircle, BookOpen } from '@lucide/svelte';
  import { live } from './lib/live.svelte';
  import { route } from './lib/route.svelte';
  import Logo from './lib/Logo.svelte';
  import PowerMenu from './lib/PowerMenu.svelte';
  import StatusPage from './routes/Status.svelte';
  import ProcessesPage from './routes/Processes.svelte';
  import NetworkPage from './routes/Network.svelte';
  import FanPage from './routes/Fan.svelte';
  import LEDsPage from './routes/LEDs.svelte';
  import DisplayPage from './routes/Display.svelte';
  import SystemPage from './routes/System.svelte';

  type Tab = { id: string; label: string; icon: typeof Fan; page: Component };
  const tabs: Tab[] = [
    { id: 'status', label: 'Status', icon: Activity, page: StatusPage },
    { id: 'processes', label: 'Processes', icon: ListTree, page: ProcessesPage },
    { id: 'network', label: 'Network', icon: Network, page: NetworkPage },
    { id: 'fan', label: 'Fan', icon: Fan, page: FanPage },
    { id: 'leds', label: 'LEDs', icon: Lightbulb, page: LEDsPage },
    { id: 'display', label: 'Display', icon: Monitor, page: DisplayPage },
    { id: 'system', label: 'System', icon: Settings, page: SystemPage },
  ];

  // Hash routing (#/fan), so the Go file server needs no SPA fallback. The
  // rest of the hash (#/display/edit/home) is a view of the screen.
  function fromHash(): Tab {
    const [id, ...rest] = location.hash.replace(/^#\/?/, '').split('/');
    route.sub = rest.map(decodeURIComponent).join('/');
    return tabs.find((t) => t.id === id) ?? tabs[0];
  }
  let current = $state(fromHash());

  onMount(() => {
    live.start();
    const onHash = () => (current = fromHash());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  });

  const connection = $derived(live.connected ? 'live' : 'connecting');
  const ready = $derived(live.config !== null && live.info !== null);
  const restartText = {
    restart: 'picontrol is restarting…',
    reboot: 'The Pi is rebooting…',
    poweroff: 'The Pi is shutting down. It can be switched on again with the power button.',
  };
</script>

<div class="min-h-screen bg-base-200 pb-20 sm:pb-6">
  <header class="navbar bg-base-100 shadow-sm px-4">
    <div class="navbar-start flex items-center gap-2">
      <Logo class="size-7 shrink-0" />
      <span class="text-lg font-semibold">picontrol</span>
      {#if live.info}<span class="text-xs opacity-60">{live.info.version}</span>{/if}
      {#if live.update?.available}
        <a href="#/system" class="badge badge-soft badge-info badge-sm" title="A new version is available">{live.update.latest} available</a>
      {/if}
    </div>
    <nav class="navbar-center hidden sm:flex">
      <ul class="menu menu-horizontal gap-1 [--menu-active-bg:var(--color-primary)] [--menu-active-fg:var(--color-primary-content)]">
        {#each tabs as t (t.id)}
          <li>
            <a
              href="#/{t.id}"
              class:menu-active={current.id === t.id}
              aria-current={current.id === t.id ? 'page' : undefined}
              title={t.label}
            >
              <t.icon class="size-4" /><span class="hidden md:inline">{t.label}</span>
            </a>
          </li>
        {/each}
      </ul>
    </nav>
    <div class="navbar-end gap-3">
      <span role="status" class="flex items-center gap-2 text-sm" title={connection}>
        <span class="inline-grid *:[grid-area:1/1]">
          {#if !live.connected}<span class="status status-warning animate-ping"></span>{/if}
          <span class="status {live.connected ? 'status-success' : 'status-warning'}"></span>
        </span>
        <span class="max-sm:sr-only">{connection}</span>
      </span>
      <a
        href="api-docs.html"
        target="_blank"
        rel="noopener"
        class="btn btn-ghost btn-circle btn-sm"
        aria-label="API documentation"
        title="API documentation"
      >
        <BookOpen class="size-5" />
      </a>
      <PowerMenu />
    </div>
  </header>

  <main class="mx-auto max-w-4xl p-4">
    {#if live.expectingRestart && !live.connected}
      <div role="alert" class="alert alert-info mb-4">
        <LoaderCircle class="size-5 animate-spin" />
        <span>{restartText[live.expectingRestart]}</span>
      </div>
    {/if}
    {#if ready}
      {#key current.id}
        <current.page />
      {/key}
    {:else}
      <div class="flex justify-center py-24"><span class="loading loading-spinner loading-lg"></span></div>
    {/if}
  </main>

  <nav class="dock sm:hidden">
    {#each tabs as t (t.id)}
      <a href="#/{t.id}" class:dock-active={current.id === t.id} class:text-primary={current.id === t.id} aria-current={current.id === t.id ? 'page' : undefined}>
        <t.icon class="size-5" />
        <span class="dock-label">{t.label}</span>
      </a>
    {/each}
  </nav>
</div>
