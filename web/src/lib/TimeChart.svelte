<script lang="ts" module>
  /** One line, or with band, an on/off strip along the bottom. */
  export type Series = {
    label: string;
    values: (number | boolean | null)[];
    /** Tailwind classes, such as stroke-primary or fill-success/30. */
    class: string;
    /** Draws the line in steps, for values that jump, like the fan step. */
    step?: boolean;
    /** Draws true values as a strip at the bottom instead of a line. */
    band?: boolean;
  };
</script>

<script lang="ts">
  type Props = {
    /** Unix seconds of each value, oldest first. */
    times: number[];
    series: Series[];
    /** How many seconds back from the newest time the chart shows. */
    span: number;
    min: number;
    max: number;
    ticks: number[];
    format?: (v: number) => string;
    /** Dashed horizontal lines, such as the fan's trip points. */
    guides?: { value: number; label: string }[];
    /** A step between two times longer than this breaks the lines. */
    gap?: number;
    height?: number;
    /** Hides the time labels, for a chart stacked on top of another. */
    noTimeAxis?: boolean;
    label: string;
  };
  let {
    times,
    series,
    span,
    min,
    max,
    ticks,
    format = (v) => String(v),
    guides = [],
    gap = 3,
    height = 140,
    noTimeAxis = false,
    label,
  }: Props = $props();

  const W = 600;
  const PAD = $derived({ l: 40, r: 12, t: 8, b: noTimeAxis ? 6 : 22 });
  const end = $derived(times.length ? times[times.length - 1] : Date.now() / 1000);
  const start = $derived(end - span);
  const x = (t: number) => PAD.l + ((t - start) / span) * (W - PAD.l - PAD.r);
  const y = (v: number) => {
    const c = Math.min(max, Math.max(min, v));
    return height - PAD.b - ((c - min) / (max - min || 1)) * (height - PAD.t - PAD.b);
  };

  /** The index of the first time inside the window. */
  const first = $derived.by(() => {
    let lo = 0;
    let hi = times.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (times[mid] < start) lo = mid + 1;
      else hi = mid;
    }
    return lo;
  });

  /** True when a sample is missing between times i-1 and i. */
  const broken = (i: number) => i > first && times[i] - times[i - 1] > gap;

  function linePath(s: Series): string {
    let d = '';
    let open = false;
    for (let i = first; i < times.length; i++) {
      const v = s.values[i];
      if (typeof v !== 'number') {
        open = false;
        continue;
      }
      const px = x(times[i]).toFixed(1);
      const py = y(v).toFixed(1);
      if (!open || broken(i)) d += `M${px} ${py}`;
      else d += s.step ? `H${px}V${py}` : `L${px} ${py}`;
      open = true;
    }
    return d;
  }

  /** The stretches of time where a band's values are true. */
  function bandRects(s: Series): { x: number; w: number }[] {
    const out: { x: number; w: number }[] = [];
    let from = -1; // index where the current stretch began
    for (let i = first; i <= times.length; i++) {
      const on = i < times.length && s.values[i] === true;
      if (from >= 0 && (!on || broken(i))) {
        out.push({ x: x(times[from]), w: Math.max(1, x(times[i - 1]) - x(times[from])) });
        from = -1;
      }
      if (on && from < 0) from = i;
    }
    return out;
  }

  /** Time labels: three steps back from the newest sample. */
  const timeTicks = $derived([3, 2, 1, 0].map((k) => ({ t: end - (span * k) / 3, k })));
  const ago = (k: number) => (k === 0 ? 'now' : `−${Math.round((span * k) / 3 / 60)} min`);
</script>

<svg viewBox="0 0 {W} {height}" class="w-full" role="img" aria-label={label}>
  {#each ticks as v}
    <line x1={PAD.l} x2={W - PAD.r} y1={y(v)} y2={y(v)} class="stroke-base-300" />
    <text x={PAD.l - 6} y={y(v) + 4} text-anchor="end" class="fill-base-content/60 text-[11px]">{format(v)}</text>
  {/each}
  {#if !noTimeAxis}
    {#each timeTicks as { t, k }}
      <text
        x={x(t)}
        y={height - 6}
        text-anchor={k === 3 ? 'start' : k === 0 ? 'end' : 'middle'}
        class="fill-base-content/60 text-[11px]">{ago(k)}</text
      >
    {/each}
  {/if}
  {#each series.filter((s) => s.band) as s (s.label)}
    {#each bandRects(s) as r}
      <rect x={r.x} y={height - PAD.b - 6} width={r.w} height="6" class={s.class} />
    {/each}
  {/each}
  {#each guides as g}
    <line x1={PAD.l} x2={W - PAD.r} y1={y(g.value)} y2={y(g.value)} class="stroke-base-content/40" stroke-dasharray="4 3" />
    <text x={W - PAD.r - 2} y={y(g.value) - 3} text-anchor="end" class="fill-base-content/50 text-[10px]">{g.label}</text>
  {/each}
  {#each series.filter((s) => !s.band) as s (s.label)}
    <path d={linePath(s)} fill="none" class={s.class} stroke-width="2" stroke-linejoin="round" />
  {/each}
</svg>
