<script>
  import { onMount } from "svelte";
  import { api, uploadFile, download } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import { freshDraft, applyTemplate, buildLetter } from "../lib/letter.js";
  import PdfPreview from "../components/PdfPreview.svelte";

  let templates = $state([]);
  let specs = $state([]);
  let placeholders = $state([]);
  let layouts = $state([]);
  let senders = $state([]);
  let editing = $state(null);
  let saving = $state(false);
  let sampleRecipient = $state(null);
  let showHelp = $state(false);

  async function load() {
    try {
      templates = await api.get("templates");
    } catch (e) {
      toastError(e);
    }
  }

  onMount(async () => {
    try {
      const [f, l, s] = await Promise.all([api.get("templates/fields"), api.get("layouts"), api.get("senders")]);
      specs = f.fields;
      placeholders = f.placeholders;
      layouts = l;
      senders = s;
      sampleRecipient = (await api.post("contacts/preview", {
        salutation: "frau", title: "Dr.", first_name: "Anna", last_name: "Beispiel", company: "Muster GmbH",
        street: "Hauptstraße 1", postcode: "54321", city: "Beispielstadt", fields: { Kundennummer: "K-4711" },
      })).contact;
    } catch (e) {
      toastError(e);
    }
    load();
  });

  function blank() {
    return {
      name: "", layout: "din5008", form: "B", marks: true, footer_every_page: false, ref_style: "block",
      output_mode: "flat", paperless: false, sender_id: null, custom_fields: [],
      fields: Object.fromEntries(specs.map((s) => [s.key, { ...s.default, label: "" }])),
    };
  }

  function open(t) {
    editing = structuredClone($state.snapshot(t ?? blank()));
  }

  function duplicate() {
    const copy = structuredClone($state.snapshot(editing));
    delete copy.id;
    copy.name = editing.name + " (Kopie)";
    editing = copy;
  }

  async function save() {
    saving = true;
    try {
      const t = $state.snapshot(editing);
      editing = t.id ? await api.put(`templates/${t.id}`, t) : await api.post("templates", t);
      toast("Vorlage gespeichert");
      load();
    } catch (e) {
      toastError(e);
    } finally {
      saving = false;
    }
  }

  async function remove() {
    if (!confirm(`Vorlage „${editing.name}“ löschen? Bereits erstellte Briefe bleiben unverändert.`)) return;
    try {
      await api.del(`templates/${editing.id}`);
      editing = null;
      load();
    } catch (e) {
      toastError(e);
    }
  }

  async function move(i, dir) {
    const ids = templates.map((t) => t.id);
    const j = i + dir;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j], ids[i]];
    try {
      await api.post("templates/order", ids);
      load();
    } catch (e) {
      toastError(e);
    }
  }

  async function exportAll() {
    try {
      const res = await fetch("api/templates/export");
      const m = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") || "");
      download(await res.blob(), m ? m[1] : "briefwerk-vorlagen.json");
    } catch (e) {
      toastError(e);
    }
  }

  async function importFile(e) {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    try {
      const got = await uploadFile("templates/import", file);
      toast(`${got.length} Vorlage(n) importiert`);
      load();
    } catch (err) {
      toastError(err);
    }
  }

  const senderName = (id) => {
    const s = senders.find((s) => s.id === id) ?? senders.find((s) => s.is_default);
    return s ? s.label : "–";
  };

  // --- Vorschau mit Beispielinhalt -------------------------------------------
  const previewSender = $derived(
    editing ? (senders.find((s) => s.id === editing.sender_id) ?? senders.find((s) => s.is_default) ?? senders[0]) : null,
  );
  const previewLetter = $derived.by(() => {
    if (!editing || !previewSender || !sampleRecipient) return null;
    const d = freshDraft();
    applyTemplate(d, $state.snapshot(editing), null);
    if (!d.fields.subject.trim()) d.fields.subject = "Betreff des Beispielbriefes";
    if (!d.fields.body.trim()) d.fields.body = "hier steht der Text Ihres Briefes. Er kann **fett**, *kursiv*, Listen und Tabellen enthalten.";
    for (const k of ["your_ref", "your_date", "our_ref", "our_date"]) {
      if (!d.fields[k]) d.fields[k] = { your_ref: "AB-123", your_date: "01.12.2026", our_ref: "XY", our_date: "05.12.2026" }[k];
    }
    for (const cf of editing.custom_fields) if (!d.custom[cf.key]) d.custom[cf.key] = cf.default || "…";
    return buildLetter(d, $state.snapshot(editing), previewSender, sampleRecipient);
  });

  function addCustom() {
    editing.custom_fields.push({ key: "", label: "", default: "", required: false });
  }
</script>

{#if !editing}
  <div class="page">
    <div class="toolbar">
      <h1 style="margin:0">Vorlagen</h1>
      <span style="flex:1"></span>
      <label class="button">Importieren<input type="file" accept="application/json,.json" hidden onchange={importFile} /></label>
      <button onclick={exportAll}>Exportieren</button>
      <button class="primary" onclick={() => open()}>+ Neue Vorlage</button>
    </div>
    <p class="muted small">
      Eine Vorlage legt fest, welche Felder ein Brief hat, was darin vorbelegt ist, welcher Absender, welche Form
      und welcher Ausgabe-Modus gilt. Die erste Vorlage ist die Standardvorlage.
    </p>
    <table class="list">
      <thead><tr><th>Name</th><th>Absender</th><th>Layout</th><th>Ausgabe</th><th></th></tr></thead>
      <tbody>
        {#each templates as t, i (t.id)}
          <tr onclick={() => open(t)}>
            <td><strong>{t.name}</strong>{#if i === 0} <span class="tag">Standard</span>{/if}</td>
            <td>{t.sender_id ? senderName(t.sender_id) : "Standard-Absender"}</td>
            <td>Form {t.form} · {t.ref_style === "line" ? "Bezugszeichenzeile" : "Infoblock"}{t.layout !== "din5008" ? ` · ${t.layout}` : ""}</td>
            <td>{({ flat: "Flach", source: "Mit Quelldaten", both: "Beide" })[t.output_mode]}</td>
            <td class="order">
              <button class="link" title="Nach oben" disabled={i === 0} onclick={(e) => { e.stopPropagation(); move(i, -1); }}>▲</button>
              <button class="link" title="Nach unten" disabled={i === templates.length - 1} onclick={(e) => { e.stopPropagation(); move(i, 1); }}>▼</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{:else}
  <div class="split">
    <section class="form">
      <div class="toolbar">
        <button onclick={() => (editing = null)}>← Alle Vorlagen</button>
        <span style="flex:1"></span>
        {#if editing.id}<button onclick={duplicate}>Duplizieren</button>{/if}
        {#if editing.id}<button class="danger" onclick={remove}>Löschen</button>{/if}
        <button class="primary" disabled={saving} onclick={save}>Speichern</button>
      </div>

      <div class="grid g2">
        <div><label for="t-name">Name der Vorlage</label><input id="t-name" bind:value={editing.name} placeholder="Geschäftlich 1" /></div>
        <div>
          <label for="t-sender">Absender</label>
          <select id="t-sender" bind:value={editing.sender_id}>
            <option value={null}>Standard-Absender</option>
            {#each senders as s}<option value={s.id}>{s.label} – {s.name}</option>{/each}
          </select>
        </div>
      </div>

      <h3>Layout und Ausgabe</h3>
      <div class="grid g2">
        <div>
          <label for="t-layout">Layout</label>
          <select id="t-layout" bind:value={editing.layout}>
            {#each layouts as l}<option value={l.name}>{l.builtin ? "DIN 5008 (eingebaut)" : l.name}</option>{/each}
          </select>
        </div>
        <div>
          <label for="t-mode">Standard-Ausgabe</label>
          <select id="t-mode" bind:value={editing.output_mode}>
            <option value="flat">Flach (Versand, ohne eingebettete Daten)</option>
            <option value="source">Mit Quelldaten (Archiv)</option>
            <option value="both">Beide (ZIP mit Versand- und Archiv-PDF)</option>
          </select>
        </div>
        <div class="opts">
          <label class="check"><input type="radio" bind:group={editing.form} value="B" /> Form B</label>
          <label class="check"><input type="radio" bind:group={editing.form} value="A" /> Form A</label>
        </div>
        <div class="opts">
          <label class="check"><input type="radio" bind:group={editing.ref_style} value="block" /> Infoblock</label>
          <label class="check"><input type="radio" bind:group={editing.ref_style} value="line" /> Bezugszeichenzeile</label>
        </div>
        <div class="opts full">
          <label class="check"><input type="checkbox" bind:checked={editing.marks} /> Falz- und Lochmarken</label>
          <label class="check"><input type="checkbox" bind:checked={editing.footer_every_page} /> Fußzeile auf jeder Seite</label>
          <label class="check" title="Nur wirksam, wenn die Paperless-Anbindung eingeschaltet ist (siehe System)"><input type="checkbox" bind:checked={editing.paperless} /> „an Paperless“ vorauswählen</label>
        </div>
      </div>

      <h3>Felder</h3>
      <table class="fields">
        <thead>
          <tr><th>Baustein</th><th title="Im Formular anzeigen">Sichtbar</th><th title="Muss vor dem Herunterladen ausgefüllt sein">Pflicht</th><th title="Standardwert kann im Brief nicht geändert werden">Gesperrt</th><th>Standardwert</th></tr>
        </thead>
        <tbody>
          {#each specs as spec (spec.key)}
            {@const fc = editing.fields[spec.key]}
            <tr class:off={!fc.visible}>
              <td>
                <input class="lbl" bind:value={editing.fields[spec.key].label} placeholder={spec.label} aria-label="Bezeichnung für {spec.label}" title="Eigene Bezeichnung (leer = Standard)" />
              </td>
              <td class="c"><input type="checkbox" bind:checked={editing.fields[spec.key].visible} disabled={spec.key === "subject" || spec.key === "body"} aria-label="{spec.label} sichtbar" /></td>
              {#if spec.key === "contact"}
                <td colspan="3" class="muted small">Ansprechpartner, Telefon, E-Mail und Web aus dem Absender</td>
              {:else}
                <td class="c"><input type="checkbox" bind:checked={editing.fields[spec.key].required} aria-label="{spec.label} Pflicht" /></td>
                <td class="c"><input type="checkbox" bind:checked={editing.fields[spec.key].locked} aria-label="{spec.label} gesperrt" /></td>
                <td>
                  {#if spec.multi}
                    <textarea rows={spec.key === "body" ? 4 : 1} bind:value={editing.fields[spec.key].default} aria-label="Standardwert {spec.label}" class:mono={spec.key === "body"}></textarea>
                  {:else}
                    <input bind:value={editing.fields[spec.key].default} aria-label="Standardwert {spec.label}" />
                  {/if}
                </td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>

      <h3>Eigene Felder {editing.ref_style === "line" ? "in der Bezugszeichenzeile" : "im Infoblock"}</h3>
      {#if editing.custom_fields.length}
        <table class="fields">
          <thead><tr><th>Bezeichnung</th><th>Pflicht</th><th>Standardwert</th><th></th></tr></thead>
          <tbody>
            {#each editing.custom_fields as cf, i}
              <tr>
                <td><input bind:value={cf.label} placeholder="z. B. Kundennummer" aria-label="Bezeichnung" /></td>
                <td class="c"><input type="checkbox" bind:checked={cf.required} aria-label="Pflicht" /></td>
                <td><input bind:value={cf.default} placeholder={"z. B. {{empfaenger.kundennummer}}"} aria-label="Standardwert" /></td>
                <td><button class="link danger" onclick={() => editing.custom_fields.splice(i, 1)} aria-label="Feld entfernen">✕</button></td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
      <button class="mt" onclick={addCustom} disabled={editing.custom_fields.length >= 8}>+ Feld hinzufügen</button>
      {#if editing.ref_style === "line"}
        <p class="muted small">In der Bezugszeichenzeile ist Platz für drei Spalten neben dem Datum; überzählige Angaben entfallen.</p>
      {/if}

      <h3>
        <button class="link" onclick={() => (showHelp = !showHelp)}>{showHelp ? "▾" : "▸"} Platzhalter</button>
      </h3>
      {#if showHelp}
        <p class="muted small">
          Platzhalter funktionieren in allen Standardwerten und im Brief selbst. Sie werden beim Erzeugen des PDFs
          durch die Angaben von Empfänger und Absender ersetzt.
        </p>
        <table class="ph">
          <tbody>
            {#each placeholders as p}
              <tr><td><code>{`{{${p.name}}}`}</code></td><td class="muted small">{p.label}</td></tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </section>
    <PdfPreview
      letter={previewLetter}
      missing={previewSender ? [] : ["Absender (bitte zuerst einen Absender anlegen)"]}
      hint="Vorschau mit Beispielempfänger"
    />
  </div>
{/if}

<style>
  .split { display: grid; grid-template-columns: minmax(420px, 1fr) minmax(380px, 1fr); height: 100%; }
  .form { overflow: auto; padding: 1.25rem; border-right: 1px solid var(--line); }
  .opts { display: flex; gap: 1.25rem; flex-wrap: wrap; align-items: center; }
  .order { white-space: nowrap; text-align: right; }
  .order button { padding: 0 .3rem; }
  table.fields { width: 100%; border-collapse: collapse; }
  table.fields th { text-align: left; font-size: .72rem; color: var(--muted); font-weight: 600; padding: .2rem .3rem; }
  table.fields td { padding: .2rem .3rem; vertical-align: top; }
  table.fields td.c { text-align: center; vertical-align: middle; }
  table.fields tr.off td:not(:nth-child(2)) { opacity: .45; }
  table.fields input.lbl { min-width: 150px; }
  table.fields input, table.fields textarea { padding: .3rem .45rem; font-size: .9rem; }
  .ph td { padding: .1rem .5rem .1rem 0; }
  .ph code { font-size: .82rem; }
  .mt { margin-top: .5rem; }
  h3 .link { font: inherit; text-transform: inherit; letter-spacing: inherit; color: var(--muted); }
  @media (max-width: 1000px) {
    .split { grid-template-columns: 1fr; height: auto; }
    .split :global(.preview) { height: 80vh; }
  }
</style>
