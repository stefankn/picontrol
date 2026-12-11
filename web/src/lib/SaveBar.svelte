<script lang="ts">
  import { Save, Undo2, Check, CircleExclamationPoint } from '@lucide/svelte';
  import type { ConfigForm } from './form.svelte';

  let { form }: { form: ConfigForm } = $props();
</script>

<!-- Save and Reset for a screen's form, with the API's error, if any. -->
<div class="flex flex-wrap items-center justify-end gap-2">
  {#if form.error}
    <div class="text-error text-sm flex items-center gap-1 mr-auto">
      <CircleExclamationPoint class="size-4 shrink-0" />{form.error}
    </div>
  {:else if form.saved}
    <div class="text-success text-sm flex items-center gap-1 mr-auto"><Check class="size-4" />Saved</div>
  {/if}
  <button class="btn btn-ghost" disabled={!form.dirty || form.saving} onclick={() => form.reset()}>
    <Undo2 class="size-4" />Reset
  </button>
  <button class="btn btn-primary" disabled={!form.dirty || form.saving} onclick={() => form.save()}>
    {#if form.saving}<span class="loading loading-spinner loading-sm"></span>{:else}<Save class="size-4" />{/if}
    Save
  </button>
</div>
