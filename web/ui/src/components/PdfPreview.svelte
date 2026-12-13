<script>
  // Live-Vorschau eines Briefes: rendert kurz nach jeder Änderung neu.
  import { onDestroy } from "svelte";
  import { renderLetter, debounce } from "../lib/api.js";

  let { letter = null, missing = [], hint = "", toolbar } = $props();

  let url = $state("");
  let error = $state("");
  let warnings = $state([]);
  let busy = $state(false);
  let raw = "";
  let seq = 0;

  onDestroy(() => raw && URL.revokeObjectURL(raw));

  const refresh = debounce(async (json) => {
    const my = ++seq;
    busy = true;
    try {
      const res = await renderLetter(JSON.parse(json), "flat");
      if (my !== seq) return; // inzwischen neuere Anfrage
      if (raw) URL.revokeObjectURL(raw);
      raw = URL.createObjectURL(res.blob);
      url = raw + "#toolbar=0&navpanes=0&view=FitH";
      warnings = res.warnings;
      error = "";
    } catch (e) {
      if (my === seq) error = e.message;
    } finally {
      if (my === seq) busy = false;
    }
  }, 600);

  const json = $derived(letter && !missing.length ? JSON.stringify(letter) : "");
  $effect(() => {
    if (json) refresh(json);
  });
</script>

<section class="preview">
  <div class="pbar">
    <span class="muted small status">
      {#if missing.length}Für die Vorschau fehlt: {missing.join(", ")}{:else if busy}Aktualisiere …{:else}Vorschau{/if}
    </span>
    <span style="flex:1"></span>
    {@render toolbar?.()}
  </div>
  {#if error}<pre class="error perr">{error}</pre>{/if}
  {#if warnings.length && !error}
    <div class="warn pwarn">{#each warnings as w}<div>Hinweis: {w}</div>{/each}</div>
  {/if}
  {#if url && !missing.length}
    <iframe title="PDF-Vorschau" src={url}></iframe>
  {:else}
    <div class="placeholder">
      <div>
        <p><strong>Vorschau</strong></p>
        <p class="muted small">{hint}</p>
      </div>
    </div>
  {/if}
</section>

<style>
  .preview { display: flex; flex-direction: column; min-height: 0; height: 100%; background: var(--soft); }
  .pbar { display: flex; gap: .5rem; align-items: center; padding: .6rem 1rem; border-bottom: 1px solid var(--line); background: var(--panel); min-height: 52px; }
  .pbar :global(select) { width: auto; }
  .status { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  iframe { flex: 1; width: 100%; border: 0; background: #888; }
  .placeholder { flex: 1; display: grid; place-items: center; text-align: center; padding: 2rem; }
  .perr { margin: .5rem 1rem; }
  .pwarn { margin: .4rem 1rem; }
</style>
