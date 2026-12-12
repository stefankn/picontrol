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
    /** How the tooltip shows a value; the axis format if not given. */
    format?: (v: number) => string;
  };

  /** A sample, or with every value null, a gap the lines break at. */
  type Row = { t: Date; v: (number | boolean | null)[] };

  /** The daisyUI colour in a class like stroke-primary or fill-success/40. */
  function colorOf(cls: string): string {
    const name = cls.split(' ')[0].replace(/^(stroke|fill)-/, '').split('/')[0];
    return `var(--color-${name})`;
  }

  const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
</script>

<script lang="ts">
  import { scaleTime } from 'd3-scale';
  import { curveLinear, curveStepAfter } from 'd3-shape';
  import { Axis, Chart, Highlight, Spline, Svg, Tooltip } from 'layerchart/svg';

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

  const end = $derived(times.length ? times[times.length - 1] : Date.now() / 1000);
  const start = $derived(end - span);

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

  /** The samples in the window, with an empty row where samples are missing. */
  const rows = $derived.by(() => {
    const out: Row[] = [];
    const none = series.map(() => null);
    for (let i = first; i < times.length; i++) {
      if (broken(i)) out.push({ t: new Date(((times[i - 1] + times[i]) / 2) * 1000), v: none });
      out.push({ t: new Date(times[i] * 1000), v: series.map((s) => s.values[i] ?? null) });
    }
    return out;
  });

  /** The lines, with their index into Row.v. */
  const lines = $derived(series.map((s, i) => ({ s, i })).filter(({ s }) => !s.band));
  const bands = $derived(series.map((s, i) => ({ s, i })).filter(({ s }) => s.band));

  /** The stretches of time, in seconds, where a band's values are true. */
  function stretches(s: Series): { from: number; to: number }[] {
    const out: { from: number; to: number }[] = [];
    let from = -1; // index where the current stretch began
    for (let i = first; i <= times.length; i++) {
      const on = i < times.length && s.values[i] === true;
      if (from >= 0 && (!on || broken(i))) {
        out.push({ from: times[from], to: times[i - 1] });
        from = -1;
      }
      if (on && from < 0) from = i;
    }
    return out;
  }

  /** Time labels: three steps back from the newest sample. */
  const timeTicks = $derived([3, 2, 1, 0].map((k) => new Date((end - (span * k) / 3) * 1000)));
  function ago(d: Date): string {
    const min = Math.round((end - d.getTime() / 1000) / 60);
    return min === 0 ? 'now' : `−${min} min`;
  }

  function show(s: Series, v: number | boolean | null): string {
    if (typeof v === 'boolean') return v ? 'on' : 'off';
    if (v == null) return '–';
    return (s.format ?? format)(v);
  }
</script>

<div style:height="{height}px" role="img" aria-label={label}>
  <Chart
    data={rows}
    x={(d: Row) => d.t}
    xScale={scaleTime()}
    xDomain={[new Date(start * 1000), new Date(end * 1000)]}
    y={(d: Row) => (lines.length ? d.v[lines[0].i] : null)}
    yDomain={[min, max]}
    padding={{ left: 36, right: 16, top: 8, bottom: noTimeAxis ? 6 : 22 }}
    tooltipContext={{ mode: 'bisect-x' }}
  >
    {#snippet children({ context })}
      <Svg>
        <Axis placement="left" {ticks} {format} grid rule={false} tickMarks={false} />
        {#if !noTimeAxis}
          <Axis placement="bottom" ticks={timeTicks} format={ago} rule={false} tickMarks={false} />
        {/if}
        {#each bands as { s } (s.label)}
          {#each stretches(s) as r}
            {@const x0 = context.xScale(new Date(r.from * 1000))}
            <rect
              x={x0}
              y={context.height - 6}
              width={Math.max(1, context.xScale(new Date(r.to * 1000)) - x0)}
              height="6"
              class={s.class}
            />
          {/each}
        {/each}
        {#each guides as g}
          {@const gy = context.yScale(g.value)}
          <line x1="0" x2={context.width} y1={gy} y2={gy} class="stroke-base-content/40" stroke-dasharray="4 3" />
          <text x={context.width - 2} y={gy - 3} text-anchor="end" class="fill-base-content/50 text-[10px]">{g.label}</text>
        {/each}
        {#each lines as { s, i } (s.label)}
          <Spline
            x={(d: Row) => d.t}
            y={(d: Row) => d.v[i]}
            defined={(d: Row) => typeof d.v[i] === 'number'}
            curve={s.step ? curveStepAfter : curveLinear}
            class={s.class}
            fill="none"
            stroke-width={2}
            stroke-linejoin="round"
          />
        {/each}
        <Highlight lines />
        {#if context.tooltip.data}
          {@const d = context.tooltip.data as Row}
          {#each lines as { s, i } (s.label)}
            {@const v = d.v[i]}
            {#if typeof v === 'number'}
              <circle cx={context.xScale(d.t)} cy={context.yScale(v)} r="3.5" class="{s.class} fill-base-100" stroke-width="2" />
            {/if}
          {/each}
        {/if}
      </Svg>
      <Tooltip.Root>
        {#snippet children({ data }: { data: Row })}
          <Tooltip.Header value={clock.format(data.t)} />
          <Tooltip.List>
            {#each series as s, i (s.label)}
              <Tooltip.Item label={s.label} value={show(s, data.v[i])} color={colorOf(s.class)} />
            {/each}
          </Tooltip.List>
        {/snippet}
      </Tooltip.Root>
    {/snippet}
  </Chart>
</div>
