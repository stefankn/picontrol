<script lang="ts">
  // The owner of a port or connection: its unit or container, linked to
  // the Processes screen, and its process names.
  import { Container } from '@lucide/svelte';

  let {
    unit,
    container,
    containerName = null,
    processes,
    match,
  }: { unit: string | null; container: string | null; containerName?: string | null; processes: string[]; match: string } = $props();

  const matchText = {
    likely: 'Inferred: the kernel only tells the owner of UDP sockets, so this is the TCP service on the same port or the only service of this user.',
    none: 'Unknown: only the owner user is known.',
  };
</script>

<div class="flex items-center gap-2 min-w-0">
  {#if container}
    <a href="#/processes/search/{encodeURIComponent(container)}" class="badge badge-soft badge-info badge-sm gap-1 max-w-48" title="Container {containerName ?? container}: show its processes">
      <Container class="size-3 shrink-0" /><span class="truncate">{containerName ?? container.slice(0, 7)}</span>
    </a>
  {:else if unit}
    <a href="#/processes/search/{encodeURIComponent(unit)}" class="badge badge-soft badge-sm max-w-48" title="{unit}: show its processes">
      <span class="truncate">{unit.replace(/\.service$/, '')}</span>
    </a>
  {:else if !processes.length}
    <span class="opacity-60" title={matchText.none}>unknown</span>
  {/if}
  {#if match === 'likely'}
    <span class="badge badge-ghost badge-xs cursor-help" title={matchText.likely}>likely</span>
  {/if}
</div>
{#if processes.length}
  <div class="text-xs opacity-60 truncate mt-0.5" title={processes.join(', ')}>{processes.join(', ')}</div>
{/if}
