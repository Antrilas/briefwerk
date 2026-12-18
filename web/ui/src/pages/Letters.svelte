<script>
  import { onMount } from "svelte";
  import { api, uploadFile, debounce, fetchArchiveFile, downloadVersion, confirmReprint, download } from "../lib/api.js";
  import { euro, validUntil, stampRefundable, refundLabel, addressLines, stampState } from "../lib/postage.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import { openAsNewLetter } from "../lib/letter.js";
  import Modal from "../components/Modal.svelte";

  const PAGE = 50;
  let letters = $state([]);
  let total = $state(0);
  let q = $state("");
  let status = $state(""); // "" | draft | open | sent
  let loading = $state(true);
  let detail = $state(null);
  // Filter in der Adresse: #/briefe/kontakt/<id>, #/briefe/serie/<id>
  const hashContact = () => Number(location.hash.match(/kontakt\/(\d+)/)?.[1]) || 0;
  const hashSeries = () => location.hash.match(/serie\/([0-9a-f]+)/)?.[1] ?? "";
  let contactFilter = $state(hashContact());
  let seriesFilter = $state(hashSeries());
  let contactName = $state("");
  let cq = $state("");
  let cResults = $state([]);
  let cOpen = $state(false);
  let cActive = $state(0);
  let paperlessOn = $state(false);
  let postageOn = $state(false);
  let sending = $state(false);
  let poll;

  async function load(more = false) {
    try {
      const p = new URLSearchParams({ q, limit: PAGE, offset: more ? letters.length : 0 });
      if (status) p.set("status", status);
      if (contactFilter) p.set("contact", contactFilter);
      if (seriesFilter) p.set("series", seriesFilter);
      const res = await api.get("letters?" + p);
      letters = more ? [...letters, ...res.letters] : res.letters;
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
    // Filter stehen in der Adresse; Zurück/Vor und Links wirken sofort.
    const onHash = () => {
      const c = hashContact(), s = hashSeries();
      if (c === contactFilter && s === seriesFilter) return;
      contactFilter = c;
      seriesFilter = s;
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

  function setStatus(s) {
    status = s;
    loading = true;
    load();
  }

  async function open(l) {
    try {
      detail = await api.get(`letters/${l.id}`);
      watchPaperless(detail.id);
    } catch (e) {
      toastError(e);
    }
  }

  // Liste und geöffneten Brief nach einer Änderung auffrischen
  async function refresh(id) {
    const fresh = await api.get(`letters/${id}`);
    if (detail?.id === id) detail = fresh;
    const i = letters.findIndex((x) => x.id === id);
    if (i >= 0) letters[i] = { ...fresh, draft: undefined, archive: undefined };
    return fresh;
  }

  async function setSent(l, sent, ev) {
    ev?.stopPropagation();
    try {
      await api.post(`letters/${l.id}/sent`, { sent });
      await refresh(l.id);
    } catch (e) {
      toastError(e);
    }
  }

  async function downloadLatest(l, ev) {
    ev?.stopPropagation();
    try {
      const r = await downloadVersion(l.latest_archive_id, confirmReprint);
      if (r) download(r.blob, r.filename);
      await refresh(l.id);
    } catch (e) {
      toastError(e);
    }
  }

  // einzelne Datei einer Fassung ansehen oder herunterladen
  async function getFile(v, f, view) {
    try {
      const r = await fetchArchiveFile(v.id, f.id, confirmReprint, !view);
      if (!r) return;
      if (view) window.open(URL.createObjectURL(r.blob), "_blank", "noopener");
      else download(r.blob, r.filename);
      await refresh(detail.id);
    } catch (e) {
      toastError(e);
    }
  }

  async function refund(st) {
    if (!st.refund_status && !confirm(`Erstattung der Marke ${st.voucher_id} (${euro(st.price_cents)}) bei der Post beantragen?\n\nDie Marke darf danach nicht mehr verwendet werden – ein schon gedrucktes Blatt vernichten.`)) return;
    try {
      const r = await api.post(`postage/stamps/${st.id}/refund`);
      toast(r.refund_status === "refunded" ? "Die Post hat die Marke erstattet" : r.refund_status === "rejected" ? "Die Post hat die Erstattung abgelehnt" : "Erstattung beantragt – Status später erneut abfragen");
      await refresh(detail.id);
    } catch (e) {
      toastError(e);
    }
  }

  // An Paperless senden (neueste Fassung); Status nachladen, bis er feststeht.
  async function sendPaperless() {
    sending = true;
    try {
      detail.paperless = await api.post(`archive/${detail.latest_archive_id}/paperless`);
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
        const l = await refresh(id);
        if (l.paperless?.status === "ok") toast("An Paperless übergeben");
        if (l.paperless?.status === "error") toastError(new Error("Paperless: " + l.paperless.error));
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
    location.hash = `#/briefe/kontakt/${c.id}`;
  }

  function contactKey(e) {
    if (!cOpen || !cResults.length) return;
    if (e.key === "ArrowDown") { cActive = (cActive + 1) % cResults.length; e.preventDefault(); }
    if (e.key === "ArrowUp") { cActive = (cActive - 1 + cResults.length) % cResults.length; e.preventDefault(); }
    if (e.key === "Enter") { chooseContact(cResults[cActive]); e.preventDefault(); }
    if (e.key === "Escape") cOpen = false;
  }

  async function copy() {
    try {
      let letterJSON = null;
      if (!detail.draft && detail.latest_archive_id) letterJSON = (await api.get(`archive/${detail.latest_archive_id}`)).letter;
      await openAsNewLetter(detail.draft, letterJSON, api);
      toast("Kopie als neuer Brief angelegt");
    } catch (e) {
      toastError(e);
    }
  }

  async function remove() {
    const what = `Brief Nr. ${detail.id} („${detail.subject || (detail.kind === "sheet" ? "Adressblatt" : "ohne Betreff")}“)`;
    const extra = detail.versions ? ` Alle ${detail.versions} gespeicherten PDF-Fassungen gehen dabei verloren.` : "";
    const st = detail.stamp && !detail.stamp.prints?.length && !detail.stamp.refund_status ? " Die Marke bleibt gekauft und wird wieder frei." : "";
    if (!confirm(`${what} endgültig löschen?${extra}${st}`)) return;
    try {
      await api.del(`letters/${detail.id}`);
      detail = null;
      toast("Brief gelöscht");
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
      if (!confirm(`Brief „${src.letter.subject}“ aus dem PDF als neuen Brief anlegen?`)) return;
      const hasRecipient = await openAsNewLetter(src.editor, src.letter, api);
      if (!hasRecipient) toast("Brief angelegt – bitte den Empfänger neu wählen");
    } catch (e) {
      toastError(e);
    }
  }

  const when = (iso) => new Date(iso).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" });
  const day = (iso) => new Date(iso).toLocaleDateString("de-DE");
  const firstLines = (r) => r.split("\n").slice(0, 2).join(", ");
  const modeLabel = { flat: "Versand", source: "Archiv" };
  const kb = (n) => (n / 1024).toFixed(0) + " KB";
  const plMark = { pending: " …", ok: " ✓", error: " ✗" };
  const plLabel = { pending: "wird übergeben …", ok: "übergeben", error: "fehlgeschlagen" };
  const plTitle = (p) => `Paperless: ${plLabel[p.status]}` + (p.error ? ` – ${p.error}` : "");
  const kindTag = { sheet: "Adressblatt", series: "Serienbrief-Entwurf" };
  const filters = [["", "Alle"], ["draft", "Entwürfe"], ["open", "Nicht verschickt"], ["sent", "Verschickt"]];
</script>

<div class="page">
  <div class="toolbar">
    <h1 style="margin:0">Briefe</h1>
    <div class="seg" role="radiogroup" aria-label="Stand">
      {#each filters as [v, label]}
        <button role="radio" aria-checked={status === v} class:on={status === v} onclick={() => setStatus(v)}>{label}</button>
      {/each}
    </div>
    <input class="grow search" placeholder="Suchen (Betreff, Empfänger …)" bind:value={q} oninput={search} />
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
    <label class="button" title="Ein mit Briefwerk erzeugtes PDF „mit Quelldaten“ als neuen Brief anlegen">
      Brief aus PDF<input type="file" accept="application/pdf,.pdf" hidden onchange={fromPDF} />
    </label>
    <a class="button primary" href="#/brief">Neuer Brief</a>
  </div>
  {#if contactFilter}
    <p class="small">
      Nur Briefe an <strong>{contactName || "…"}</strong>.
      <a href="#/adressbuch/{contactFilter}">Kontakt öffnen</a> · <a href="#/briefe">Alle Briefe anzeigen</a>
    </p>
  {/if}
  {#if seriesFilter}
    <p class="small">Nur Briefe eines Serienbriefs. <a href="#/briefe">Alle anzeigen</a></p>
  {/if}

  {#if !loading && letters.length === 0}
    <div class="empty card">
      {q || contactFilter || seriesFilter || status ? "Keine Treffer." : "Noch keine Briefe. Jeder Brief erscheint hier, sobald er gespeichert ist."}
    </div>
  {:else}
    <table class="list">
      <thead>
        <tr><th>Nr.</th><th>Empfänger</th><th>Betreff</th><th>Marke</th><th>PDF erzeugt</th><th>Heruntergeladen</th><th>Verschickt</th>{#if paperlessOn}<th>Paperless</th>{/if}</tr>
      </thead>
      <tbody>
        {#each letters as l (l.id)}
          <tr onclick={() => open(l)}>
            <td class="muted">{l.id}</td>
            <td>{l.recipient ? firstLines(l.recipient) : "–"}</td>
            <td><strong>{l.subject || "–"}</strong>{#if kindTag[l.kind]}<span class="tag series">{kindTag[l.kind]}</span>{/if}{#if l.series_id}<span class="tag series" title="Teil eines Serienbriefs">Serie</span>{/if}</td>
            <td class="nowrap">
              {#if l.stamp}<span class="tag" title="{l.stamp.product_name}, Sendungsnummer {l.stamp.voucher_id}">{euro(l.stamp.price_cents)}</span><span class="small muted">{stampState(l.stamp)}</span>{:else}<span class="muted">–</span>{/if}
            </td>
            <td class="nowrap">{#if l.versions}{when(l.last_pdf_at)}{#if l.versions > 1}<span class="small muted"> ({l.versions})</span>{/if}{:else}<span class="tag">Entwurf</span>{/if}</td>
            <td class="nowrap">
              {#if l.downloads}{when(l.last_download_at)}{#if l.downloads > 1}<span class="small muted"> ({l.downloads}×)</span>{/if}
              {:else if l.versions}<button class="small" onclick={(e) => downloadLatest(l, e)}>Herunterladen</button>{:else}<span class="muted">–</span>{/if}
            </td>
            <td class="nowrap">
              {#if l.sent_at}{day(l.sent_at)}{:else if l.versions}<button class="small" onclick={(e) => setSent(l, true, e)}>Verschickt</button>{:else}<span class="muted">–</span>{/if}
            </td>
            {#if paperlessOn}
              <td>{#if l.paperless}<span class="tag pl {l.paperless.status}" title={plTitle(l.paperless)}>Paperless{plMark[l.paperless.status]}</span>{:else}<span class="muted">–</span>{/if}</td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
    <div class="foot muted small">
      {letters.length} von {total}
      {#if letters.length < total}<button onclick={() => load(true)}>Weitere laden</button>{/if}
    </div>
  {/if}
</div>

{#if detail}
  <Modal title="Brief Nr. {detail.id}" onclose={() => (detail = null)} wide>
    <div class="grid g2">
      <div>
        <div class="lbl">Empfänger</div>
        <div class="address">{detail.recipient || "–"}</div>
      </div>
      <div>
        <div class="lbl">Betreff</div>
        <div><strong>{detail.subject || "–"}</strong>{#if kindTag[detail.kind]} <span class="tag">{kindTag[detail.kind]}</span>{/if}</div>
        <div class="lbl mt">Angelegt · zuletzt geändert</div>
        <div>{when(detail.created_at)} · {when(detail.updated_at)}</div>
        <div class="lbl mt">Verschickt</div>
        <div>
          {#if detail.sent_at}{day(detail.sent_at)} <button class="link" onclick={() => setSent(detail, false)}>zurücknehmen</button>
          {:else if detail.versions}<button onclick={() => setSent(detail, true)}>Als verschickt markieren</button>
          {:else}<span class="muted">noch kein PDF</span>{/if}
        </div>
        {#if detail.series_id}
          <div class="lbl mt">Serienbrief</div>
          <div><a href="#/briefe/serie/{detail.series_id}" onclick={() => (detail = null)}>Alle Briefe dieses Serienbriefs</a></div>
        {/if}
      </div>
    </div>

    {#if detail.stamp}
      {@const st = detail.stamp}
      <h3>Internetmarke</h3>
      <div class="grid g2">
        <div>
          <div><strong>{st.product_name}</strong> · {euro(st.price_cents)} <span class="tag">{stampState(st)}</span></div>
          <div class="small">Gekauft {when(st.created_at)} · gültig bis {validUntil(st.created_at)}</div>
          <div class="small">Sendungsnummer <code>{st.voucher_id}</code>{#if st.track_id} · international <code>{st.track_id}</code>{/if}</div>
          <div class="muted small">Verfolgen: <a href="https://www.deutschepost.de/briefstatus" target="_blank" rel="noopener noreferrer">deutschepost.de/briefstatus</a></div>
        </div>
        <div>
          <div class="lbl">An die Post übermittelt</div>
          <div class="address small">{addressLines(st.receiver).join("\n")}</div>
        </div>
      </div>
      <div class="small mt">
        {#each st.prints as p}
          <div class:warn={p.reprint}>{p.reprint ? "Nachdruck" : "Ausgegeben"} {when(p.printed_at)}</div>
        {:else}
          <div class="muted">Noch nicht ausgegeben.</div>
        {/each}
      </div>
      {#if postageOn && (st.refund_status === "open" || stampRefundable(st))}
        <div class="plbox mt"><span style="flex:1"></span><button onclick={() => refund(st)}>{st.refund_status === "open" ? "Erstattungsstatus abfragen" : "Erstattung beantragen"}</button></div>
      {/if}
    {/if}

    <h3>PDF-Fassungen</h3>
    {#each detail.archive ?? [] as v, i (v.id)}
      <div class="version">
        <div class="small"><strong>Fassung {detail.archive.length - i}</strong> · erzeugt {when(v.created_at)}{#if i === 0} · neueste{/if}
          · {v.downloads.length ? `heruntergeladen: ${v.downloads.map((x) => when(x.at) + (x.reprint ? " (Nachdruck)" : "")).join(", ")}` : "nicht heruntergeladen"}</div>
        <table class="files">
          <tbody>
            {#each v.files as f}
              <tr>
                <td><strong>{modeLabel[f.mode]}</strong><div class="muted small">PDF/A-{f.pdf_a.slice(2)} · {kb(f.size)}</div></td>
                <td class="hash"><span class="muted small">SHA-256</span><code>{f.sha256}</code></td>
                <td class="nowrap">
                  <button onclick={() => getFile(v, f, true)}>Ansehen</button>
                  <button onclick={() => getFile(v, f, false)}>Herunterladen</button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <p class="muted small">Noch kein PDF erzeugt – im Editor „PDF erzeugen“.</p>
    {/each}

    {#if detail.versions && (paperlessOn || detail.paperless)}
      <h3>Paperless</h3>
      <div class="plbox">
        <span class="small">
          {#if !detail.paperless}
            Die neueste Fassung ist noch nicht an Paperless übergeben.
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
    {/if}

    <p class="muted small">Erzeugte Fassungen werden nie geändert; die Prüfsumme belegt, dass eine Datei unverändert ist. Ein geänderter Brief bekommt eine neue Fassung.</p>

    {#snippet footer()}
      <button class="danger" onclick={remove}>Löschen</button>
      <span style="flex:1"></span>
      <button onclick={copy}>Als neuen Brief kopieren</button>
      {#if detail.latest_archive_id}<button onclick={() => downloadLatest(detail)}>Herunterladen</button>{/if}
      <a class="button primary" href="#/brief/{detail.id}" onclick={() => (detail = null)}>Bearbeiten</a>
    {/snippet}
  </Modal>
{/if}

<style>
  .search { max-width: 320px; }
  .seg { display: inline-flex; border: 1px solid var(--line); border-radius: 99px; overflow: hidden; }
  .seg button { border: 0; border-radius: 0; padding: .25rem .75rem; font-size: .85rem; background: transparent; }
  .seg button.on { background: var(--accent); color: var(--accent-fg); }
  .tag.pl.ok { color: var(--ok, #1a7f37); }
  .tag.pl.error { color: var(--err); }
  .plbox { display: flex; gap: 1rem; align-items: center; }
  .err { color: var(--err); margin-top: .25rem; }
  .cfilter { position: relative; width: 200px; }
  .cfilter input { width: 100%; }
  .results { position: absolute; z-index: 20; left: 0; right: 0; top: 2.5rem; margin: 0; padding: .25rem; list-style: none; max-height: 320px; overflow: auto; box-shadow: 0 8px 24px rgb(0 0 0 / .12); min-width: 260px; }
  .results button { display: flex; flex-direction: column; align-items: flex-start; width: 100%; border: 0; background: none; padding: .4rem .6rem; white-space: normal; text-align: left; }
  .results button.active, .results button:hover { background: var(--soft); }
  .none { padding: .5rem .6rem; }
  .nowrap { white-space: nowrap; }
  .tag.series { margin-left: .5rem; font-weight: normal; }
  td button.small { font-size: .78rem; padding: .15rem .5rem; }
  .foot { display: flex; gap: 1rem; align-items: center; margin-top: .6rem; }
  .lbl { font-size: .75rem; color: var(--muted); text-transform: uppercase; letter-spacing: .05em; }
  .mt { margin-top: .6rem; }
  .version { margin-bottom: .8rem; }
  table.files { width: 100%; border-collapse: collapse; }
  table.files td { padding: .45rem .4rem; border-bottom: 1px solid var(--line); vertical-align: middle; }
  .hash { max-width: 300px; }
  .hash code { display: block; font-size: .72rem; word-break: break-all; }
</style>
