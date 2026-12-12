<script lang="ts">
  import { scaleLinear } from 'd3-scale';
  import { curveStepAfter } from 'd3-shape';
  import { Axis, Chart, Highlight, Spline, Svg, Tooltip } from 'layerchart/svg';
  import { temperature, toUnit } from './units';

  type Props = {
    /** The temperatures in °C at which the fan goes to steps 1 to 4. */
    trips: number[];
    /** The kernel's hysteresis of each trip in °C; empty if unknown. */
    hyst: number[];
    unit: string;
    /** The CPU temperature in °C and the fan's step now, if known. */
    now: number | null;
    step: number | null;
    /** The limits of the trip points in °C (internal/hw/cpufan). */
    minC: number;
    maxC: number;
  };
  let { trips, hyst, unit, now, step, minC, maxC }: Props = $props();

  /**
   * One fan step: where it starts going up, and where it ends coming down,
   * on the axis (in the config's unit) and in °C for the tooltip.
   */
  type Row = { step: number; up: number; down: number | null; upC: number; downC: number | null };

  const clamp = (c: number) => Math.min(maxC, Math.max(minC, c));
  const showDown = $derived(hyst.length === trips.length);

  const rows = $derived<Row[]>(
    trips.map((t, i) => ({
      step: i + 1,
      up: toUnit(clamp(t), unit),
      down: showDown ? toUnit(clamp(t - hyst[i]), unit) : null,
      upC: t,
      downC: showDown ? t - hyst[i] : null,
    })),
  );

  /** A step line from the coolest temperature to the hottest, rising at xs. */
  function line(xs: number[]): { c: number; step: number }[] {
    return [
      { c: toUnit(minC, unit), step: 0 },
      ...xs.map((c, i) => ({ c, step: i + 1 })),
      { c: toUnit(maxC, unit), step: xs.length },
    ];
  }
  const rising = $derived(line(rows.map((r) => r.up)));
  const falling = $derived(showDown ? line(rows.map((r) => r.down!)) : []);

  /** An axis label every 10 °C, in the config's unit. */
  const ticks = $derived.by(() => {
    const out: number[] = [];
    for (let c = minC; c <= maxC; c += 10) out.push(toUnit(c, unit));
    return out;
  });
  const deg = (v: number) => `${Math.round(v)}°`;
</script>

<div class="flex flex-col gap-1">
  {#if showDown}
    <div class="flex flex-wrap gap-x-4 text-xs opacity-70">
      <span class="flex items-center gap-1"><span class="w-3 h-0.5 bg-primary"></span>Going up</span>
      <span class="flex items-center gap-1"><span class="w-3 border-t-2 border-dashed border-primary/50"></span>Coming down</span>
    </div>
  {/if}
  <div class="h-[180px]" role="img" aria-label="Fan step by temperature">
    <Chart
      data={rows}
      x="up"
      y="step"
      xScale={scaleLinear()}
      xDomain={[toUnit(minC, unit), toUnit(maxC, unit)]}
      yDomain={[0, 4]}
      padding={{ left: 28, right: 16, top: 10, bottom: 22 }}
      tooltipContext={{ mode: 'bisect-x' }}
    >
      {#snippet children({ context })}
        <Svg>
          <Axis placement="left" ticks={[0, 1, 2, 3, 4]} grid rule={false} tickMarks={false} />
          <Axis placement="bottom" {ticks} format={deg} rule={false} tickMarks={false} />
          {#if showDown}
            <Spline
              data={falling}
              x="c"
              y="step"
              curve={curveStepAfter}
              class="stroke-primary/50"
              fill="none"
              stroke-width={2}
              stroke-dasharray="5 4"
            />
          {/if}
          <Spline data={rising} x="c" y="step" curve={curveStepAfter} class="stroke-primary" fill="none" stroke-width={2.5} />
          {#each rows as r (r.step)}
            <circle cx={context.xScale(r.up)} cy={context.yScale(r.step)} r="4" class="fill-primary" />
          {/each}
          {#if now !== null}
            {@const nx = context.xScale(toUnit(clamp(now), unit))}
            <line x1={nx} x2={nx} y1="0" y2={context.height} class="stroke-secondary" stroke-dasharray="4 3" />
            <text
              x={nx + (nx > context.width / 2 ? -4 : 4)}
              y="10"
              text-anchor={nx > context.width / 2 ? 'end' : 'start'}
              class="fill-secondary text-[11px]"
            >
              {temperature(now, unit)}{step !== null ? `, step ${step}` : ''}
            </text>
          {/if}
          <Highlight points={{ r: 6 }} />
        </Svg>
        <Tooltip.Root>
          {#snippet children({ data }: { data: Row })}
            <Tooltip.Header value="Step {data.step}" />
            <Tooltip.List>
              <Tooltip.Item label="Up at" value={temperature(data.upC, unit)} />
              {#if data.downC !== null}
                <Tooltip.Item label="Down below" value={temperature(data.downC, unit)} />
              {/if}
            </Tooltip.List>
          {/snippet}
        </Tooltip.Root>
      {/snippet}
    </Chart>
  </div>
</div>
