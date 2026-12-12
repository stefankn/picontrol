<script lang="ts">
  import { onMount } from 'svelte';
  import { APIError, renderOLED } from './api';
  import type { FieldError, OLEDCustomPage } from './types';

  // The OLED as picontrol draws it, from POST /api/oled/render: a saved or
  // built-in page by name, or a page being edited. It redraws 150 ms after
  // the page changes, every refreshMs for the live figures, and about 8
  // times a second while text scrolls.
  let {
    page,
    customPage,
    scale = 3,
    refreshMs = 2000,
    onerrors,
    onpick,
  }: {
    page?: string;
    customPage?: OLEDCustomPage;
    scale?: number;
    refreshMs?: number;
    /** The errors in customPage, with paths such as custom_page.elements[2].size. */
    onerrors?: (errors: FieldError[]) => void;
    /** A click on the picture, in OLED pixels. */
    onpick?: (x: number, y: number) => void;
  } = $props();

  const FRAME_MS = 125;

  let image = $state<string | null>(null);
  let error = $state<string | null>(null);
  let moving = false;
  let start = performance.now(); // page time 0
  let lastDraw = 0;
  let busy = false;
  let seq = 0;

  async function draw() {
    if (busy) return;
    busy = true;
    const my = ++seq;
    const t_ms = Math.min(Math.round(performance.now() - start), 3_600_000);
    const req = customPage ? { custom_page: $state.snapshot(customPage), t_ms } : { page: page ?? '', t_ms };
    try {
      const ans = await renderOLED(req);
      if (my !== seq) return;
      image = ans.image;
      moving = ans.moving;
      error = null;
      onerrors?.([]);
    } catch (e) {
      if (my !== seq) return;
      moving = false;
      error = e instanceof Error ? e.message : String(e);
      onerrors?.(e instanceof APIError ? e.fields : []);
    } finally {
      busy = false;
      lastDraw = performance.now();
    }
  }

  // A new page or edit starts from page time 0.
  $effect(() => {
    JSON.stringify(customPage); // track every field
    void page;
    const t = setTimeout(() => {
      start = performance.now();
      seq++; // drop answers for the old page
      busy = false;
      draw();
    }, 150);
    return () => clearTimeout(t);
  });

  onMount(() => {
    const timer = setInterval(() => {
      if (document.hidden) return;
      const since = performance.now() - lastDraw;
      if ((moving && since >= FRAME_MS) || (refreshMs > 0 && since >= refreshMs)) draw();
    }, FRAME_MS / 2);
    return () => clearInterval(timer);
  });

  function pick(e: MouseEvent) {
    if (!onpick) return;
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const x = Math.floor(((e.clientX - r.left) / r.width) * 128);
    const y = Math.floor(((e.clientY - r.top) / r.height) * 64);
    onpick(Math.min(Math.max(x, 0), 127), Math.min(Math.max(y, 0), 63));
  }
</script>

<div class="inline-flex flex-col gap-1 max-w-full">
  <div class="rounded-box bg-neutral p-2 shadow-inner">
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
    <div
      class="relative bg-black max-w-full"
      style="width: {128 * scale}px; aspect-ratio: 2 / 1"
      class:cursor-crosshair={!!onpick}
      onclick={pick}
      role={onpick ? 'img' : undefined}
      aria-label="OLED preview"
    >
      {#if image}
        <img
          src={image}
          alt="OLED preview"
          class="block w-full h-full"
          class:opacity-40={error !== null}
          style="image-rendering: pixelated"
          draggable="false"
        />
      {/if}
    </div>
  </div>
  {#if error}<p class="text-error text-xs max-w-full" style="width: {128 * scale + 16}px">{error}</p>{/if}
</div>
