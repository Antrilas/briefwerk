<script>
  import { onMount } from "svelte";
  import { api, createLetter, createSeries, download, debounce } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import {
    DRAFT_KEY, freshDraft, migrateDraft, applyTemplate, buildLetter, missingFields, fieldLabel,
    letterVars, expand, hasPlaceholder, seriesRecipients,
  } from "../lib/letter.js";
  import SeriesPicker from "../components/SeriesPicker.svelte";
  import RecipientPicker from "../components/RecipientPicker.svelte";
  import Modal from "../components/Modal.svelte";
  import MarkdownEditor from "../components/MarkdownEditor.svelte";
  import PdfPreview from "../components/PdfPreview.svelte";
  import { euro, limits, liabilityHint, addressLines } from "../lib/postage.js";

  function loadDraft() {
    try {
      const saved = JSON.parse(localStorage.getItem(DRAFT_KEY) || "null");
      if (saved) return migrateDraft(saved);
    } catch {}
    return null;
  }

  let senders = $state([]);
  let templates = $state([]);
  let specs = $state([]);
  let placeholderDocs = $state([]);
  const restored = loadDraft();
  let d = $state(restored ?? freshDraft());
  let ready = $state(false);
  let downloading = $state(false);
  let offerSave = $state(null); // { contact, dups }
  let manualPreview = $state(null);
  let previewIdx = $state(0); // Serienbrief: Vorschau für diesen Empfänger
  let paperlessOn = $state(false); // Paperless-Anbindung eingeschaltet (BRIEFWERK_PAPERLESS)
  let postageOn = $state(false); // Porto per Internetmarke eingeschaltet (BRIEFWERK_PORTO)
  let products = $state([]); // Briefprodukte von heute
  let productsError = $state("");
  let postageCheck = $state(null); // { receiver, problems }
  let buy = $state(null); // Kaufbestätigung: { product, receiver, info, balance }

  const tpl = $derived(templates.find((t) => t.id === d.templateId) ?? null);
  const sender = $derived(senders.find((s) => s.id === d.senderId));
  const spec = $derived(Object.fromEntries(specs.map((s) => [s.key, s])));

  onMount(async () => {
    api.get("version").then((v) => {
      paperlessOn = !!v.paperless;
      postageOn = !!v.postage;
    }).catch(() => {});
    try {
      [senders, templates, { fields: specs, placeholders: placeholderDocs }] = await Promise.all([
        api.get("senders"), api.get("templates"), api.get("templates/fields"),
      ]);
      if (!templates.find((t) => t.id === d.templateId)) {
        // neuer Entwurf oder Vorlage gelöscht: Standardvorlage (die erste)
        applyTemplate(d, templates[0], null);
      }
      if (!senders.find((s) => s.id === d.senderId)) {
        d.senderId = (senders.find((s) => s.is_default) ?? senders[0])?.id ?? null;
      }
      // Serienbrief: Kontakte neu laden (Änderungen im Adressbuch, gelöschte fallen weg)
      if (d.seriesContacts?.length) {
        const fresh = await Promise.all(d.seriesContacts.map((c) => api.get(`contacts/${c.id}`).catch(() => null)));
        d.seriesContacts = fresh.filter(Boolean);
      }
      // Empfänger aus älteren Entwürfen: Platzhalterwerte nachladen
      const r = d.recipient;
      if (r?.fromBook && r.contact.id && !r.contact.placeholders) {
        api.get(`contacts/${r.contact.id}`).then((c) => (d.recipient = { contact: c, fromBook: true })).catch(() => {});
      }
    } catch (e) {
      toastError(e);
    }
    ready = true;
  });

  // Entwurf lokal sichern
  $effect(() => {
    localStorage.setItem(DRAFT_KEY, JSON.stringify($state.snapshot(d)));
  });

  // Anschrift/Anrede bei manuell eingegebenem Empfänger vom Server berechnen lassen
  const refreshManual = debounce(async (c) => {
    try {
      manualPreview = (await api.post("contacts/preview", c)).contact;
    } catch {
      manualPreview = null;
    }
  }, 250);
  $effect(() => {
    if (d.recipient && !d.recipient.fromBook) refreshManual($state.snapshot(d.recipient.contact));
    else manualPreview = null;
  });

  const seriesView = $derived(d.series ? (d.seriesContacts[Math.min(previewIdx, d.seriesContacts.length - 1)] ?? null) : null);
  const recipientView = $derived(d.series ? seriesView : d.recipient?.fromBook ? d.recipient.contact : manualPreview);
  const vars = $derived(letterVars(sender, recipientView));
  const missing = $derived(
    ready ? missingFields(d, tpl, specs, { sender, recipient: d.series ? d.seriesContacts.length > 0 : d.recipient }) : ["…"],
  );
  // Für die Vorschau reichen Absender, Empfänger und Betreff
  const sheet = $derived(!!d.sheet && !d.series);
  const previewMissing = $derived(missing.filter((m) => ["Absender", "Empfänger", fieldLabel(tpl, spec.subject ?? { label: "Betreff" })].includes(m)));
  const letter = $derived(ready && sender ? buildLetter($state.snapshot(d), tpl, sender, recipientView) : null);

  // Internetmarke: Produkte laden, Empfänger/Absender in Post-Feldern prüfen
  const postageActive = $derived(postageOn && !d.series && !!d.postage?.on);
  $effect(() => {
    if (!postageActive || products.length || productsError) return;
    api.get("postage/products").then((r) => (products = r.products)).catch((e) => (productsError = e.message));
  });
  const checkPostage = debounce(async (contact, sender) => {
    try {
      postageCheck = await api.post("postage/check", { contact, sender });
    } catch (e) {
      postageCheck = { problems: [e.message] };
    }
  }, 300);
  $effect(() => {
    if (!postageActive) {
      postageCheck = null;
      return;
    }
    const c = recipientView ? $state.snapshot(recipientView) : null;
    checkPostage(c, sender?.postage_address ?? {});
  });
  const international = $derived(!!postageCheck?.receiver && postageCheck.receiver.country !== "DEU");
  const offered = $derived(products.filter((p) => p.transport === (international ? "international" : "national")).sort((a, b) => a.price_cents - b.price_cents));
  const product = $derived(offered.find((p) => p.code === d.postage?.product) ?? null);
  const postageProblems = $derived(
    postageActive ? [...(postageCheck?.problems ?? []), ...(recipientView ? [] : ["Empfänger fehlt"]), ...(product || d.postage?.stampId ? [] : ["Porto-Produkt wählen"])] : [],
  );

  function chooseTemplate(t) {
    if (t.id === d.templateId) return;
    applyTemplate(d, t, tpl);
  }

  function onRecipientChange() {
    const pref = d.recipient?.fromBook ? d.recipient.contact.preferred_template_id : null;
    const t = pref && templates.find((t) => t.id === pref);
    if (t && t.id !== d.templateId) {
      applyTemplate(d, t, tpl);
      toast(`Vorlage „${t.name}“ gewählt (bevorzugt für diesen Empfänger)`);
    }
  }

  // Sichtbarkeit / Sperre eines Bausteins in der aktuellen Vorlage
  const shown = (key) => tpl?.fields?.[key]?.visible ?? spec[key]?.default?.visible ?? true;
  const locked = (key) => !!tpl?.fields?.[key]?.locked;
  const label = (key) => (spec[key] ? fieldLabel(tpl, spec[key]) : key) + (tpl?.fields?.[key]?.required ? " *" : "");
  const resolved = (text) => (hasPlaceholder(text) ? expand(text, vars) : null);

  async function doSeries() {
    const n = d.seriesContacts.length;
    if (!confirm(`Serienbrief an ${n} Empfänger erzeugen? Jeder Brief wird einzeln im Archiv abgelegt.`)) return;
    downloading = true;
    try {
      const contacts = $state.snapshot(d.seriesContacts);
      const { blob, filename, warnings, count, paperless } = await createSeries(letter, seriesRecipients(contacts), $state.snapshot(d), d.mode, d.seriesOutput, !!d.duplex, paperlessOn && !!d.paperless);
      download(blob, filename);
      toast(`Serienbrief mit ${count} Briefen erzeugt und im Archiv abgelegt` + (paperless ? `; ${paperless} gehen an Paperless` : "") + (warnings.length ? "\n" + warnings.slice(0, 5).join("\n") + (warnings.length > 5 ? `\n… und ${warnings.length - 5} weitere Hinweise` : "") : ""));
      Promise.all(contacts.map((c) => api.post(`contacts/${c.id}/used`))).catch(() => {});
    } catch (e) {
      toastError(e);
    } finally {
      downloading = false;
    }
  }

  // Mit Internetmarke: erst Kauf bestätigen lassen (Preis, Anschrift, Tagesstand)
  async function askBuy() {
    if (postageProblems.length) return toastError(new Error(postageProblems.join("\n")));
    buy = { product: d.postage.stampId ? null : product, receiver: postageCheck.receiver, info: null, balance: null, balanceError: "" };
    api.get("postage").then((i) => buy && (buy.info = i)).catch(() => {});
    api.get("postage/balance").then((b) => buy && (buy.balance = b.balance_cents)).catch((e) => buy && (buy.balanceError = e.message));
  }

  async function doDownload(confirmed = false) {
    if (d.series) return doSeries();
    if (postageActive && !confirmed) return askBuy();
    const order = postageActive ? {
      product_code: product?.code ?? 0, price_cents: product?.price_cents ?? 0,
      sender: $state.snapshot(sender.postage_address), receiver: $state.snapshot(postageCheck.receiver),
      stamp_id: d.postage.stampId ?? null,
    } : null;
    buy = null;
    downloading = true;
    try {
      const r = d.recipient;
      const contactId = r?.fromBook ? (r.contact.id ?? null) : null;
      const { blob, filename, warnings, archiveId, paperless, stampId } = await createLetter(letter, $state.snapshot(d), d.mode, contactId, paperlessOn && !!d.paperless, order);
      download(blob, filename);
      if (stampId) d.postage.stampId = null;
      const what = (sheet ? "Adressblatt: " : "") + { flat: "PDF (flach)", source: "PDF mit Quelldaten", both: "Beide PDFs (ZIP)" }[d.mode];
      toast(`${what} ${stampId ? "mit Internetmarke " : ""}erzeugt und im Archiv abgelegt (Nr. ${archiveId})` + (paperless ? ", geht an Paperless" : "") + (warnings.length ? "\n" + warnings.join("\n") : ""));
      if (r?.fromBook && r.contact.id) {
        api.post(`contacts/${r.contact.id}/used`).catch(() => {});
      } else if (r && manualPreview) {
        const c = $state.snapshot(r.contact);
        const dups = await api.post("contacts/duplicates", c);
        offerSave = { contact: { ...c, preferred_template_id: null }, dups };
      }
    } catch (e) {
      if (e.stampId) d.postage.stampId = e.stampId;
      toastError(e);
    } finally {
      downloading = false;
    }
  }

  async function saveRecipient() {
    try {
      const saved = await api.post("contacts", offerSave.contact);
      await api.post(`contacts/${saved.id}/used`);
      d.recipient = { contact: saved, fromBook: true };
      toast("Empfänger ins Adressbuch übernommen");
    } catch (e) {
      toastError(e);
    }
    offerSave = null;
  }

  function useExisting(c) {
    d.recipient = { contact: c, fromBook: true };
    api.post(`contacts/${c.id}/used`).catch(() => {});
    offerSave = null;
  }

  function newLetter() {
    if (!confirm("Aktuellen Entwurf verwerfen und neuen Brief beginnen?")) return;
    const keep = tpl;
    const senderId = d.senderId;
    d = freshDraft();
    applyTemplate(d, keep ?? templates[0], null);
    if (!keep?.sender_id) d.senderId = senderId;
  }
</script>

{#snippet hint(text)}
  {@const r = resolved(text)}
  {#if r !== null}<div class="resolved small" title="So erscheint es im Brief">→ {r || "(leer)"}</div>{/if}
{/snippet}

{#snippet field(key, id, opts = {})}
  {#if shown(key)}
    <div class={opts.cls}>
      <label for={id}>{opts.label ?? label(key)}</label>
      {#if opts.multi}
        <textarea {id} rows={opts.rows ?? 1} bind:value={d.fields[key]} readonly={locked(key)} placeholder={opts.placeholder}></textarea>
      {:else}
        <input {id} bind:value={d.fields[key]} readonly={locked(key)} placeholder={opts.placeholder} class={opts.inputCls} />
      {/if}
      {@render hint(d.fields[key])}
    </div>
  {/if}
{/snippet}

<div class="letter">
  <section class="form">
    <div class="toolbar">
      <h1 style="margin:0">Brief</h1>
      <span style="flex:1"></span>
      <button onclick={newLetter}>Neuer Brief</button>
    </div>

    {#if templates.length > 1}
      <div class="tiles" role="radiogroup" aria-label="Vorlage">
        {#each templates as t (t.id)}
          <button role="radio" aria-checked={t.id === d.templateId} class="tile" class:on={t.id === d.templateId} onclick={() => chooseTemplate(t)}>
            {t.name}
          </button>
        {/each}
        <a class="small edit" href="#/vorlagen" title="Vorlagen bearbeiten">Vorlagen bearbeiten</a>
      </div>
    {/if}

    <h3>Absender</h3>
    {#if senders.length}
      <select bind:value={d.senderId} aria-label="Absender">
        {#each senders as s}
          <option value={s.id}>{s.label} – {s.name}</option>
        {/each}
      </select>
    {:else if ready}
      <p class="warn">Noch kein Absender angelegt. <a href="#/absender">Absender anlegen</a></p>
    {/if}

    <div class="rhead">
      <h3>Empfänger</h3>
      <div class="seg" role="radiogroup" aria-label="Art des Briefes">
        <button role="radio" aria-checked={!d.series && !d.sheet} class:on={!d.series && !d.sheet} onclick={() => { d.series = false; d.sheet = false; }}>Einzelbrief</button>
        <button role="radio" aria-checked={d.series} class:on={d.series} onclick={() => { d.series = true; d.sheet = false; }}>Serienbrief</button>
        <button role="radio" aria-checked={sheet} class:on={sheet} onclick={() => { d.sheet = true; d.series = false; }}>Adressblatt</button>
      </div>
    </div>
    {#if d.series}
      <SeriesPicker bind:selected={d.seriesContacts} />
      {#if d.seriesContacts.length > 1}
        <div class="pv small">
          <span class="muted">Vorschau für</span>
          <button class="link" aria-label="Voriger Empfänger" disabled={previewIdx === 0} onclick={() => previewIdx--}>‹</button>
          <select bind:value={previewIdx} aria-label="Vorschau für Empfänger">
            {#each d.seriesContacts as c, i (c.id)}<option value={i}>{i + 1}. {c.display_name}</option>{/each}
          </select>
          <button class="link" aria-label="Nächster Empfänger" disabled={previewIdx >= d.seriesContacts.length - 1} onclick={() => previewIdx++}>›</button>
        </div>
      {/if}
    {:else}
      <RecipientPicker bind:recipient={d.recipient} onchange={onRecipientChange} />
    {/if}
    {@render field("notes", "l-notes", { multi: true, cls: "mt" })}

    {#if ["your_ref", "your_date", "our_ref", "our_date"].some(shown) || tpl?.custom_fields?.length}
      <h3>{d.refStyle === "line" ? "Bezugszeichenzeile" : "Bezugszeichen"} und Datum</h3>
    {:else}
      <h3>Datum</h3>
    {/if}
    <div class="grid g4">
      {@render field("your_ref", "l-yr")}
      {@render field("your_date", "l-ym", { placeholder: "TT.MM.JJJJ" })}
      {@render field("our_ref", "l-or")}
      {@render field("our_date", "l-od", { placeholder: "TT.MM.JJJJ" })}
      {#each tpl?.custom_fields ?? [] as cf (cf.key)}
        <div>
          <label for="l-c-{cf.key}">{cf.label}{cf.required ? " *" : ""}</label>
          <input id="l-c-{cf.key}" bind:value={d.custom[cf.key]} />
          {@render hint(d.custom[cf.key])}
        </div>
      {/each}
      <div><label for="l-date">Datum</label><input id="l-date" type="date" bind:value={d.date} /></div>
    </div>

    <h3>Inhalt</h3>
    {#if sheet}
      <p class="muted small">Adressblatt: Es wird nur die Seite mit Absender, Anschrift und Infoblock gedruckt – zum Vorlegen vor ein Formular im Fensterumschlag. Betreff und Anlagen sind freiwillig.</p>
      <div class="grid g2">
        {@render field("subject", "l-subj", { inputCls: "subject", label: "Betreff (freiwillig)", placeholder: "z. B. Rücksendung Antrag vom 01.12.2026" })}
        {@render field("enclosures", "l-enc", { multi: true, rows: 2 })}
      </div>
    {:else}
    <div class="grid">
      {@render field("subject", "l-subj", { inputCls: "subject" })}
      {@render field("salutation", "l-sal")}
      <div>
        <label for="l-body">{label("body")}</label>
        {#if locked("body")}
          <textarea id="l-body" class="mono" rows="10" readonly value={d.fields.body}></textarea>
        {:else}
          <MarkdownEditor id="l-body" label="Brieftext" bind:value={d.fields.body} {vars} placeholders={placeholderDocs} />
        {/if}
      </div>
      <div class="grid g2">
        {@render field("closing", "l-close")}
        {@render field("enclosures", "l-enc", { multi: true, rows: 2 })}
        {@render field("copies", "l-cc", { multi: true, rows: 2 })}
      </div>
    </div>
    {/if}

    <h3>Layout</h3>
    <div class="row">
      <label class="check"><input type="radio" bind:group={d.form} value="B" /> DIN 5008 Form B</label>
      <label class="check"><input type="radio" bind:group={d.form} value="A" /> Form A</label>
      <label class="check"><input type="checkbox" bind:checked={d.marks} /> Falz- und Lochmarken</label>
    </div>
    {#if postageOn && !d.series}
      <h3>Porto</h3>
      <label class="check"><input type="checkbox" bind:checked={d.postage.on} /> Mit Internetmarke frankieren</label>
      {#if d.postage.on}
        <p class="muted small">Die Post druckt Rücksendeangabe, Marke und Anschrift gemeinsam; Briefwerk setzt den Block unverändert ins Anschriftfeld (Fensterumschlag). Gekauft wird erst beim Erzeugen, nach einer Bestätigung.</p>
        {#if d.postage.stampId}
          <p class="warn small">Eine schon gekaufte Marke wartet auf diesen Brief (der letzte Versuch schlug nach dem Kauf fehl). Sie wird beim nächsten Erzeugen verwendet – nicht erneut gekauft.
            <button class="link" onclick={() => (d.postage.stampId = null)}>Nicht verwenden</button></p>
        {:else}
          {#if productsError}
            <p class="err small">Produkte der Post nicht abrufbar: {productsError}</p>
          {/if}
          <select bind:value={d.postage.product} aria-label="Porto-Produkt">
            <option value={null}>– Produkt wählen ({international ? "Ausland" : "Inland"}) –</option>
            {#each offered as p (p.code)}
              <option value={p.code}>{p.name} – {euro(p.price_cents)}</option>
            {/each}
          </select>
          {#if product}
            <p class="muted small">{limits(product) ? "Bis " + limits(product) + ". " : ""}{liabilityHint(product)}</p>
          {/if}
        {/if}
        {#if postageCheck?.receiver}
          <div class="small muted">An die Post geht: <span class="plain">{addressLines(postageCheck.receiver).join(" · ")}</span></div>
        {/if}
        {#each postageCheck?.warnings ?? [] as w}<p class="warn small">{w}</p>{/each}
        {#each postageCheck?.problems ?? [] as p}
          <p class="err small">{p}{#if p.startsWith("Absender")} – <a href="#/absender">Absender bearbeiten</a>{/if}</p>
        {/each}
      {/if}
    {/if}

    <p class="muted small">* Pflichtfeld der Vorlage. Platzhalter wie <code>{"{{empfaenger.anrede}}"}</code> werden beim Erzeugen ersetzt.</p>
  </section>

  <PdfPreview {letter} missing={previewMissing} hint={sheet ? "Absender und Empfänger angeben – dann erscheint hier das Adressblatt." : "Absender, Empfänger und Betreff angeben – dann erscheint hier der Brief."}>
    {#snippet toolbar()}
      <select bind:value={d.mode} aria-label="Ausgabe-Modus">
        <option value="flat">Flach (Versand)</option>
        <option value="source">Mit Quelldaten (Archiv)</option>
        <option value="both">Beide (ZIP)</option>
      </select>
      {#if d.series}
        <select bind:value={d.seriesOutput} aria-label="Ausgabe des Serienbriefs" title="Was heruntergeladen wird; archiviert wird immer jeder Brief einzeln">
          <option value="print">Ein PDF zum Drucken</option>
          <option value="files">ZIP: ein PDF je Empfänger</option>
          <option value="both">ZIP: Druck-PDF + Einzel-PDFs</option>
        </select>
        {#if d.seriesOutput !== "files"}
          <label class="check small duplex" title="Leerseite nach Briefen mit ungerader Seitenzahl, damit jeder Brief auf einem neuen Blatt beginnt"><input type="checkbox" bind:checked={d.duplex} /> beidseitig</label>
        {/if}
      {/if}
      {#if paperlessOn}
        <label class="check small duplex" title="Den Brief nach dem Erzeugen an Paperless übergeben (Status im Archiv)"><input type="checkbox" bind:checked={d.paperless} /> an Paperless</label>
      {/if}
      <button class="primary" disabled={missing.length > 0 || postageProblems.length > 0 || downloading} title={[...missing, ...postageProblems].length ? "Es fehlt: " + [...missing, ...postageProblems].join(", ") : ""} onclick={() => doDownload()}>{d.series ? `Serienbrief erzeugen (${d.seriesContacts.length})` : postageActive ? "Frankieren und herunterladen" : d.mode === "both" ? "ZIP herunterladen" : sheet ? "Adressblatt herunterladen" : "PDF herunterladen"}</button>
    {/snippet}
  </PdfPreview>
</div>

{#if buy}
  <Modal title="Internetmarke kaufen?" onclose={() => (buy = null)}>
    {#if buy.product}
      <p><strong>{buy.product.name}</strong> für <strong>{euro(buy.product.price_cents)}</strong></p>
    {:else}
      <p>Schon gekaufte Marke verwenden – es wird nichts neu gekauft.</p>
    {/if}
    <div class="address card">{addressLines(buy.receiver).join("\n")}</div>
    <p class="small muted">
      {#if buy.balance !== null}Guthaben der Portokasse: {euro(buy.balance)}.{:else if buy.balanceError}Guthaben nicht abrufbar: {buy.balanceError}.{:else}Guthaben wird abgefragt …{/if}
      {#if buy.info}Heute gekauft: {euro(buy.info.spent_today_cents)} von {euro(buy.info.daily_limit_cents)} Tageslimit.{/if}
    </p>
    <p class="small">Jede Marke darf nur einmal verwendet werden. Ein Nachdruck aus dem Archiv ist nur nach Rückfrage möglich. Erstatten lässt sich die Marke innerhalb von 14 Tagen im Archiv; ob erstattet wird, entscheidet die Post.</p>
    {#if buy.product && buy.balance !== null && buy.balance < buy.product.price_cents}
      <p class="err small">Das Guthaben reicht nicht – bitte die Portokasse aufladen.</p>
    {/if}
    {#snippet footer()}
      <button onclick={() => (buy = null)}>Abbrechen</button>
      <button class="primary" onclick={() => doDownload(true)}>{buy.product ? `Für ${euro(buy.product.price_cents)} kaufen und erzeugen` : "Brief erzeugen"}</button>
    {/snippet}
  </Modal>
{/if}

{#if offerSave}
  <Modal title="Empfänger ins Adressbuch übernehmen?" onclose={() => (offerSave = null)}>
    <div class="address card">{manualPreview?.address_lines?.join("\n")}</div>
    {#if offerSave.dups.length}
      <p class="warn">Ähnlicher Eintrag bereits im Adressbuch:</p>
      {#each offerSave.dups as c}
        <div class="dup">
          <span>{c.display_name} – {c.street}, {c.postcode} {c.city}</span>
          <button class="link" onclick={() => useExisting(c)}>Diesen verwenden</button>
        </div>
      {/each}
    {/if}
    {#if tpl}
      <label class="check mt"><input type="checkbox" checked={offerSave.contact.preferred_template_id === tpl.id} onchange={(e) => (offerSave.contact.preferred_template_id = e.target.checked ? tpl.id : null)} /> Vorlage „{tpl.name}“ für diesen Empfänger merken</label>
    {/if}
    {#snippet footer()}
      <button onclick={() => (offerSave = null)}>Nicht speichern</button>
      <button class="primary" onclick={saveRecipient}>{offerSave.dups.length ? "Trotzdem neu anlegen" : "Übernehmen"}</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .letter { display: grid; grid-template-columns: minmax(380px, 1fr) minmax(380px, 1fr); height: 100%; }
  .form { overflow: auto; padding: 1.25rem; border-right: 1px solid var(--line); }
  .form h3:first-of-type { margin-top: .5rem; }
  .mt { margin-top: .6rem; }
  .form :global(.subject) { font-weight: 600; }
  .row { display: flex; gap: 1.25rem; flex-wrap: wrap; }
  .duplex { margin: 0; white-space: nowrap; }
  .rhead { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
  .seg { display: inline-flex; border: 1px solid var(--line); border-radius: 99px; overflow: hidden; margin-top: .6rem; }
  .seg button { border: 0; border-radius: 0; padding: .2rem .75rem; font-size: .85rem; background: transparent; }
  .seg button.on { background: var(--accent); color: var(--accent-fg); }
  .pv { display: flex; align-items: center; gap: .4rem; margin-top: .5rem; }
  .pv select { width: auto; flex: 1; padding: .2rem .4rem; }
  .pv .link { font-size: 1.1rem; padding: 0 .3rem; }
  .tiles { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; margin-bottom: .25rem; }
  .tile { border-radius: 99px; padding: .3rem .85rem; }
  .tile.on { background: var(--accent); border-color: var(--accent); color: var(--accent-fg); }
  .edit { margin-left: .4rem; }
  .resolved { color: var(--muted); margin-top: .15rem; white-space: pre-line; overflow: hidden; text-overflow: ellipsis; }
  textarea[readonly], input[readonly] { background: var(--soft); color: var(--muted); }
  .plain { color: var(--fg); }
  .dup { display: flex; justify-content: space-between; gap: 1rem; font-size: .9rem; padding: .3rem 0; }
  @media (max-width: 900px) {
    .letter { grid-template-columns: 1fr; height: auto; }
    .letter :global(.preview) { height: 80vh; }
  }
</style>
