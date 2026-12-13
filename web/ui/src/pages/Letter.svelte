<script>
  import { onMount, onDestroy } from "svelte";
  import { api, renderLetter, download, debounce } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import RecipientPicker from "../components/RecipientPicker.svelte";
  import Modal from "../components/Modal.svelte";

  const DRAFT_KEY = "briefwerk.entwurf";
  const today = () => new Date().toISOString().slice(0, 10);

  const fresh = () => ({
    senderId: null,
    recipient: null, // { contact, fromBook }
    notes: "",
    yourRef: "",
    yourMessage: "",
    ourRef: "",
    date: today(),
    subject: "",
    salutation: "",
    salutationTouched: false,
    body: "",
    closing: "Mit freundlichen Grüßen",
    enclosures: "",
    form: "B",
    marks: true,
  });

  function loadDraft() {
    try {
      const saved = JSON.parse(localStorage.getItem(DRAFT_KEY) || "null");
      if (saved) return { ...fresh(), ...saved };
    } catch {}
    return fresh();
  }

  let senders = $state([]);
  let d = $state(loadDraft());
  let mode = $state("flat");
  let previewURL = $state("");
  let previewError = $state("");
  let previewBusy = $state(false);
  let downloading = $state(false);
  let offerSave = $state(null); // { contact, dups }
  let manualPreview = $state(null);

  const sender = $derived(senders.find((s) => s.id === d.senderId));
  const missing = $derived(
    [!sender && "Absender", !d.recipient && "Empfänger", !d.subject.trim() && "Betreff"].filter(Boolean),
  );

  onMount(async () => {
    try {
      senders = await api.get("senders");
      if (!senders.find((s) => s.id === d.senderId)) {
        d.senderId = (senders.find((s) => s.is_default) ?? senders[0])?.id ?? null;
      }
    } catch (e) {
      toastError(e);
    }
  });

  let rawURL = "";
  onDestroy(() => rawURL && URL.revokeObjectURL(rawURL));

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

  // Anrede vorschlagen, solange sie nicht von Hand geändert wurde
  $effect(() => {
    if (!d.salutationTouched) d.salutation = recipientView?.letter_salutation ?? "Sehr geehrte Damen und Herren,";
  });

  function lines(text) {
    return text.split("\n").map((l) => l.trim()).filter(Boolean);
  }

  function germanDate(iso) {
    const [y, m, day] = (iso || today()).split("-");
    return `${day}.${m}.${y}`;
  }

  function buildLetter() {
    const s = sender;
    const info = [
      { label: "Ihr Zeichen", value: d.yourRef },
      { label: "Ihre Nachricht vom", value: d.yourMessage },
      { label: "Unser Zeichen", value: d.ourRef },
      { label: "Ansprechpartner", value: s.contact_person },
      { label: "Telefon", value: s.phone },
      { label: "E-Mail", value: s.email },
      { label: "Web", value: s.website },
    ].filter((i) => i.value?.trim());
    return {
      layout: { form: d.form, marks: d.marks },
      sender: {
        name: s.name,
        tagline: s.tagline,
        "return-line": s.return_line,
        footer: s.footer,
        ...(s.logo_image_id ? { "logo-image": s.logo_image_id } : {}),
      },
      recipient: { notes: lines(d.notes), lines: recipientView?.address_lines ?? [] },
      info,
      date: germanDate(d.date),
      subject: d.subject,
      salutation: d.salutation,
      body: d.body,
      closing: d.closing,
      signature: {
        company: s.signature_company,
        name: s.signature_name,
        title: s.signature_title,
        ...(s.signature_image_id ? { "image-id": s.signature_image_id } : {}),
      },
      enclosures: lines(d.enclosures),
      copies: [],
    };
  }

  // Vorschau: neu rendern, kurz nachdem sich etwas geändert hat
  const refreshPreview = debounce(async () => {
    if (missing.length) return;
    previewBusy = true;
    try {
      const { blob } = await renderLetter(buildLetter(), "flat");
      if (rawURL) URL.revokeObjectURL(rawURL);
      rawURL = URL.createObjectURL(blob);
      previewURL = rawURL + "#toolbar=0&navpanes=0&view=FitH";
      previewError = "";
    } catch (e) {
      previewError = e.message;
    } finally {
      previewBusy = false;
    }
  }, 700);

  $effect(() => {
    // Abhängigkeiten registrieren
    JSON.stringify($state.snapshot(d));
    recipientView;
    sender;
    refreshPreview();
  });

  async function doDownload() {
    downloading = true;
    try {
      const { blob, filename } = await renderLetter(buildLetter(), mode);
      download(blob, filename);
      toast(mode === "flat" ? "PDF (flach) erzeugt" : "PDF mit Quelldaten erzeugt");
      const r = d.recipient;
      if (r?.fromBook && r.contact.id) {
        api.post(`contacts/${r.contact.id}/used`).catch(() => {});
      } else if (r && manualPreview) {
        const c = $state.snapshot(r.contact);
        const dups = await api.post("contacts/duplicates", c);
        offerSave = { contact: c, dups };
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
    const keep = { senderId: d.senderId, form: d.form, marks: d.marks };
    d = { ...fresh(), ...keep };
  }
</script>

<div class="letter">
  <section class="form">
    <div class="toolbar">
      <h1 style="margin:0">Brief</h1>
      <span style="flex:1"></span>
      <button onclick={newLetter}>Neuer Brief</button>
    </div>

    <h3>Absender</h3>
    {#if senders.length}
      <select bind:value={d.senderId} aria-label="Absender">
        {#each senders as s}
          <option value={s.id}>{s.label} – {s.name}</option>
        {/each}
      </select>
    {:else}
      <p class="warn">Noch kein Absender angelegt. <a href="#/absender">Absender anlegen</a></p>
    {/if}

    <h3>Empfänger</h3>
    <RecipientPicker bind:recipient={d.recipient} onchange={() => (d.salutationTouched = false)} />
    <div class="mt">
      <label for="l-notes">Vermerk (z. B. Einschreiben, Persönlich) – eine Angabe pro Zeile</label>
      <textarea id="l-notes" rows="1" bind:value={d.notes}></textarea>
    </div>

    <h3>Bezugszeichen und Datum</h3>
    <div class="grid g4">
      <div><label for="l-yr">Ihr Zeichen</label><input id="l-yr" bind:value={d.yourRef} /></div>
      <div><label for="l-ym">Ihre Nachricht vom</label><input id="l-ym" bind:value={d.yourMessage} placeholder="TT.MM.JJJJ" /></div>
      <div><label for="l-or">Unser Zeichen</label><input id="l-or" bind:value={d.ourRef} /></div>
      <div><label for="l-date">Datum</label><input id="l-date" type="date" bind:value={d.date} /></div>
    </div>

    <h3>Inhalt</h3>
    <div class="grid">
      <div><label for="l-subj">Betreff</label><input id="l-subj" bind:value={d.subject} class="subject" /></div>
      <div>
        <label for="l-sal">Anrede</label>
        <input id="l-sal" bind:value={d.salutation} oninput={() => (d.salutationTouched = true)} />
      </div>
      <div>
        <label for="l-body">Text (Markdown: **fett**, *kursiv*, - Liste, | Tabelle |, &lt;pagebreak&gt;)</label>
        <textarea id="l-body" class="mono" rows="16" bind:value={d.body}></textarea>
      </div>
      <div class="grid g2">
        <div><label for="l-close">Grußformel</label><input id="l-close" bind:value={d.closing} /></div>
        <div><label for="l-enc">Anlagen (eine pro Zeile)</label><textarea id="l-enc" rows="2" bind:value={d.enclosures}></textarea></div>
      </div>
    </div>

    <h3>Layout</h3>
    <div class="row">
      <label class="check"><input type="radio" bind:group={d.form} value="B" /> DIN 5008 Form B</label>
      <label class="check"><input type="radio" bind:group={d.form} value="A" /> Form A</label>
      <label class="check"><input type="checkbox" bind:checked={d.marks} /> Falz- und Lochmarken</label>
    </div>
  </section>

  <section class="preview">
    <div class="pbar">
      <span class="muted small">
        {#if missing.length}Für die Vorschau fehlt: {missing.join(", ")}{:else if previewBusy}Aktualisiere …{:else}Vorschau{/if}
      </span>
      <span style="flex:1"></span>
      <select bind:value={mode} aria-label="Ausgabe-Modus">
        <option value="flat">Flach (Versand)</option>
        <option value="source">Mit Quelldaten (Archiv)</option>
      </select>
      <button class="primary" disabled={missing.length > 0 || downloading} onclick={doDownload}>PDF herunterladen</button>
    </div>
    {#if previewError}<pre class="error perr">{previewError}</pre>{/if}
    {#if previewURL && !missing.length}
      <iframe title="PDF-Vorschau" src={previewURL}></iframe>
    {:else}
      <div class="placeholder">
        <div>
          <p><strong>Vorschau</strong></p>
          <p class="muted small">Absender, Empfänger und Betreff angeben – dann erscheint hier der Brief.</p>
        </div>
      </div>
    {/if}
  </section>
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
  .subject { font-weight: 600; }
  .row { display: flex; gap: 1.25rem; flex-wrap: wrap; }
  .preview { display: flex; flex-direction: column; min-height: 0; background: var(--soft); }
  .pbar { display: flex; gap: .5rem; align-items: center; padding: .6rem 1rem; border-bottom: 1px solid var(--line); background: var(--panel); }
  .pbar select { width: auto; }
  iframe { flex: 1; width: 100%; border: 0; background: #888; }
  .placeholder { flex: 1; display: grid; place-items: center; text-align: center; padding: 2rem; }
  .perr { margin: .5rem 1rem; }
  .dup { display: flex; justify-content: space-between; gap: 1rem; font-size: .9rem; padding: .3rem 0; }
  @media (max-width: 900px) {
    .letter { grid-template-columns: 1fr; height: auto; }
    .preview { height: 80vh; }
  }
</style>
