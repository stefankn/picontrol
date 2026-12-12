<script lang="ts">
  import { onMount } from 'svelte';
  import { ChevronUp, ChevronDown, Copy, Trash2, Plus, Pencil, Braces, Monitor } from '@lucide/svelte';
  import type { ConfigForm } from './form.svelte';
  import { live } from './live.svelte';
  import { getOLEDVars } from './api';
  import OledPreview from './OledPreview.svelte';
  import SaveBar from './SaveBar.svelte';
  import type { FieldError, OLEDElement } from './types';

  // Edits custom page name in the Display screen's form. Nothing is saved
  // until Save; the preview shows the draft as the display would.
  let { form, name, onrename, ondelete }: { form: ConfigForm; name: string; onrename: () => void; ondelete: () => void } = $props();

  const MAX_ELEMENTS = 32;
  const allowed = live.info!.allowed;

  const page = $derived(form.draft.oled.custom_pages[name]);
  const elements = $derived(page?.elements ?? []);
  let selected = $state(0);
  const el = $derived(elements[selected] as OLEDElement | undefined);
  let previewErrors = $state<FieldError[]>([]);

  type ElementType = OLEDElement['type'];
  const typeNames: Record<ElementType, string> = { text: 'Text', icon: 'Icon', bar: 'Bar', line: 'Line', rect: 'Box' };

  function defaults(type: ElementType, x = 0, y = 0): OLEDElement {
    switch (type) {
      case 'text':
        return { type, x, y, size: 14, text: '{hostname}' };
      case 'icon':
        return { type, x, y, icon: 'cpu_small' };
      case 'bar':
        return { type, x, y, w: Math.min(60, 128 - x), h: 8, value: 'cpu' };
      case 'line':
        return { type, x, y, x2: 127, y2: y };
      case 'rect':
        return { type, x, y, w: Math.min(20, 128 - x), h: Math.min(20, 64 - y) };
    }
  }

  function summary(e: OLEDElement): string {
    switch (e.type) {
      case 'text':
        return e.text || '(empty)';
      case 'icon':
        return e.icon ?? '';
      case 'bar':
        return e.value ?? '';
      case 'line':
        return `to ${e.x2 ?? 0}, ${e.y2 ?? 0}`;
      case 'rect':
        return `${e.w ?? 0}×${e.h ?? 0}${e.fill ? ', filled' : ''}`;
    }
  }

  // Errors, from the last save and from the preview, by element and field.
  const savePrefix = $derived(`oled.custom_pages.${name}.elements`);
  function fieldErr(i: number, f: string): string | undefined {
    return (
      form.fieldError(`${savePrefix}[${i}].${f}`) ??
      previewErrors.find((e) => e.path === `custom_page.elements[${i}].${f}`)?.message
    );
  }
  function rowHasError(i: number): boolean {
    const a = `${savePrefix}[${i}]`;
    const b = `custom_page.elements[${i}]`;
    return form.errors.some((e) => e.path.startsWith(a)) || previewErrors.some((e) => e.path.startsWith(b));
  }
  // Errors that belong to no field shown here.
  const pageErrors = $derived(
    [...form.errors.filter((e) => e.path === `${savePrefix}` || e.path === `oled.custom_pages.${name}`), ...previewErrors.filter((e) => !e.path.startsWith('custom_page.elements['))].map(
      (e) => e.message,
    ),
  );

  function setElements(next: OLEDElement[]) {
    form.draft.oled.custom_pages[name].elements = next;
  }
  function add(type: ElementType) {
    const next = [...elements, defaults(type)];
    setElements(next);
    selected = next.length - 1;
    addOpen = false;
  }
  function move(i: number, by: number) {
    const next = [...elements];
    [next[i], next[i + by]] = [next[i + by], next[i]];
    setElements(next);
    selected = i + by;
  }
  function duplicate(i: number) {
    const next = [...elements];
    next.splice(i + 1, 0, structuredClone($state.snapshot(elements[i])));
    setElements(next);
    selected = i + 1;
  }
  function remove(i: number) {
    setElements(elements.filter((_, j) => j !== i));
    selected = Math.max(0, Math.min(selected, elements.length - 2));
  }
  function setType(type: ElementType) {
    if (!el || el.type === type) return;
    const next = [...elements];
    next[selected] = defaults(type, el.x, el.y);
    setElements(next);
  }

  // Optional and required number fields: an empty field is left out of the
  // element, and validation says when it's needed.
  type NumField = 'x' | 'y' | 'x2' | 'y2' | 'w' | 'h' | 'size';
  function getNum(f: NumField): number | null {
    return el?.[f] ?? null;
  }
  function setNum(f: NumField, v: number | null) {
    const e = form.draft.oled.custom_pages[name].elements[selected];
    if (v === null || Number.isNaN(v)) delete e[f];
    else e[f] = v;
  }
  function setStr(f: 'align' | 'overflow' | 'text' | 'icon' | 'value', v: string) {
    const e = form.draft.oled.custom_pages[name].elements[selected];
    if (v === '') delete e[f];
    else e[f] = v as never;
  }

  // Inserting a placeholder at the text field's cursor.
  let textInput = $state<HTMLInputElement>();
  let insertOpen = $state(false);
  let addOpen = $state(false);
  let varNames = $state<string[]>([]);
  onMount(() => {
    getOLEDVars()
      .then((v) => (varNames = Object.keys(v.vars).sort()))
      .catch(() => {});
  });
  const placeholders = $derived([
    ...allowed.oled_placeholders.filter((p) => p !== 'var').map((p) => `{${p}}`),
    ...varNames.map((v) => `{var:${v}}`),
    '{var:name}',
  ]);
  function insert(p: string) {
    insertOpen = false;
    const text = el?.text ?? '';
    const input = textInput;
    const at = input?.selectionStart ?? text.length;
    const end = input?.selectionEnd ?? at;
    setStr('text', text.slice(0, at) + p + text.slice(end));
    requestAnimationFrame(() => {
      input?.focus();
      input?.setSelectionRange(at + p.length, at + p.length);
    });
  }

  // A click on the preview moves the selected element there.
  function pick(x: number, y: number) {
    if (!el) return;
    setNum('x', x);
    setNum('y', y);
  }
</script>

{#snippet trail()}
  <!-- The flex item itself: a wrapper would size to the trail minus
       breadcrumbs' negative margin and cut off its end. -->
  <nav class="breadcrumbs text-sm min-w-0 mr-auto" aria-label="Breadcrumb">
    <ul>
      <li><a href="#/display"><Monitor class="size-4" />Pages</a></li>
      <li><span class="font-semibold" aria-current="page">{name}</span></li>
    </ul>
  </nav>
{/snippet}

{#if page}
  <div class="flex flex-col gap-4">
    <div class="flex flex-wrap items-center gap-2">
      {@render trail()}
      <button class="btn btn-ghost btn-sm" onclick={onrename}><Pencil class="size-4" />Rename</button>
      <button class="btn btn-ghost btn-sm text-error" onclick={ondelete}><Trash2 class="size-4" />Delete</button>
    </div>

    <div class="card bg-base-100 shadow-sm md:sticky md:top-2 md:z-10">
      <div class="card-body p-4 items-center">
        <OledPreview customPage={page} scale={3} onerrors={(e) => (previewErrors = e)} onpick={pick} />
        <p class="text-xs opacity-60 text-center">
          With live values. {el ? 'Click to move the selected element.' : ''}
        </p>
        {#each pageErrors as m}<p class="text-error text-sm">{m}</p>{/each}
      </div>
    </div>

    <div class="grid gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
      <div class="card bg-base-100 shadow-sm">
        <div class="card-body p-4">
          <div class="flex items-center justify-between">
            <h3 class="card-title text-base">Elements</h3>
            <details class="dropdown dropdown-end" bind:open={addOpen}>
              <summary class="btn btn-sm" class:btn-disabled={elements.length >= MAX_ELEMENTS}><Plus class="size-4" />Add</summary>
              <ul class="dropdown-content menu bg-base-100 rounded-box z-20 w-36 p-2 shadow">
                {#each allowed.oled_element_types as t}
                  <li><button onclick={() => add(t as ElementType)}>{typeNames[t as ElementType] ?? t}</button></li>
                {/each}
              </ul>
            </details>
          </div>
          <p class="text-xs opacity-60">Drawn top to bottom: later elements cover earlier ones.</p>
          {#if elements.length === 0}
            <p class="text-sm opacity-70 py-4">No elements yet. Add one to start.</p>
          {/if}
          <ul class="list">
            {#each elements as e, i}
              <li class="list-row items-center py-1 px-2 rounded-box" class:bg-base-200={i === selected}>
                <button class="text-left min-w-0 col-span-2 cursor-pointer" onclick={() => (selected = i)}>
                  <div class="text-sm flex items-center gap-2">
                    {typeNames[e.type]}
                    {#if rowHasError(i)}<span class="badge badge-error badge-xs">error</span>{/if}
                  </div>
                  <div class="text-xs opacity-60 truncate">{summary(e)}</div>
                </button>
                <div class="flex">
                  <button class="btn btn-ghost btn-square btn-xs" aria-label="Move up" disabled={i === 0} onclick={() => move(i, -1)}>
                    <ChevronUp class="size-4" />
                  </button>
                  <button
                    class="btn btn-ghost btn-square btn-xs"
                    aria-label="Move down"
                    disabled={i === elements.length - 1}
                    onclick={() => move(i, 1)}
                  >
                    <ChevronDown class="size-4" />
                  </button>
                  <button
                    class="btn btn-ghost btn-square btn-xs"
                    aria-label="Duplicate"
                    disabled={elements.length >= MAX_ELEMENTS}
                    onclick={() => duplicate(i)}
                  >
                    <Copy class="size-4" />
                  </button>
                  <button class="btn btn-ghost btn-square btn-xs" aria-label="Delete" onclick={() => remove(i)}>
                    <Trash2 class="size-4" />
                  </button>
                </div>
              </li>
            {/each}
          </ul>
        </div>
      </div>

      <div class="card bg-base-100 shadow-sm">
        <div class="card-body p-4">
          {#if el}
            <h3 class="card-title text-base">{typeNames[el.type]} {selected + 1}</h3>
            <div class="grid grid-cols-2 gap-x-4">
              <fieldset class="fieldset col-span-2">
                <legend class="fieldset-legend">Type</legend>
                <select class="select w-full" value={el.type} onchange={(e) => setType(e.currentTarget.value as ElementType)}>
                  {#each allowed.oled_element_types as t}<option value={t}>{typeNames[t as ElementType] ?? t}</option>{/each}
                </select>
              </fieldset>

              {#snippet num(f: NumField, label: string, hint = '')}
                <fieldset class="fieldset">
                  <legend class="fieldset-legend">{label}</legend>
                  <input
                    type="number"
                    class="input w-full"
                    class:input-error={fieldErr(selected, f)}
                    bind:value={() => getNum(f), (v) => setNum(f, v)}
                  />
                  {#if fieldErr(selected, f)}<p class="label text-error whitespace-normal">{fieldErr(selected, f)}</p>
                  {:else if hint}<p class="label whitespace-normal">{hint}</p>{/if}
                </fieldset>
              {/snippet}

              {@render num('x', 'x', el.type === 'line' ? 'Start, 0–127' : '0–127, from the left')}
              {@render num('y', 'y', el.type === 'text' ? 'Top of the capitals, 0–63' : '0–63, from the top')}

              {#if el.type === 'text'}
                <fieldset class="fieldset col-span-2">
                  <legend class="fieldset-legend">Text</legend>
                  <div class="join w-full">
                    <input
                      type="text"
                      class="input join-item w-full"
                      class:input-error={fieldErr(selected, 'text')}
                      bind:this={textInput}
                      value={el.text ?? ''}
                      oninput={(e) => setStr('text', e.currentTarget.value)}
                    />
                    <details class="dropdown dropdown-end join-item" bind:open={insertOpen}>
                      <summary class="btn join-item" title="Insert a live value"><Braces class="size-4" /></summary>
                      <ul class="dropdown-content menu menu-sm bg-base-100 rounded-box z-20 w-48 max-h-72 flex-nowrap overflow-y-auto p-2 shadow">
                        {#each placeholders as p}<li><button onclick={() => insert(p)}>{p}</button></li>{/each}
                      </ul>
                    </details>
                  </div>
                  {#if fieldErr(selected, 'text')}<p class="label text-error whitespace-normal">{fieldErr(selected, 'text')}</p>
                  {:else}<p class="label whitespace-normal">Live values in braces, such as {'{cpu}'} or {'{var:title}'}.</p>{/if}
                </fieldset>
                {@render num('size', 'Size', '8–32 px')}
                <fieldset class="fieldset">
                  <legend class="fieldset-legend">Align</legend>
                  <select class="select w-full" value={el.align ?? 'left'} onchange={(e) => setStr('align', e.currentTarget.value === 'left' ? '' : e.currentTarget.value)}>
                    {#each allowed.oled_text_aligns as a}<option value={a}>{a}</option>{/each}
                  </select>
                </fieldset>
                {@render num('w', 'Box width', 'Optional: keeps the text between x and x + width')}
                <fieldset class="fieldset">
                  <legend class="fieldset-legend">Too long</legend>
                  <select
                    class="select w-full"
                    value={el.overflow ?? 'clip'}
                    onchange={(e) => setStr('overflow', e.currentTarget.value === 'clip' ? '' : e.currentTarget.value)}
                  >
                    <option value="clip">Cut off</option>
                    <option value="scroll">Scroll</option>
                    <option value="shrink">Shrink</option>
                  </select>
                  {#if fieldErr(selected, 'overflow')}<p class="label text-error">{fieldErr(selected, 'overflow')}</p>{/if}
                </fieldset>
              {:else if el.type === 'icon'}
                <fieldset class="fieldset col-span-2">
                  <legend class="fieldset-legend">Icon</legend>
                  <select class="select w-full" value={el.icon} onchange={(e) => setStr('icon', e.currentTarget.value)}>
                    {#each allowed.oled_icons as ic}<option value={ic}>{ic}</option>{/each}
                  </select>
                </fieldset>
              {:else if el.type === 'bar'}
                {@render num('w', 'Width', 'At least 3')}
                {@render num('h', 'Height', 'At least 3')}
                <fieldset class="fieldset col-span-2">
                  <legend class="fieldset-legend">Shows</legend>
                  <input
                    type="text"
                    class="input w-full"
                    class:input-error={fieldErr(selected, 'value')}
                    list="bar-values"
                    value={el.value ?? ''}
                    oninput={(e) => setStr('value', e.currentTarget.value)}
                  />
                  <datalist id="bar-values">
                    {#each allowed.oled_bar_values as v}<option value={v}></option>{/each}
                  </datalist>
                  {#if fieldErr(selected, 'value')}<p class="label text-error whitespace-normal">{fieldErr(selected, 'value')}</p>
                  {:else}<p class="label whitespace-normal">cpu, mem, disk (the root disk) or disk:&lt;name&gt;, such as disk:sda</p>{/if}
                </fieldset>
              {:else if el.type === 'line'}
                {@render num('x2', 'End x', '0–127')}
                {@render num('y2', 'End y', '0–63')}
              {:else if el.type === 'rect'}
                {@render num('w', 'Width')}
                {@render num('h', 'Height')}
                <label class="label gap-2 col-span-2 mt-2">
                  <input type="checkbox" class="checkbox checkbox-sm" checked={!!el.fill} onchange={(e) => {
                    const t = form.draft.oled.custom_pages[name].elements[selected];
                    if (e.currentTarget.checked) t.fill = true;
                    else delete t.fill;
                  }} />
                  Filled
                </label>
              {/if}
            </div>
          {:else}
            <p class="text-sm opacity-70">Select an element to change it.</p>
          {/if}
        </div>
      </div>
    </div>

    <SaveBar {form} />
  </div>
{:else}
  {@render trail()}
  <div class="card bg-base-100 shadow-sm">
    <div class="card-body p-4">
      <p>There is no custom page called “{name}”.</p>
    </div>
  </div>
{/if}
