<script lang="ts">
  import { onMount } from 'svelte';
  import { Check, CircleExclamationPoint } from '@lucide/svelte';
  import { ConfigForm } from '../lib/form.svelte';
  import { live } from '../lib/live.svelte';
  import { frame, type RGB } from '../lib/ledPreview';

  // LED changes are saved as they are made, so the case LEDs show them too.
  const form = new ConfigForm({ autosaveMs: 200 });
  const leds = $derived(form.draft.leds);

  const styleNames: Record<string, string> = {
    solid: 'Solid',
    breathing: 'Breathing',
    flow: 'Flow',
    flow_reverse: 'Flow, reversed',
    rainbow: 'Rainbow',
    rainbow_reverse: 'Rainbow, reversed',
    hue_cycle: 'Hue cycle',
  };
  const animated = $derived(leds.style !== 'solid');

  // The preview, drawn in the LEDs' physical order at 50 frames a second.
  let colors = $state<RGB[]>([]);
  onMount(() => {
    const start = performance.now();
    let last = 0;
    let raf = requestAnimationFrame(function tick(now) {
      if (now - last >= 20) {
        last = now;
        const l = form.draft.leds;
        const chain = frame(l, (now - start) / 1000);
        const order = l.positions.length === chain.length ? l.positions : chain.map((_, i) => i);
        colors = order.map((i) => chain[i]);
      }
      raf = requestAnimationFrame(tick);
    });
    return () => cancelAnimationFrame(raf);
  });

  const css = (c: RGB) => `rgb(${c[0]} ${c[1]} ${c[2]})`;
</script>

<div class="flex flex-col gap-4">
  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4 gap-4">
      <div class="flex items-center justify-between">
        <h2 class="card-title text-base">RGB LEDs</h2>
        <label class="label gap-2">
          <input type="checkbox" class="toggle toggle-primary" bind:checked={form.draft.leds.enable} />
          {leds.enable ? 'On' : 'Off'}
        </label>
      </div>

      <div class="flex justify-center gap-6 rounded-box bg-neutral py-8" aria-label="Preview">
        {#each colors as c, i (i)}
          <div
            class="size-10 rounded-full border border-white/10 transition-none"
            style:background-color={leds.enable ? css(c) : 'transparent'}
            style:box-shadow={leds.enable ? `0 0 24px 4px ${css(c)}` : 'none'}
          ></div>
        {/each}
      </div>

      <div class="grid sm:grid-cols-2 gap-x-6 gap-y-2">
        <fieldset class="fieldset" disabled={!leds.enable}>
          <legend class="fieldset-legend">Effect</legend>
          <select class="select w-full" bind:value={form.draft.leds.style}>
            {#each live.info!.allowed.led_styles as s}
              <option value={s}>{styleNames[s] ?? s}</option>
            {/each}
          </select>
        </fieldset>

        <fieldset
          class="fieldset"
          disabled={!leds.enable || leds.style === 'rainbow' || leds.style === 'rainbow_reverse' || leds.style === 'hue_cycle'}
        >
          <legend class="fieldset-legend">Colour</legend>
          <div class="flex items-center gap-3">
            <input type="color" class="h-10 w-16 cursor-pointer rounded-field" bind:value={form.draft.leds.color} />
            <span class="font-mono text-sm opacity-70">{leds.color}</span>
          </div>
        </fieldset>

        <fieldset class="fieldset" disabled={!leds.enable}>
          <legend class="fieldset-legend">Brightness <span class="opacity-60">{leds.brightness} %</span></legend>
          <input type="range" class="range range-primary range-sm" min="0" max="100" bind:value={form.draft.leds.brightness} />
        </fieldset>

        <fieldset class="fieldset" disabled={!leds.enable || !animated}>
          <legend class="fieldset-legend">Speed <span class="opacity-60">{leds.speed}</span></legend>
          <input type="range" class="range range-primary range-sm" min="0" max="100" bind:value={form.draft.leds.speed} />
        </fieldset>
      </div>

      <div class="h-5 text-sm">
        {#if form.error}
          <span class="text-error flex items-center gap-1"><CircleExclamationPoint class="size-4" />{form.error}</span>
        {:else if form.saving}
          <span class="opacity-60">Saving…</span>
        {:else if form.saved}
          <span class="text-success flex items-center gap-1"><Check class="size-4" />Saved</span>
        {/if}
      </div>
    </div>
  </div>
</div>
