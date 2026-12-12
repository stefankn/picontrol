<script lang="ts">
  import { history } from './history.svelte';
  import TimeChart from './TimeChart.svelte';
  import { toUnit } from './units';

  type Props = {
    span: number;
    unit: string;
    /** Trip points in °C, drawn as dashed lines on the temperature. */
    trips?: number[];
    maxStep?: number;
  };
  let { span, unit, trips = [], maxStep = 4 }: Props = $props();

  const h = $derived(history.data);
  const gap = $derived(3 * h.interval_s);
  const temps = $derived(h.temperature_c.map((c) => (c == null ? null : toUnit(c, unit))));
  const guides = $derived(trips.map((c, i) => ({ value: toUnit(c, unit), label: `step ${i + 1}` })));

  /** A range around what is shown, rounded to whole ticks. */
  const range = $derived.by(() => {
    const start = (h.time[h.time.length - 1] ?? 0) - span;
    let lo = Infinity;
    let hi = -Infinity;
    temps.forEach((v, i) => {
      if (v != null && h.time[i] >= start) {
        lo = Math.min(lo, v);
        hi = Math.max(hi, v);
      }
    });
    for (const g of guides) {
      lo = Math.min(lo, g.value);
      hi = Math.max(hi, g.value);
    }
    if (lo > hi) [lo, hi] = [toUnit(30, unit), toUnit(60, unit)];
    const step = hi - lo > 25 ? 10 : 5;
    const min = Math.floor((lo - 1) / step) * step;
    const max = Math.ceil((hi + 1) / step) * step;
    const ticks: number[] = [];
    for (let v = min; v <= max; v += step) ticks.push(v);
    return { min, max, ticks };
  });

  const stepTicks = $derived(Array.from({ length: maxStep + 1 }, (_, i) => i));
</script>

<div class="flex flex-col gap-1">
  <div class="flex flex-wrap gap-x-4 text-xs opacity-70">
    <span class="flex items-center gap-1"><span class="w-3 h-0.5 bg-primary"></span>Temperature</span>
    <span class="flex items-center gap-1"><span class="w-3 h-0.5 bg-secondary"></span>Fan step</span>
    <span class="flex items-center gap-1"><span class="w-3 h-1.5 bg-success/40"></span>Case fans on</span>
  </div>
  <TimeChart
    label="Temperature"
    times={h.time}
    {span}
    {gap}
    {guides}
    min={range.min}
    max={range.max}
    ticks={range.ticks}
    format={(v) => `${v}°`}
    noTimeAxis
    series={[
      { label: 'Temperature', values: temps, class: 'stroke-primary', format: (v) => `${v.toFixed(1)} °${unit}` },
    ]}
  />
  <TimeChart
    label="Fan step and case fans"
    times={h.time}
    {span}
    {gap}
    height={90}
    min={0}
    max={maxStep}
    ticks={stepTicks}
    series={[
      { label: 'Case fans', values: h.case_fans_on, class: 'fill-success/40', band: true },
      { label: 'Fan step', values: h.fan_step, class: 'stroke-secondary', step: true },
    ]}
  />
</div>
