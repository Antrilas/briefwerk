<script>
  import { onMount } from "svelte";
  import { api, uploadFile, debounce, fetchArchiveFile, download } from "../lib/api.js";
  import { euro, validUntil, stampRefundable, refundLabel, addressLines } from "../lib/postage.js";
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
  const hashContact = () => Number(location.hash.match(/kontakt\/(\d+)/)?.[1]) || 0;
  let contactFilter = $state(hashContact());
  let contactName = $state("");
  let cq = $state("");
  let cResults = $state([]);
  let cOpen = $state(false);
  let cActive = $state(0);
  let seriesFilter = $state("");
  let paperlessOn = $state(false);
  let sending = $state(false);
  let postageOn = $state(false);
  let poll;

  // Ausgabe einer Datei; bei Briefen mit Internetmarke zählt jede Ausgabe als Druck
  async function getFile(f, view) {
    try {
      const r = await fetchArchiveFile(detail.id, f.id, (msg) =>
        confirm(msg + "\n\nNur erneut ausgeben, wenn das erste Blatt nicht verschickt wird (z. B. Fehldruck). Der Nachdruck wird im Archiv vermerkt.\n\nTrotzdem erneut ausgeben?"));
      if (!r) return;
      if (view) window.open(URL.createObjectURL(r.blob), "_blank", "noopener");
      else download(r.blob, r.filename);
      if (detail.stamps?.length) detail = await api.get(`archive/${detail.id}`);
    } catch (e) {
      toastError(e);
    }
  }

  async function refund(st) {
    if (!st.refund_status && !confirm(`Erstattung der Marke ${st.voucher_id} (${euro(st.price_cents)}) bei der Post beantragen?\n\nDie Marke darf danach nicht mehr verwendet werden – ein schon gedrucktes Blatt vernichten.`)) return;
    try {
      const r = await api.post(`postage/stamps/${st.id}/refund`);
      toast(r.refund_status === "refunded" ? "Die Post hat die Marke erstattet" : r.refund_status === "rejected" ? "Die Post hat die Erstattung abgelehnt" : "Erstattung beantragt – Status später erneut abfragen");
      detail = await api.get(`archive/${detail.id}`);
    } catch (e) {
      toastError(e);
    }
  }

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

  async function loadContactName() {
    if (!contactFilter) {
      contactName = "";
      return;
    }
    try {
      contactName = (await api.get(`contacts/${contactFilter}`)).display_name;
    } catch {
      contactName = `Kontakt Nr. ${contactFilter} (nicht mehr im Adressbuch)`;
    }
  }

  onMount(() => {
    api.get("version").then((v) => {
      paperlessOn = !!v.paperless;
      postageOn = !!v.postage;
    }).catch(() => {});
    load();
    loadContactName();
    // Der Filter steht in der Adresse; Zurück/Vor und Links wirken sofort.
    const onHash = () => {
      const id = hashContact();
      if (id === contactFilter) return;
      contactFilter = id;
      loadContactName();
      loading = true;
      load();
    };
    addEventListener("hashchange", onHash);
    return () => {
      removeEventListener("hashchange", onHash);
      clearTimeout(poll);
    };
  });

  // An Paperless senden (auch erneut); Status nachladen, bis er feststeht.
  async function sendPaperless() {
    sending = true;
    try {
      detail.paperless = await api.post(`archive/${detail.id}/paperless`);
      watchPaperless(detail.id);
    } catch (e) {
      toastError(e);
    } finally {
      sending = false;
    }
  }

  function watchPaperless(id, tries = 0) {
    clearTimeout(poll);
    if (detail?.id !== id || detail.paperless?.status !== "pending" || tries > 60) return;
    poll = setTimeout(async () => {
      try {
        const e = await api.get(`archive/${id}`);
        if (detail?.id !== id) return;
        detail.paperless = e.paperless;
        const row = entries.find((x) => x.id === id);
        if (row) row.paperless = e.paperless;
        if (e.paperless?.status === "ok") toast("An Paperless übergeben");
        if (e.paperless?.status === "error") toastError(new Error("Paperless: " + e.paperless.error));
        watchPaperless(id, tries + 1);
      } catch {}
    }, 1000);
  }

  const contactSearch = debounce(async () => {
    try {
      cResults = await api.get("contacts?limit=8&q=" + encodeURIComponent(cq));
      cActive = 0;
    } catch {
      cResults = [];
    }
  }, 150);

  function chooseContact(c) {
    cOpen = false;
    cq = "";
    location.hash = `#/archiv/kontakt/${c.id}`;
  }

  function contactKey(e) {
    if (!cOpen || !cResults.length) return;
    if (e.key === "ArrowDown") { cActive = (cActive + 1) % cResults.length; e.preventDefault(); }
    if (e.key === "ArrowUp") { cActive = (cActive - 1 + cResults.length) % cResults.length; e.preventDefault(); }
    if (e.key === "Enter") { chooseContact(cResults[cActive]); e.preventDefault(); }
    if (e.key === "Escape") cOpen = false;
  }

  async function open(e) {
    try {
      detail = await api.get(`archive/${e.id}`);
      watchPaperless(detail.id);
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
    if (!confirm(`Archiveintrag Nr. ${detail.id} („${detail.subject || (detail.kind === "sheet" ? "Adressblatt" : "")}“) endgültig löschen? Die gespeicherten PDFs gehen dabei verloren.`)) return;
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
  const plMark = { pending: " …", ok: " ✓", error: " ✗" };
  const plLabel = { pending: "wird übergeben …", ok: "übergeben", error: "fehlgeschlagen" };
  const plTitle = (p) => `Paperless: ${plLabel[p.status]}` + (p.error ? ` – ${p.error}` : "");
</script>

<div class="page">
  <div class="toolbar">
    <h1 style="margin:0">Archiv</h1>
    <input class="grow search" placeholder="Suchen (Betreff, Empfänger, Datum …)" bind:value={q} oninput={search} />
    <div class="cfilter">
      <input
        type="search"
        placeholder="Kontakt wählen …"
        aria-label="Nach Kontakt aus dem Adressbuch filtern"
        bind:value={cq}
        oninput={() => { cOpen = true; contactSearch(); }}
        onfocus={() => { cOpen = true; contactSearch(); }}
        onblur={() => setTimeout(() => (cOpen = false), 150)}
        onkeydown={contactKey}
      />
      {#if cOpen}
        <ul class="results card">
          {#each cResults as c, i (c.id)}
            <li>
              <button class:active={i === cActive} onmousedown={() => chooseContact(c)}>
                <strong>{c.display_name}</strong>
                <span class="muted small">{[c.postcode, c.city].filter(Boolean).join(" ")}</span>
              </button>
            </li>
          {:else}
            <li class="muted small none">{cq ? "Kein Treffer im Adressbuch" : "Adressbuch ist leer"}</li>
          {/each}
        </ul>
      {/if}
    </div>
    <label class="button" title="Ein mit Briefwerk erzeugtes PDF „mit Quelldaten“ wieder im Editor öffnen">
      Brief aus PDF öffnen<input type="file" accept="application/pdf,.pdf" hidden onchange={fromPDF} />
    </label>
  </div>
  {#if contactFilter}
    <p class="small">
      Nur Briefe an <strong>{contactName || "…"}</strong>.
      <a href="#/adressbuch/{contactFilter}">Kontakt öffnen</a> · <a href="#/archiv">Alle Briefe anzeigen</a>
    </p>
  {/if}
  {#if seriesFilter}
    <p class="small">Nur Briefe einer Serie. <button class="link" onclick={() => showSeries("")}>Alle anzeigen</button></p>
  {/if}

  {#if !loading && entries.length === 0}
    <div class="empty card">
      {q || contactFilter || seriesFilter ? "Keine Treffer." : "Noch keine Briefe archiviert. Jeder heruntergeladene Brief wird hier mit seinen PDFs abgelegt."}
    </div>
  {:else}
    <table class="list">
      <thead><tr><th>Erzeugt</th><th>Empfänger</th><th>Betreff</th><th>Vorlage</th><th>Dateien</th></tr></thead>
      <tbody>
        {#each entries as e (e.id)}
          <tr onclick={() => open(e)}>
            <td class="nowrap">{when(e.created_at)}</td>
            <td>{firstLines(e.recipient)}</td>
            <td><strong>{e.subject || (e.kind === "sheet" ? "" : "–")}</strong>{#if e.kind === "sheet"}<span class="tag" title="Adressblatt für den Fensterumschlag">Adressblatt</span>{/if}{#if e.series_id}<span class="tag series" title="Teil eines Serienbriefs">Serie</span>{/if}{#each e.stamps ?? [] as st}<span class="tag series" title="Internetmarke {st.product_name}, Sendungsnummer {st.voucher_id}">Porto {euro(st.price_cents)}</span>{/each}</td>
            <td class="muted">{e.template_name || "–"}</td>
            <td class="nowrap">
              {#each e.files as f}<span class="tag">{modeLabel[f.mode]}</span>{/each}
              {#if e.paperless}<span class="tag pl {e.paperless.status}" title={plTitle(e.paperless)}>Paperless{plMark[e.paperless.status]}</span>{/if}
            </td>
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
        <div><strong>{detail.subject || "–"}</strong>{#if detail.kind === "sheet"} <span class="tag">Adressblatt</span>{/if}</div>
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
              {#if detail.stamps?.length}
                <button onclick={() => getFile(f, true)}>Ansehen</button>
                <button onclick={() => getFile(f, false)}>Herunterladen</button>
              {:else}
                <a class="button" href="api/archive/{detail.id}/files/{f.id}" target="_blank" rel="noopener">Ansehen</a>
                <a class="button" href="api/archive/{detail.id}/files/{f.id}?download=1" download={f.filename}>Herunterladen</a>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#each detail.stamps ?? [] as st (st.id)}
      <h3>Internetmarke</h3>
      <div class="grid g2">
        <div>
          <div><strong>{st.product_name}</strong> · {euro(st.price_cents)}</div>
          <div class="small">Gekauft {when(st.created_at)} · gültig bis {validUntil(st.created_at)}</div>
          <div class="small">Sendungsnummer <code>{st.voucher_id}</code>{#if st.track_id} · international <code>{st.track_id}</code>{/if}</div>
          <div class="muted small">Bestellung {st.shop_order_id}. Verfolgen: <a href="https://www.deutschepost.de/briefstatus" target="_blank" rel="noopener noreferrer">deutschepost.de/briefstatus</a></div>
        </div>
        <div>
          <div class="lbl">An die Post übermittelt</div>
          <div class="address small">{addressLines(st.receiver).join("\n")}</div>
        </div>
      </div>
      <div class="small mt">
        {#each st.prints as p, i}
          <div class:warn={p.reprint}>{p.reprint ? "Nachdruck" : "Ausgegeben"} {when(p.printed_at)}</div>
        {:else}
          <div class="muted">Noch nicht ausgegeben.</div>
        {/each}
      </div>
      <div class="plbox mt">
        {#if st.refund_status}<span class="tag">{refundLabel[st.refund_status]}</span>{/if}
        <span style="flex:1"></span>
        {#if postageOn && (st.refund_status === "open" || stampRefundable(st))}
          <button onclick={() => refund(st)}>{st.refund_status === "open" ? "Erstattungsstatus abfragen" : "Erstattung beantragen"}</button>
        {/if}
      </div>
    {/each}

    {#if paperlessOn || detail.paperless}
      <h3>Paperless</h3>
      <div class="plbox">
        <span class="small">
          {#if !detail.paperless}
            Noch nicht an Paperless übergeben.
          {:else}
            <span class="tag pl {detail.paperless.status}">{plLabel[detail.paperless.status]}</span>
            {when(detail.paperless.created_at)}
            {#if detail.paperless.task_id}<span class="muted">· Aufgabe <code>{detail.paperless.task_id}</code></span>{/if}
            {#if detail.paperless.error}<div class="err small">{detail.paperless.error}</div>{/if}
          {/if}
        </span>
        <span style="flex:1"></span>
        {#if paperlessOn}
          <button disabled={sending || detail.paperless?.status === "pending"} onclick={sendPaperless}>
            {detail.paperless ? "Erneut an Paperless senden" : "An Paperless senden"}
          </button>
        {/if}
      </div>
      {#if detail.paperless?.status === "ok"}
        <p class="muted small">Paperless hat das Dokument angenommen und verarbeitet es; ob es dort angelegt wurde (z. B. kein Duplikat), zeigt Paperless unter „Aufgaben“.</p>
      {/if}
    {/if}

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
  .tag.pl.ok { color: var(--ok, #1a7f37); }
  .tag.pl.error { color: var(--err); }
  .plbox { display: flex; gap: 1rem; align-items: center; }
  .err { color: var(--err); margin-top: .25rem; }
  .cfilter { position: relative; width: 220px; }
  .cfilter input { width: 100%; }
  .results { position: absolute; z-index: 20; left: 0; right: 0; top: 2.5rem; margin: 0; padding: .25rem; list-style: none; max-height: 320px; overflow: auto; box-shadow: 0 8px 24px rgb(0 0 0 / .12); min-width: 260px; }
  .results button { display: flex; flex-direction: column; align-items: flex-start; width: 100%; border: 0; background: none; padding: .4rem .6rem; white-space: normal; text-align: left; }
  .results button.active, .results button:hover { background: var(--soft); }
  .none { padding: .5rem .6rem; }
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
