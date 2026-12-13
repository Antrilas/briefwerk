<script>
  // Empfänger eines Serienbriefs aus dem Adressbuch wählen (Suche, Tags).
  import { onMount } from "svelte";
  import { api, debounce } from "../lib/api.js";
  import { toastError } from "../lib/toast.svelte.js";

  // selected: Kontakte (wie von /api/contacts geliefert)
  let { selected = $bindable([]), max = 500 } = $props();
  let q = $state("");
  let tag = $state("");
  let tags = $state({});
  let results = $state([]);
  let picking = $state(false);

  const chosen = $derived(new Set(selected.map((c) => c.id)));
  const noAddress = (c) => (c.address_lines?.length ?? 0) < 2;

  async function load() {
    try {
      const p = new URLSearchParams({ q, limit: 200 });
      if (tag) p.set("tag", tag);
      results = await api.get("contacts?" + p);
    } catch (e) {
      toastError(e);
    }
  }
  const search = debounce(load, 150);
  onMount(async () => {
    try {
      tags = await api.get("contacts/tags");
    } catch {}
  });

  function toggle(c) {
    if (chosen.has(c.id)) selected = selected.filter((s) => s.id !== c.id);
    else if (selected.length < max) selected = [...selected, structuredClone($state.snapshot(c))];
  }
  function addAll() {
    const add = results.filter((c) => !chosen.has(c.id) && !noAddress(c)).map((c) => structuredClone($state.snapshot(c)));
    selected = [...selected, ...add].slice(0, max);
  }
  const remove = (id) => (selected = selected.filter((s) => s.id !== id));
  function open() {
    picking = true;
    load();
  }
</script>

<div class="card series">
  <div class="head">
    <strong>{selected.length} {selected.length === 1 ? "Empfänger" : "Empfänger"}</strong>
    <span style="flex:1"></span>
    {#if selected.length}<button class="link small" onclick={() => (selected = [])}>Alle entfernen</button>{/if}
    <button class="small" onclick={() => (picking ? (picking = false) : open())}>{picking ? "Fertig" : "Empfänger hinzufügen"}</button>
  </div>

  {#if picking}
    <div class="pick">
      <input type="search" placeholder="Im Adressbuch suchen …" bind:value={q} oninput={search} />
      {#if Object.keys(tags).length}
        <div class="tags">
          {#each Object.entries(tags) as [t, n]}
            <button class="tag" class:active={tag === t} onclick={() => { tag = tag === t ? "" : t; load(); }}>{t} <span class="muted">{n}</span></button>
          {/each}
        </div>
      {/if}
      <div class="results">
        {#each results as c (c.id)}
          <label class="row" class:off={noAddress(c)} title={noAddress(c) ? "Keine vollständige Anschrift" : c.address_lines.join(", ")}>
            <input type="checkbox" checked={chosen.has(c.id)} disabled={noAddress(c)} onchange={() => toggle(c)} />
            <span class="name">{c.display_name}</span>
            <span class="muted small">{[c.postcode, c.city].filter(Boolean).join(" ")}</span>
          </label>
        {:else}
          <p class="muted small">Keine Treffer.</p>
        {/each}
      </div>
      {#if results.length}
        <button class="link small" onclick={addAll}>Alle {results.length} Treffer auswählen{tag ? ` (Tag „${tag}“)` : ""}</button>
      {/if}
    </div>
  {:else if selected.length}
    <ul class="list">
      {#each selected as c (c.id)}
        <li>
          <span class="name">{c.display_name}</span>
          <span class="muted small">{[c.postcode, c.city].filter(Boolean).join(" ")}</span>
          <button class="link small" aria-label="Entfernen" title="Entfernen" onclick={() => remove(c.id)}>✕</button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="muted small">Noch keine Empfänger. Wähle Kontakte aus dem Adressbuch, z. B. alle mit einem Tag.</p>
  {/if}
</div>

<style>
  .series { padding: .6rem .75rem; }
  .head { display: flex; align-items: center; gap: .6rem; }
  .pick { margin-top: .5rem; display: grid; gap: .4rem; }
  .tags { display: flex; flex-wrap: wrap; gap: .3rem; }
  .results { max-height: 260px; overflow: auto; border: 1px solid var(--line); border-radius: 6px; }
  .row { display: flex; align-items: center; gap: .5rem; padding: .3rem .5rem; cursor: pointer; font-weight: normal; margin: 0; }
  .row:hover { background: var(--soft); }
  .row.off { opacity: .5; cursor: default; }
  .name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .list { list-style: none; padding: 0; margin: .4rem 0 0; max-height: 220px; overflow: auto; }
  .list li { display: flex; align-items: center; gap: .5rem; padding: .2rem 0; border-bottom: 1px solid var(--line); }
  .list li:last-child { border-bottom: 0; }
</style>
