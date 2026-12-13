<script>
  import { onMount } from "svelte";
  import { api, createLetter, download, debounce } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import {
    DRAFT_KEY, freshDraft, migrateDraft, applyTemplate, buildLetter, missingFields, fieldLabel,
    letterVars, expand, hasPlaceholder,
  } from "../lib/letter.js";
  import RecipientPicker from "../components/RecipientPicker.svelte";
  import Modal from "../components/Modal.svelte";
  import MarkdownEditor from "../components/MarkdownEditor.svelte";
  import PdfPreview from "../components/PdfPreview.svelte";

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

  const tpl = $derived(templates.find((t) => t.id === d.templateId) ?? null);
  const sender = $derived(senders.find((s) => s.id === d.senderId));
  const spec = $derived(Object.fromEntries(specs.map((s) => [s.key, s])));

  onMount(async () => {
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

  const recipientView = $derived(d.recipient?.fromBook ? d.recipient.contact : manualPreview);
  const vars = $derived(letterVars(sender, recipientView));
  const missing = $derived(
    ready ? missingFields(d, tpl, specs, { sender, recipient: d.recipient }) : ["…"],
  );
  // Für die Vorschau reichen Absender, Empfänger und Betreff
  const previewMissing = $derived(missing.filter((m) => ["Absender", "Empfänger", fieldLabel(tpl, spec.subject ?? { label: "Betreff" })].includes(m)));
  const letter = $derived(ready && sender ? buildLetter($state.snapshot(d), tpl, sender, recipientView) : null);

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

  async function doDownload() {
    downloading = true;
    try {
      const r = d.recipient;
      const contactId = r?.fromBook ? (r.contact.id ?? null) : null;
      const { blob, filename, warnings, archiveId } = await createLetter(letter, $state.snapshot(d), d.mode, contactId);
      download(blob, filename);
      const what = { flat: "PDF (flach)", source: "PDF mit Quelldaten", both: "Beide PDFs (ZIP)" }[d.mode];
      toast(`${what} erzeugt und im Archiv abgelegt (Nr. ${archiveId})` + (warnings.length ? "\n" + warnings.join("\n") : ""));
      if (r?.fromBook && r.contact.id) {
        api.post(`contacts/${r.contact.id}/used`).catch(() => {});
      } else if (r && manualPreview) {
        const c = $state.snapshot(r.contact);
        const dups = await api.post("contacts/duplicates", c);
        offerSave = { contact: { ...c, preferred_template_id: null }, dups };
      }
    } catch (e) {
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
      <label for={id}>{label(key)}</label>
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

    <h3>Empfänger</h3>
    <RecipientPicker bind:recipient={d.recipient} onchange={onRecipientChange} />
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

    <h3>Layout</h3>
    <div class="row">
      <label class="check"><input type="radio" bind:group={d.form} value="B" /> DIN 5008 Form B</label>
      <label class="check"><input type="radio" bind:group={d.form} value="A" /> Form A</label>
      <label class="check"><input type="checkbox" bind:checked={d.marks} /> Falz- und Lochmarken</label>
    </div>
    <p class="muted small">* Pflichtfeld der Vorlage. Platzhalter wie <code>{"{{empfaenger.anrede}}"}</code> werden beim Erzeugen ersetzt.</p>
  </section>

  <PdfPreview {letter} missing={previewMissing} hint="Absender, Empfänger und Betreff angeben – dann erscheint hier der Brief.">
    {#snippet toolbar()}
      <select bind:value={d.mode} aria-label="Ausgabe-Modus">
        <option value="flat">Flach (Versand)</option>
        <option value="source">Mit Quelldaten (Archiv)</option>
        <option value="both">Beide (ZIP)</option>
      </select>
      <button class="primary" disabled={missing.length > 0 || downloading} title={missing.length ? "Es fehlt: " + missing.join(", ") : ""} onclick={doDownload}>{d.mode === "both" ? "ZIP herunterladen" : "PDF herunterladen"}</button>
    {/snippet}
  </PdfPreview>
</div>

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
  .tiles { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; margin-bottom: .25rem; }
  .tile { border-radius: 99px; padding: .3rem .85rem; }
  .tile.on { background: var(--accent); border-color: var(--accent); color: var(--accent-fg); }
  .edit { margin-left: .4rem; }
  .resolved { color: var(--muted); margin-top: .15rem; white-space: pre-line; overflow: hidden; text-overflow: ellipsis; }
  textarea[readonly], input[readonly] { background: var(--soft); color: var(--muted); }
  .dup { display: flex; justify-content: space-between; gap: 1rem; font-size: .9rem; padding: .3rem 0; }
  @media (max-width: 900px) {
    .letter { grid-template-columns: 1fr; height: auto; }
    .letter :global(.preview) { height: 80vh; }
  }
</style>
