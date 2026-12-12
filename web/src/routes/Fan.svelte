<script lang="ts">
  import FanCurve from '../lib/FanCurve.svelte';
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

  const now = $derived(live.status?.temperature_c ?? null);
  const step = $derived(live.status?.cpu_fan.step ?? null);
  const hyst = $derived(live.info?.fan_hyst_c ?? []);
</script>

<div class="flex flex-col gap-4">
  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <h2 class="card-title text-base">CPU fan curve</h2>
      <p class="text-sm opacity-70">
        The fan goes up one step at each temperature. The kernel steps it down again a little below each one{hyst.length
          ? ', as the dashed line shows'
          : ''}.
      </p>

      <div class="mt-2">
        <FanCurve {trips} {hyst} {unit} {now} {step} minC={MIN_C} maxC={MAX_C} />
      </div>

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
