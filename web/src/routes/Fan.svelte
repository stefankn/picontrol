<script lang="ts">
  import FanHistory from '../lib/FanHistory.svelte';
  import { ConfigForm } from '../lib/form.svelte';
  import { live } from '../lib/live.svelte';
  import SaveBar from '../lib/SaveBar.svelte';
  import { fromUnit, temperature, tenth, toUnit } from '../lib/units';

  const form = new ConfigForm();
  const unit = $derived(form.draft.temperature_unit);
  const trips = $derived(form.draft.fan.trips_c);

  // Limits of the kernel's trip points (internal/hw/cpufan).
  const MIN_C = 30;
  const MAX_C = 90;

  // The step chart: temperature on x, fan step on y.
  const W = 600;
  const H = 180;
  const PAD = { l: 36, r: 12, t: 10, b: 26 };
  const x = (c: number) => PAD.l + ((c - MIN_C) / (MAX_C - MIN_C)) * (W - PAD.l - PAD.r);
  const y = (step: number) => H - PAD.b - (step / 4) * (H - PAD.t - PAD.b);

  const path = $derived.by(() => {
    let d = `M ${x(MIN_C)} ${y(0)}`;
    trips.forEach((t, i) => {
      const tc = Math.min(MAX_C, Math.max(MIN_C, t));
      d += ` H ${x(tc)} V ${y(i + 1)}`;
    });
    return d + ` H ${x(MAX_C)}`;
  });

  const ticks = $derived.by(() => {
    const out: number[] = [];
    for (let c = MIN_C; c <= MAX_C; c += 10) out.push(c);
    return out;
  });

  const now = $derived(live.status?.temperature_c ?? null);
  const step = $derived(live.status?.cpu_fan.step ?? null);
</script>

<div class="flex flex-col gap-4">
  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">CPU fan curve</h2>
      <p class="text-sm opacity-70">
        The fan goes up one step at each temperature. The kernel steps it down again a little below each one.
      </p>

      <svg viewBox="0 0 {W} {H}" class="w-full mt-2" role="img" aria-label="Fan step by temperature">
        {#each [0, 1, 2, 3, 4] as s}
          <line x1={PAD.l} x2={W - PAD.r} y1={y(s)} y2={y(s)} class="stroke-base-300" />
          <text x={PAD.l - 8} y={y(s) + 4} text-anchor="end" class="fill-base-content/60 text-[11px]">{s}</text>
        {/each}
        {#each ticks as c}
          <text x={x(c)} y={H - 8} text-anchor="middle" class="fill-base-content/60 text-[11px]">
            {Math.round(toUnit(c, unit))}°
          </text>
        {/each}
        <path d={path} fill="none" class="stroke-primary" stroke-width="2.5" />
        {#each trips as t, i}
          <circle cx={x(Math.min(MAX_C, Math.max(MIN_C, t)))} cy={y(i + 1)} r="4" class="fill-primary" />
        {/each}
        {#if now !== null}
          {@const nx = x(Math.min(MAX_C, Math.max(MIN_C, now)))}
          <line x1={nx} x2={nx} y1={PAD.t} y2={H - PAD.b} class="stroke-secondary" stroke-dasharray="4 3" />
          <text x={nx + 4} y={PAD.t + 10} class="fill-secondary text-[11px]">
            {temperature(now, unit)}{step !== null ? `, step ${step}` : ''}
          </text>
        {/if}
      </svg>

      <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 mt-2">
        {#each [0, 1, 2, 3] as i}
          {@const err = form.fieldError(`fan.trips_c[${i}]`)}
          <fieldset class="fieldset">
            <legend class="fieldset-legend">Step {i + 1} at</legend>
            <label class="input" class:input-error={err}>
              <input
                type="number"
                step="0.5"
                min={tenth(toUnit(MIN_C, unit))}
                max={tenth(toUnit(MAX_C, unit))}
                bind:value={
                  () => tenth(toUnit(form.draft.fan.trips_c[i], unit)),
                  (v) => {
                    if (typeof v === 'number' && !Number.isNaN(v)) form.draft.fan.trips_c[i] = tenth(fromUnit(v, unit));
                  }
                }
              />
              <span class="opacity-60">°{unit}</span>
            </label>
            {#if err}<p class="label text-error whitespace-normal">{err}</p>{/if}
          </fieldset>
        {/each}
      </div>
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4 gap-3">
      <h2 class="card-title text-base">Last 15 minutes</h2>
      <p class="text-sm opacity-70">The temperature against the steps above, and what the fans did.</p>
      <FanHistory span={900} {unit} {trips} maxStep={live.status?.cpu_fan.max_step ?? 4} />
    </div>
  </div>

  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">Case fans</h2>
      <p class="text-sm opacity-70">The case fans are on or off. They follow the CPU fan's step.</p>
      <fieldset class="fieldset max-w-sm">
        <legend class="fieldset-legend">Run the case fans</legend>
        <select class="select" bind:value={form.draft.fan.case_fan_mode}>
          <option value={0}>Always</option>
          {#each [1, 2, 3, 4] as s}
            <option value={s}>From fan step {s} ({temperature(trips[s - 1], unit, 1)})</option>
          {/each}
        </select>
        {#if form.fieldError('fan.case_fan_mode')}<p class="label text-error">{form.fieldError('fan.case_fan_mode')}</p>{/if}
      </fieldset>
    </div>
  </div>

  <SaveBar {form} />
</div>
