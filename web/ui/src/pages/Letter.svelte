<script>
  import { onMount } from "svelte";
  import { api, createSeries, download, debounce, downloadVersion, confirmReprint } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import {
    freshDraft, migrateDraft, applyTemplate, buildLetter, missingFields, fieldLabel,
    letterVars, expand, hasPlaceholder, seriesRecipients, letterSummary, draftFromLetter, takeLegacyDraft,
  } from "../lib/letter.js";
  import SeriesPicker from "../components/SeriesPicker.svelte";
  import RecipientPicker from "../components/RecipientPicker.svelte";
  import Modal from "../components/Modal.svelte";
  import MarkdownEditor from "../components/MarkdownEditor.svelte";
  import PdfPreview from "../components/PdfPreview.svelte";
  import BuyStamp from "../components/BuyStamp.svelte";
  import { euro, validUntil, stampState, stampFree, addressLines, refundLabel } from "../lib/postage.js";

  // #/brief/<id>: gespeicherter Brief; #/brief: neuer Brief (gespeichert ab der ersten Änderung)
  let letterId = $state(Number(location.hash.match(/^#\/brief\/(\d+)/)?.[1]) || null);
  let rec = $state(null); // Brief vom Server: Fassungen, Marke, Versand
  let senders = $state([]);
  let templates = $state([]);
  let specs = $state([]);
  let placeholderDocs = $state([]);
  let d = $state(freshDraft());
  let ready = $state(false);
  let notFound = $state(false);
  let baseline = ""; // zuletzt gespeicherter Entwurf (JSON)
  let saving = $state(false);
  let saveError = $state("");
  let busy = $state(false); // Erzeugen / Herunterladen läuft
  let offerSave = $state(null); // { contact, dups }
  let manualPreview = $state(null);
  let previewIdx = $state(0); // Serienbrief: Vorschau für diesen Empfänger
  let paperlessOn = $state(false); // Paperless-Anbindung eingeschaltet (BRIEFWERK_PAPERLESS)
  let postageOn = $state(false); // Porto per Internetmarke eingeschaltet (BRIEFWERK_PORTO)
  let buying = $state(false); // Kaufdialog offen
  let attach = $state(null); // Auswahl einer freien Marke: { stamps }

  const tpl = $derived(templates.find((t) => t.id === d.templateId) ?? null);
  const sender = $derived(senders.find((s) => s.id === d.senderId));
  const spec = $derived(Object.fromEntries(specs.map((s) => [s.key, s])));
  const stamp = $derived(rec?.stamp ?? null);

  onMount(async () => {
    api.get("version").then((v) => {
      paperlessOn = !!v.paperless;
      postageOn = !!v.postage;
    }).catch(() => {});
    let fresh = true;
    try {
      [senders, templates, { fields: specs, placeholders: placeholderDocs }] = await Promise.all([
        api.get("senders"), api.get("templates"), api.get("templates/fields"),
      ]);
      if (letterId) {
        try {
          rec = await api.get(`letters/${letterId}`);
        } catch (e) {
          notFound = true;
          throw e;
        }
        if (rec.draft) {
          d = migrateDraft(rec.draft);
        } else if (rec.latest_archive_id) {
          // ältere Briefe: nur die Briefdaten der Fassung
          d = draftFromLetter((await api.get(`archive/${rec.latest_archive_id}`)).letter);
        }
        fresh = false;
      } else {
        const legacy = takeLegacyDraft();
        if (legacy) {
          d = legacy;
          fresh = false;
          baseline = "-"; // aus dem Browser übernommen: gleich speichern
        }
      }
      if (!templates.find((t) => t.id === d.templateId)) {
        // neuer Entwurf oder Vorlage gelöscht: Standardvorlage (die erste)
        applyTemplate(d, templates[0], null);
      }
      if (!senders.find((s) => s.id === d.senderId)) {
        d.senderId = (senders.find((s) => s.is_default) ?? senders[0])?.id ?? null;
      }
      // Serienbrief: Kontakte neu laden (Änderungen im Adressbuch, gelöschte fallen weg)
      if (d.seriesContacts?.length) {
        const list = await Promise.all(d.seriesContacts.map((c) => api.get(`contacts/${c.id}`).catch(() => null)));
        d.seriesContacts = list.filter(Boolean);
      }
      // Empfänger aus älteren Entwürfen: Platzhalterwerte nachladen
      const r = d.recipient;
      if (r?.fromBook && r.contact.id && !r.contact.placeholders) {
        api.get(`contacts/${r.contact.id}`).then((c) => (d.recipient = { contact: c, fromBook: true })).catch(() => {});
      }
    } catch (e) {
      toastError(e);
    }
    if (baseline !== "-") baseline = fresh || letterId ? JSON.stringify($state.snapshot(d)) : "";
    ready = true;
  });

  // Speichern: laufend, kurz nach jeder Änderung; ein neuer Brief erst ab der ersten Änderung
  let chain = Promise.resolve();
  async function save(force = false) {
    const json = JSON.stringify($state.snapshot(d));
    if (!ready || notFound || (json === baseline && !(force && !letterId))) return;
    saving = true;
    try {
      const body = letterSummary($state.snapshot(d), tpl, recipientView);
      if (!letterId) {
        rec = await api.post("letters", body);
        letterId = rec.id;
        history.replaceState(null, "", `#/brief/${rec.id}`);
      } else {
        const r = await api.put(`letters/${letterId}`, body);
        if (rec) rec.updated_at = r.updated_at;
      }
      baseline = json;
      saveError = "";
    } catch (e) {
      saveError = e.message;
    } finally {
      saving = false;
    }
  }
  const queueSave = (force = false) => (chain = chain.then(() => save(force)));
  const autosave = debounce(() => queueSave(), 700);
  $effect(() => {
    const json = JSON.stringify($state.snapshot(d));
    if (ready && json !== baseline) autosave();
  });
  // vor Kauf, Erzeugen usw.: Stand sicher speichern
  const flush = () => queueSave(true);
  onMount(() => {
    const leave = (e) => {
      if (ready && JSON.stringify($state.snapshot(d)) !== baseline) {
        queueSave();
        e.preventDefault();
      }
    };
    addEventListener("beforeunload", leave);
    return () => {
      removeEventListener("beforeunload", leave);
      queueSave(); // beim Seitenwechsel innerhalb der App
    };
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
  const letter = $derived(ready && sender ? buildLetter($state.snapshot(d), tpl, sender, recipientView, !!stamp) : null);

  // Stand des Briefes
  const when = (iso) => new Date(iso).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" });
  const day = (iso) => new Date(iso).toLocaleDateString("de-DE");
  const changedSincePDF = $derived(!!rec?.last_pdf_at && new Date(rec.updated_at) - new Date(rec.last_pdf_at) > 3000);
  const stampProblem = $derived(stamp?.refund_status ? `Die Marke ist ${refundLabel[stamp.refund_status]} – nicht mehr verwenden; Marke lösen.` : "");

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
    if (!confirm(`Serienbrief an ${n} Empfänger erzeugen? Jeder Empfänger bekommt einen eigenen Brief in der Briefliste; dieser Entwurf entfällt danach.`)) return;
    busy = true;
    try {
      await flush();
      const contacts = $state.snapshot(d.seriesContacts);
      const { blob, filename, warnings, count, paperless, seriesId } = await createSeries(letter, seriesRecipients(contacts), $state.snapshot(d), d.mode, d.seriesOutput, !!d.duplex, paperlessOn && !!d.paperless, letterId);
      download(blob, filename);
      toast(`Serienbrief mit ${count} Briefen erzeugt` + (paperless ? `; ${paperless} gehen an Paperless` : "") + (warnings.length ? "\n" + warnings.slice(0, 5).join("\n") + (warnings.length > 5 ? `\n… und ${warnings.length - 5} weitere Hinweise` : "") : ""));
      Promise.all(contacts.map((c) => api.post(`contacts/${c.id}/used`))).catch(() => {});
      baseline = JSON.stringify($state.snapshot(d)); // Entwurf ist gelöscht: nicht erneut speichern
      notFound = true;
      location.hash = `#/briefe/serie/${seriesId}`;
    } catch (e) {
      toastError(e);
    } finally {
      busy = false;
    }
  }

  // PDF erzeugen: neue Fassung, unveränderlich gespeichert
  async function generate() {
    if (d.series) return doSeries();
    busy = true;
    try {
      await flush();
      if (!letterId) throw new Error(saveError || "Brief konnte nicht gespeichert werden");
      const r = await api.post(`letters/${letterId}/pdf`, {
        letter, draft: $state.snapshot(d), mode: d.mode, paperless: paperlessOn && !!d.paperless,
      });
      rec = r.letter;
      baseline = JSON.stringify($state.snapshot(d));
      toast(`${sheet ? "Adressblatt" : "PDF"} erzeugt (Fassung ${rec.versions})` + (r.paperless ? ", geht an Paperless" : "") + " – jetzt herunterladen." + (r.warnings.length ? "\n" + r.warnings.join("\n") : ""));
      const rc = d.recipient;
      if (rc?.fromBook && rc.contact.id) {
        api.post(`contacts/${rc.contact.id}/used`).catch(() => {});
      } else if (rc && manualPreview) {
        const c = $state.snapshot(rc.contact);
        const dups = await api.post("contacts/duplicates", c);
        offerSave = { contact: { ...c, preferred_template_id: null }, dups };
      }
    } catch (e) {
      toastError(e);
    } finally {
      busy = false;
    }
  }

  async function downloadLatest() {
    busy = true;
    try {
      const r = await downloadVersion(rec.latest_archive_id, confirmReprint);
      if (r) download(r.blob, r.filename);
      rec = await api.get(`letters/${letterId}`);
    } catch (e) {
      toastError(e);
    } finally {
      busy = false;
    }
  }

  async function setSent(sent) {
    try {
      const r = await api.post(`letters/${letterId}/sent`, { sent });
      rec.sent_at = r.sent_at;
    } catch (e) {
      toastError(e);
    }
  }

  // Marke: kaufen, freie zuordnen, lösen. Der Server setzt dabei den Empfänger.
  async function reload() {
    rec = await api.get(`letters/${letterId}`);
    if (rec.draft) {
      d = migrateDraft(rec.draft);
      baseline = JSON.stringify($state.snapshot(d));
    }
  }

  async function openBuy() {
    await flush();
    if (!letterId) return toastError(new Error(saveError || "Brief konnte nicht gespeichert werden"));
    buying = true;
  }

  async function bought(st) {
    buying = false;
    toast(`Marke gekauft: ${st.product_name} für ${euro(st.price_cents)}`);
    try {
      await reload();
    } catch (e) {
      toastError(e);
    }
  }

  async function openAttach() {
    try {
      const all = (await api.get("postage/stamps")).stamps;
      attach = { stamps: all.filter(stampFree) };
    } catch (e) {
      toastError(e);
    }
  }

  async function attachStamp(st) {
    const now = (recipientView?.address_lines ?? []).join("\n");
    const next = addressLines(st.receiver).join("\n");
    if (d.recipient && !confirm(`Der Empfänger des Briefes wird durch den der Marke ersetzt:\n\n${next}\n\nBisher:\n${now || "(keiner)"}`)) return;
    try {
      await flush();
      if (!letterId) throw new Error(saveError || "Brief konnte nicht gespeichert werden");
      await api.put(`letters/${letterId}/stamp`, { stamp_id: st.id });
      attach = null;
      await reload();
      toast("Marke zugeordnet");
    } catch (e) {
      toastError(e);
    }
  }

  async function detachStamp() {
    const printed = stamp.prints?.length;
    if (!confirm(printed
      ? "Marke vom Brief lösen? Sie wurde schon ausgegeben und kann keinem anderen Brief mehr zugeordnet werden – nur noch erstattet."
      : "Marke vom Brief lösen? Sie bleibt gekauft und kann unter „Marken“ einem anderen Brief zugeordnet oder erstattet werden. Danach lässt sich der Empfänger wieder ändern.")) return;
    try {
      await api.del(`letters/${letterId}/stamp`);
      await reload();
    } catch (e) {
      toastError(e);
    }
  }

  async function saveRecipient() {
    try {
      const saved = await api.post("contacts", offerSave.contact);
      await api.post(`contacts/${saved.id}/used`);
      if (!stamp) d.recipient = { contact: saved, fromBook: true };
      toast("Empfänger ins Adressbuch übernommen");
    } catch (e) {
      toastError(e);
    }
    offerSave = null;
  }

  function useExisting(c) {
    if (!stamp) d.recipient = { contact: c, fromBook: true };
    api.post(`contacts/${c.id}/used`).catch(() => {});
    offerSave = null;
  }

  async function newLetter() {
    await flush();
    if (location.hash === "#/brief" || location.hash === "#/brief/") location.reload();
    else location.hash = "#/brief";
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
      <h1 style="margin:0">{letterId ? `Brief Nr. ${letterId}` : "Neuer Brief"}</h1>
      <span class="small muted">{saving ? "speichert …" : saveError ? "" : letterId ? "gespeichert" : ""}</span>
      <span style="flex:1"></span>
      <a class="button" href="#/briefe">Briefliste</a>
      <button onclick={newLetter}>Neuer Brief</button>
    </div>
    {#if notFound}
      <p class="err">Diesen Brief gibt es nicht (mehr). <a href="#/briefe">Zur Briefliste</a></p>
    {/if}
    {#if saveError}<p class="err small">Nicht gespeichert: {saveError}</p>{/if}
    {#if rec && !d.series}
      <div class="status card small">
        {#if rec.versions}
          <span>PDF: {rec.versions === 1 ? "1 Fassung" : `${rec.versions} Fassungen`}, zuletzt {when(rec.last_pdf_at)}</span>
          <span>· {rec.downloads ? `${rec.downloads}× heruntergeladen, zuletzt ${when(rec.last_download_at)}` : "noch nicht heruntergeladen"}</span>
          {#if changedSincePDF}<span class="warn">· seit dem letzten PDF geändert</span>{/if}
          <span style="flex:1"></span>
          {#if rec.sent_at}
            <span class="tag ok">verschickt {day(rec.sent_at)}</span><button class="link" onclick={() => setSent(false)}>zurücknehmen</button>
          {:else}
            <button onclick={() => setSent(true)}>Als verschickt markieren</button>
          {/if}
        {:else}
          <span class="muted">Entwurf – noch kein PDF erzeugt.</span>
        {/if}
      </div>
    {/if}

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
        <button role="radio" aria-checked={d.series} class:on={d.series} disabled={!!stamp} title={stamp ? "Ein Brief mit Internetmarke kann kein Serienbrief sein" : ""} onclick={() => { d.series = true; d.sheet = false; }}>Serienbrief</button>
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
    {:else if stamp}
      <div class="card stamp">
        <div class="address" title="So druckt die Post die Anschrift auf die Marke">{addressLines(stamp.receiver).join("\n")}</div>
        <div class="stamp-info">
          <div><strong>{stamp.product_name}</strong> · {euro(stamp.price_cents)} <span class="tag">{stampState(stamp)}</span></div>
          <div class="small">Gekauft {when(stamp.created_at)} · gültig bis {validUntil(stamp.created_at)}</div>
          <div class="small">Sendungsnummer <code>{stamp.voucher_id}</code></div>
          {#if stampProblem}<p class="err small">{stampProblem}</p>{/if}
          <div class="stamp-actions">
            <button onclick={detachStamp}>Marke lösen</button>
            <a class="small" href="#/marken">Alle Marken</a>
          </div>
        </div>
      </div>
      <p class="muted small">Der Empfänger gehört zur Internetmarke; zum Ändern die Marke lösen. In der Vorschau steht ein Platzhalter, im erzeugten PDF die Marke in Originalgröße.</p>
    {:else}
      <RecipientPicker bind:recipient={d.recipient} onchange={onRecipientChange} />
      {#if postageOn}
        <div class="stamp-actions" title="Die Post druckt Rücksendeangabe, Marke und Anschrift als einen Block; er ersetzt das Anschriftfeld (Fensterumschlag).">
          <button disabled={!d.recipient || !sender} title={!d.recipient ? "Erst den Empfänger wählen" : ""} onclick={openBuy}>Marke kaufen …</button>
          <button onclick={openAttach}>Gekaufte Marke zuordnen …</button>
        </div>
      {/if}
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
      {#if d.series}
        <button class="primary" disabled={missing.length > 0 || busy} title={missing.length ? "Es fehlt: " + missing.join(", ") : ""} onclick={doSeries}>Serienbrief erzeugen ({d.seriesContacts.length})</button>
      {:else}
        <button class:primary={!rec?.versions || changedSincePDF} disabled={missing.length > 0 || busy || !!stampProblem || notFound} title={missing.length ? "Es fehlt: " + missing.join(", ") : "Neue Fassung erzeugen und speichern"} onclick={generate}>PDF erzeugen</button>
        <button class:primary={!!rec?.versions && !changedSincePDF} disabled={!rec?.latest_archive_id || busy} title={rec?.latest_archive_id ? "Neueste Fassung herunterladen" : "Erst ein PDF erzeugen"} onclick={downloadLatest}>Herunterladen</button>
      {/if}
    {/snippet}
  </PdfPreview>
</div>

{#if buying}
  <BuyStamp contact={$state.snapshot(d.recipient?.fromBook ? d.recipient.contact : (manualPreview ?? d.recipient?.contact))} senderId={d.senderId} {letterId} onclose={() => (buying = false)} onbought={bought} />
{/if}

{#if attach}
  <Modal title="Gekaufte Marke zuordnen" onclose={() => (attach = null)}>
    {#each attach.stamps as st (st.id)}
      <div class="dup">
        <span><strong>{st.product_name}</strong> · {euro(st.price_cents)} · gekauft {day(st.created_at)}<br /><span class="small">{addressLines(st.receiver).join(", ")}</span></span>
        <button onclick={() => attachStamp(st)}>Zuordnen</button>
      </div>
    {:else}
      <p class="muted">Keine freie Marke vorhanden. Marken kaufen Sie hier im Brief oder unter <a href="#/marken">Marken</a>.</p>
    {/each}
    <p class="muted small">Der Brief übernimmt den Empfänger der Marke.</p>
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
  .dup { display: flex; justify-content: space-between; align-items: center; gap: 1rem; font-size: .9rem; padding: .4rem 0; border-bottom: 1px solid var(--line); }
  .status { display: flex; flex-wrap: wrap; gap: .35rem; align-items: center; padding: .5rem .75rem; margin-bottom: .5rem; }
  .stamp { display: flex; flex-wrap: wrap; gap: .75rem 1.5rem; padding: .6rem .8rem; }
  .stamp .address { flex: 1 1 170px; }
  .stamp-info { flex: 2 1 240px; }
  .stamp-actions { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem 1rem; margin-top: .6rem; }
  .tag.ok { color: var(--ok, #1a7f37); }
  .err { color: var(--err); }
  .seg button:disabled { opacity: .45; }
  @media (max-width: 900px) {
    .letter { grid-template-columns: 1fr; height: auto; }
    .letter :global(.preview) { height: 80vh; }
  }
</style>
