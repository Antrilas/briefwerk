<script>
  // Live-Vorschau eines Briefes. Die Seiten kommen als SVG vom Server und
  // werden als Bilder angezeigt (schnell, ohne PDF-Betrachter, ohne Skripte).
  import { onDestroy } from "svelte";
  import { debounce, renderLetter } from "../lib/api.js";
  import { toastError } from "../lib/toast.svelte.js";

  let { letter = null, missing = [], hint = "", toolbar } = $props();

  const ZOOM_KEY = "briefwerk.zoom";
  const zooms = [
    { v: "fit", label: "Seitenbreite" },
    { v: "page", label: "Ganze Seite" },
    { v: "0.75", label: "75 %" },
    { v: "1", label: "100 %" },
    { v: "1.5", label: "150 %" },
  ];

  let pages = $state([]); // Blob-URLs
  let error = $state("");
  let warnings = $state([]);
  let busy = $state(false);
  let ms = $state(0);
  let zoom = $state(localStorage.getItem(ZOOM_KEY) || "fit");
  let current = $state(1);
  let scroller = $state();
  let viewH = $state(0);
  let seq = 0;

  $effect(() => localStorage.setItem(ZOOM_KEY, zoom));

  const revoke = (urls) => urls.forEach((u) => URL.revokeObjectURL(u));
  onDestroy(() => revoke(pages));

  const refresh = debounce(async (json) => {
    const my = ++seq;
    busy = true;
    const t0 = performance.now();
    try {
      const res = await fetch("api/preview", { method: "POST", headers: { "Content-Type": "application/json" }, body: json });
      const data = await res.json().catch(() => ({ error: res.statusText }));
      if (my !== seq) return; // inzwischen neuere Anfrage
      if (!res.ok) throw new Error(data.error);
      const urls = data.pages.map((svg) => URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" })));
      revoke(pages);
      pages = urls;
      warnings = data.warnings;
      error = "";
      ms = Math.round(performance.now() - t0);
      if (current > pages.length) current = pages.length;
    } catch (e) {
      if (my === seq) error = e.message;
    } finally {
      if (my === seq) busy = false;
    }
  }, 450);

  const json = $derived(letter && !missing.length ? JSON.stringify(letter) : "");
  $effect(() => {
    if (json) refresh(json);
  });

  // Seitengröße: A4 = 210 × 297 mm, 1 mm = 96/25,4 px
  const PAGE_W = (210 * 96) / 25.4;
  const width = $derived.by(() => {
    if (zoom === "fit") return "calc(100% - 2rem)";
    if (zoom === "page") return `${Math.max(200, (viewH - 32) * (210 / 297))}px`;
    return `${PAGE_W * Number(zoom)}px`;
  });

  function onscroll() {
    const imgs = scroller?.querySelectorAll("img") ?? [];
    const mid = scroller.scrollTop + scroller.clientHeight / 3;
    let n = 1;
    imgs.forEach((img, i) => {
      if (img.offsetTop <= mid) n = i + 1;
    });
    current = n;
  }

  function goto(n) {
    const img = scroller?.querySelectorAll("img")[n - 1];
    if (img) scroller.scrollTo({ top: img.offsetTop - 16, behavior: "smooth" });
  }

  // Echtes PDF in neuem Tab (z. B. zum Drucken)
  async function openPDF() {
    try {
      const { blob } = await renderLetter(letter, "flat");
      const url = URL.createObjectURL(blob);
      window.open(url, "_blank", "noopener");
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (e) {
      toastError(e);
    }
  }
</script>

<section class="preview">
  <div class="pbar">
    <span class="muted small status">
      {#if missing.length}Für die Vorschau fehlt: {missing.join(", ")}
      {:else if busy}Aktualisiere …
      {:else if pages.length}Seite {current} von {pages.length}<span class="ms">&nbsp;· {ms} ms</span>
      {:else}Vorschau{/if}
    </span>
    <span style="flex:1"></span>
    {@render toolbar?.()}
  </div>
  {#if pages.length && !missing.length}
    <div class="vbar">
      {#if pages.length > 1}
        <button class="link" disabled={current <= 1} onclick={() => goto(current - 1)} aria-label="Vorige Seite">‹</button>
        {#each pages as _, i}
          <button class="pg" class:on={current === i + 1} onclick={() => goto(i + 1)}>{i + 1}</button>
        {/each}
        <button class="link" disabled={current >= pages.length} onclick={() => goto(current + 1)} aria-label="Nächste Seite">›</button>
      {/if}
      <span style="flex:1"></span>
      <select bind:value={zoom} aria-label="Zoom">
        {#each zooms as z}<option value={z.v}>{z.label}</option>{/each}
      </select>
      <button class="link small" onclick={openPDF} title="Das echte PDF in einem neuen Tab öffnen, z. B. zum Drucken">Als PDF öffnen</button>
    </div>
  {/if}
  {#if error}<pre class="error perr">{error}</pre>{/if}
  {#if warnings.length && !error}
    <div class="warn pwarn">{#each warnings as w}<div>Hinweis: {w}</div>{/each}</div>
  {/if}
  {#if pages.length && !missing.length}
    <div class="pages" class:busy bind:this={scroller} bind:clientHeight={viewH} {onscroll}>
      {#each pages as src, i (src)}
        <img {src} alt="Seite {i + 1}" style:width={width} />
      {/each}
    </div>
  {:else}
    <div class="placeholder">
      <div>
        <p><strong>Vorschau</strong></p>
        <p class="muted small">{busy ? "Wird erstellt …" : hint}</p>
      </div>
    </div>
  {/if}
</section>

<style>
  .preview { display: flex; flex-direction: column; min-height: 0; height: 100%; background: var(--soft); }
  .pbar { display: flex; gap: .5rem; align-items: center; flex-wrap: wrap; row-gap: .4rem; padding: .6rem 1rem; border-bottom: 1px solid var(--line); background: var(--panel); min-height: 52px; }
  .pbar :global(select) { width: auto; }
  .vbar { display: flex; gap: .3rem; align-items: center; padding: .3rem 1rem; border-bottom: 1px solid var(--line); background: var(--panel); font-size: .85rem; }
  .vbar select { width: auto; padding: .2rem .4rem; font-size: .85rem; }
  .vbar .link { font-size: 1.1rem; padding: 0 .3rem; }
  .vbar .link.small { font-size: .85rem; margin-left: .5rem; }
  .pg { padding: .05rem .5rem; font-size: .8rem; border-radius: 4px; }
  .pg.on { background: var(--accent); border-color: var(--accent); color: var(--accent-fg); }
  .status { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ms { opacity: .6; }
  .pages { position: relative; flex: 1; overflow: auto; padding: 1rem 0; display: flex; flex-direction: column; align-items: center; gap: 1rem; background: #7d7c78; transition: opacity .2s; }
  .pages.busy { opacity: .85; }
  .pages img { display: block; background: #fff; box-shadow: 0 2px 10px rgb(0 0 0 / .35); flex: none; max-width: none; }
  .placeholder { flex: 1; display: grid; place-items: center; text-align: center; padding: 2rem; }
  .perr { margin: .5rem 1rem; }
  .pwarn { margin: .4rem 1rem; }
</style>
