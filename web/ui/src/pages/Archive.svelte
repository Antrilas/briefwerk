<script>
  import { onMount } from "svelte";
  import { api, uploadFile, debounce } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import { openAsDraft } from "../lib/letter.js";
  import Modal from "../components/Modal.svelte";

  const PAGE = 50;
  let entries = $state([]);
  let total = $state(0);
  let q = $state("");
  let loading = $state(true);
  let detail = $state(null);
  // Filter auf einen Kontakt: #/archiv/kontakt/<id>
  const contactFilter = Number(location.hash.match(/kontakt\/(\d+)/)?.[1]) || 0;
  let seriesFilter = $state("");

  async function load(more = false) {
    try {
      const p = new URLSearchParams({ q, limit: PAGE, offset: more ? entries.length : 0 });
      if (contactFilter) p.set("contact", contactFilter);
      if (seriesFilter) p.set("series", seriesFilter);
      const res = await api.get("archive?" + p);
      entries = more ? [...entries, ...res.entries] : res.entries;
      total = res.total;
    } catch (e) {
      toastError(e);
    } finally {
      loading = false;
    }
  }
  const search = debounce(() => load(), 200);
  onMount(() => load());

  async function open(e) {
    try {
      detail = await api.get(`archive/${e.id}`);
    } catch (err) {
      toastError(err);
    }
  }

  function showSeries(id) {
    seriesFilter = id;
    detail = null;
    loading = true;
    load();
  }

  function reuse() {
    const what = detail.series_id && detail.draft?.series ? "Diesen Serienbrief (mit allen Empfängern)" : "Diesen Brief";
    if (!confirm(`${what} als neuen Entwurf öffnen? Der aktuelle Entwurf im Editor wird ersetzt.`)) return;
    openAsDraft(detail.draft, detail.letter);
  }

  async function remove() {
    if (!confirm(`Archiveintrag Nr. ${detail.id} („${detail.subject}“) endgültig löschen? Die gespeicherten PDFs gehen dabei verloren.`)) return;
    try {
      await api.del(`archive/${detail.id}`);
      detail = null;
      toast("Archiveintrag gelöscht");
      load();
    } catch (e) {
      toastError(e);
    }
  }

  async function fromPDF(ev) {
    const file = ev.target.files[0];
    ev.target.value = "";
    if (!file) return;
    try {
      const src = await uploadFile("source", file);
      if (!confirm(`Brief „${src.letter.subject}“ aus dem PDF als neuen Entwurf öffnen? Der aktuelle Entwurf im Editor wird ersetzt.`)) return;
      const hasRecipient = openAsDraft(src.editor, src.letter);
      if (!hasRecipient) toast("Brief geöffnet – bitte den Empfänger neu wählen");
    } catch (e) {
      toastError(e);
    }
  }

  const when = (iso) => new Date(iso).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" });
  const firstLines = (r) => r.split("\n").slice(0, 2).join(", ");
  const modeLabel = { flat: "Versand", source: "Archiv" };
  const kb = (n) => (n / 1024).toFixed(0) + " KB";
</script>

<div class="page">
  <div class="toolbar">
    <h1 style="margin:0">Archiv</h1>
    <input class="grow search" placeholder="Suchen (Betreff, Empfänger, Datum …)" bind:value={q} oninput={search} />
    <label class="button" title="Ein mit Briefwerk erzeugtes PDF „mit Quelldaten“ wieder im Editor öffnen">
      Brief aus PDF öffnen<input type="file" accept="application/pdf,.pdf" hidden onchange={fromPDF} />
    </label>
  </div>
  {#if contactFilter}
    <p class="small">Nur Briefe an einen Kontakt. <a href="#/archiv">Alle anzeigen</a></p>
  {/if}
  {#if seriesFilter}
    <p class="small">Nur Briefe einer Serie. <button class="link" onclick={() => showSeries("")}>Alle anzeigen</button></p>
  {/if}

  {#if !loading && entries.length === 0}
    <div class="empty card">
      {q ? "Keine Treffer." : "Noch keine Briefe archiviert. Jeder heruntergeladene Brief wird hier mit seinen PDFs abgelegt."}
    </div>
  {:else}
    <table class="list">
      <thead><tr><th>Erzeugt</th><th>Empfänger</th><th>Betreff</th><th>Vorlage</th><th>Dateien</th></tr></thead>
      <tbody>
        {#each entries as e (e.id)}
          <tr onclick={() => open(e)}>
            <td class="nowrap">{when(e.created_at)}</td>
            <td>{firstLines(e.recipient)}</td>
            <td><strong>{e.subject}</strong>{#if e.series_id}<span class="tag series" title="Teil eines Serienbriefs">Serie</span>{/if}</td>
            <td class="muted">{e.template_name || "–"}</td>
            <td class="nowrap">{#each e.files as f}<span class="tag">{modeLabel[f.mode]}</span>{/each}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    <div class="foot muted small">
      {entries.length} von {total}
      {#if entries.length < total}<button onclick={() => load(true)}>Weitere laden</button>{/if}
    </div>
  {/if}
</div>

{#if detail}
  <Modal title="Archiveintrag Nr. {detail.id}" onclose={() => (detail = null)} wide>
    <div class="grid g2">
      <div>
        <div class="lbl">Empfänger</div>
        <div class="address">{detail.recipient}</div>
      </div>
      <div>
        <div class="lbl">Betreff</div>
        <div><strong>{detail.subject}</strong></div>
        <div class="lbl mt">Briefdatum · erzeugt</div>
        <div>{detail.letter_date} · {when(detail.created_at)}</div>
        <div class="lbl mt">Vorlage · Absender</div>
        <div>{detail.template_name || "–"} · {detail.sender_name}</div>
        {#if detail.series_id}
          <div class="lbl mt">Serienbrief</div>
          <div><button class="link" onclick={() => showSeries(detail.series_id)}>Alle Briefe dieser Serie anzeigen</button></div>
        {/if}
      </div>
    </div>

    <h3>Dateien</h3>
    <table class="files">
      <tbody>
        {#each detail.files as f}
          <tr>
            <td><strong>{modeLabel[f.mode]}</strong><div class="muted small">PDF/A-{f.pdf_a.slice(2)} · {kb(f.size)}</div></td>
            <td class="hash"><span class="muted small">SHA-256</span><code>{f.sha256}</code></td>
            <td class="nowrap">
              <a class="button" href="api/archive/{detail.id}/files/{f.id}" target="_blank" rel="noopener">Ansehen</a>
              <a class="button" href="api/archive/{detail.id}/files/{f.id}?download=1" download={f.filename}>Herunterladen</a>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    <p class="muted small">
      Erzeugt mit Briefwerk {detail.app_version} und {detail.typst_version}. Archiveinträge können nicht geändert werden;
      die Prüfsumme belegt, dass eine Datei unverändert ist.
    </p>

    {#snippet footer()}
      <button class="danger" onclick={remove}>Löschen</button>
      <span style="flex:1"></span>
      <button onclick={() => (detail = null)}>Schließen</button>
      <button class="primary" onclick={reuse}>Als neuen Brief öffnen</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .search { max-width: 420px; }
  .nowrap { white-space: nowrap; }
  .tag.series { margin-left: .5rem; font-weight: normal; }
  .foot { display: flex; gap: 1rem; align-items: center; margin-top: .6rem; }
  .lbl { font-size: .75rem; color: var(--muted); text-transform: uppercase; letter-spacing: .05em; }
  .mt { margin-top: .6rem; }
  table.files { width: 100%; border-collapse: collapse; }
  table.files td { padding: .45rem .4rem; border-bottom: 1px solid var(--line); vertical-align: middle; }
  .hash { max-width: 300px; }
  .hash code { display: block; font-size: .72rem; word-break: break-all; }
  .files .button { font-size: .85rem; padding: .3rem .6rem; }
</style>
