<script>
  import { onMount } from "svelte";
  import { api, debounce } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import Modal from "../components/Modal.svelte";
  import ContactFields from "../components/ContactFields.svelte";

  let contacts = $state([]);
  let tags = $state({});
  let q = $state("");
  let tag = $state("");
  let loading = $state(true);
  let editing = $state(null); // Kontakt im Bearbeitungsdialog
  let dups = $state([]);
  let saving = $state(false);
  let fileInput;
  let templates = $state([]);
  let archived = $state(null); // Anzahl archivierter Briefe an den geöffneten Kontakt

  const empty = () => ({
    salutation: "", title: "", first_name: "", last_name: "", company: "", department: "",
    address_extra: "", street: "", postcode: "", city: "", country: "", email: "", phone: "",
    notes: "", tags: [], fields: {}, preferred_template_id: null,
  });

  async function deleteTag() {
    const n = tags[tag];
    if (!confirm(`Alle ${n} Kontakte mit dem Tag „${tag}“ endgültig löschen?\n\nArchivierte Briefe an diese Kontakte bleiben erhalten.`)) return;
    try {
      const { deleted } = await api.del("contacts?tag=" + encodeURIComponent(tag));
      toast(`${deleted} Kontakte gelöscht`);
      tag = "";
      load();
    } catch (e) {
      toastError(e);
    }
  }

  async function load() {
    try {
      const params = new URLSearchParams({ q, tag });
      [contacts, tags] = await Promise.all([api.get("contacts?" + params), api.get("contacts/tags")]);
    } catch (e) {
      toastError(e);
    } finally {
      loading = false;
    }
  }
  const search = debounce(load, 200);
  onMount(() => {
    load();
    api.get("templates").then((t) => (templates = t)).catch(() => {});
    // #/adressbuch/<id> öffnet den Kontakt direkt (Link aus dem Archiv)
    const id = Number(location.hash.match(/adressbuch\/(\d+)/)?.[1]);
    if (id) api.get(`contacts/${id}`).then(open).catch(toastError);
  });

  function open(c) {
    editing = structuredClone($state.snapshot(c ?? empty()));
    dups = [];
    archived = null;
    if (c?.id) {
      api.get(`archive?limit=1&contact=${c.id}`).then((r) => (archived = r.total)).catch(() => {});
    }
  }

  async function save(force = false) {
    saving = true;
    try {
      const c = $state.snapshot(editing);
      if (!c.id && !force) {
        dups = await api.post("contacts/duplicates", c);
        if (dups.length) return;
      }
      if (c.id) await api.put(`contacts/${c.id}`, c);
      else await api.post("contacts", c);
      toast(c.id ? "Kontakt gespeichert" : "Kontakt angelegt");
      editing = null;
      load();
    } catch (e) {
      toastError(e);
    } finally {
      saving = false;
    }
  }

  async function remove() {
    if (!confirm(`„${editing.display_name}“ wirklich löschen?`)) return;
    try {
      await api.del(`contacts/${editing.id}`);
      toast("Kontakt gelöscht");
      editing = null;
      load();
    } catch (e) {
      toastError(e);
    }
  }

  async function importFile(e) {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    const fd = new FormData();
    fd.append("file", file);
    try {
      const r = await api.post("contacts/import", fd);
      let msg = `${r.imported} Kontakte importiert`;
      if (r.duplicates) msg += `, ${r.duplicates} Dubletten übersprungen`;
      if (r.invalid.length) msg += `\n${r.invalid.length} unvollständig:\n` + r.invalid.slice(0, 5).join("\n");
      toast(msg, r.invalid.length ? "error" : "ok", 8000);
      load();
    } catch (e) {
      toastError(e);
    }
  }

  function oneLine(c) {
    return [c.street, [c.postcode, c.city].filter(Boolean).join(" "), c.country].filter(Boolean).join(", ");
  }
</script>

<div class="page">
  <div class="toolbar">
    <h1 style="margin:0">Adressbuch</h1>
    <span class="grow"></span>
    <button onclick={() => fileInput.click()}>Importieren …</button>
    <input bind:this={fileInput} type="file" accept=".vcf,.csv,text/vcard,text/csv" hidden onchange={importFile} />
    <a class="button" href="api/contacts/export?format=vcf&tag={encodeURIComponent(tag)}">Export vCard</a>
    <a class="button" href="api/contacts/export?format=csv&tag={encodeURIComponent(tag)}">Export CSV</a>
    <button class="primary" onclick={() => open()}>+ Neuer Kontakt</button>
  </div>

  <div class="toolbar">
    <input class="grow" type="search" placeholder="Suchen (Name, Firma, Ort, Tag …)" bind:value={q} oninput={search} />
  </div>
  {#if Object.keys(tags).length}
    <div class="tags">
      {#each Object.entries(tags) as [t, n]}
        <button class="tag" class:active={tag === t} onclick={() => { tag = tag === t ? "" : t; load(); }}>{t} <span class="muted">{n}</span></button>
      {/each}
      {#if tag}
        <button class="link small danger-link" onclick={deleteTag}>Alle {tags[tag]} mit Tag „{tag}“ löschen …</button>
      {/if}
    </div>
  {/if}

  {#if loading}
    <p class="muted">Lade …</p>
  {:else if contacts.length === 0}
    <div class="empty card">
      {#if q || tag}Keine Treffer.{:else}Noch keine Kontakte. Lege einen an oder importiere eine vCard- oder CSV-Datei.{/if}
    </div>
  {:else}
    <table class="list">
      <thead><tr><th>Name</th><th>Anschrift</th><th>Tags</th><th title="Verwendet als Empfänger">Briefe</th></tr></thead>
      <tbody>
        {#each contacts as c (c.id)}
          <tr onclick={() => open(c)}>
            <td><strong>{c.display_name}</strong>{#if c.department}<div class="muted small">{c.department}</div>{/if}</td>
            <td class="small">{oneLine(c)}</td>
            <td>{#each c.tags as t}<span class="tag">{t}</span>{/each}</td>
            <td class="muted small">{c.use_count || ""}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    <p class="muted small">{contacts.length} Kontakte · sortiert nach Häufigkeit der Verwendung</p>
  {/if}
</div>

{#if editing}
  <Modal title={editing.id ? "Kontakt bearbeiten" : "Neuer Kontakt"} onclose={() => (editing = null)} wide>
    {#if editing.id && archived !== null}
      <p class="small archived">
        {#if archived}
          <a href="#/archiv/kontakt/{editing.id}" onclick={() => (editing = null)}>{archived === 1 ? "1 Brief" : `${archived} Briefe`} an diesen Kontakt im Archiv anzeigen</a>
        {:else}
          <span class="muted">Noch keine Briefe an diesen Kontakt im Archiv.</span>
        {/if}
      </p>
    {/if}
    <ContactFields bind:contact={editing} />
    {#if templates.length > 1}
      <div class="pref">
        <label for="c-tpl">Bevorzugte Vorlage für Briefe an diesen Kontakt</label>
        <select id="c-tpl" bind:value={editing.preferred_template_id}>
          <option value={null}>– keine –</option>
          {#each templates as t}<option value={t.id}>{t.name}</option>{/each}
        </select>
      </div>
    {/if}
    {#if dups.length}
      <div class="card dupwarn">
        <strong>Ähnlicher Eintrag vorhanden:</strong>
        {#each dups as d}
          <div class="small">{d.display_name} – {oneLine(d)}</div>
        {/each}
      </div>
    {/if}
    {#snippet footer()}
      {#if editing.id}<button class="danger" onclick={remove}>Löschen</button>{/if}
      {#if editing.id}<a class="button" href="#/archiv/kontakt/{editing.id}" onclick={() => (editing = null)}>Briefe im Archiv{archived ? ` (${archived})` : ""}</a>{/if}
      <span style="flex:1"></span>
      <button onclick={() => (editing = null)}>Abbrechen</button>
      {#if dups.length}
        <button class="primary" disabled={saving} onclick={() => save(true)}>Trotzdem anlegen</button>
      {:else}
        <button class="primary" disabled={saving} onclick={() => save()}>Speichern</button>
      {/if}
    {/snippet}
  </Modal>
{/if}

<style>
  .danger-link { color: var(--err); margin-left: auto; }
  .pref { margin-top: .75rem; max-width: 360px; }
  .archived { margin: 0 0 .75rem; }
  .grow { flex: 1; }
  .tags { margin-bottom: 1rem; }
  .tags .tag { cursor: pointer; font: inherit; font-size: .8rem; padding: .15rem .6rem; }
  .dupwarn { margin-top: 1rem; border-color: var(--warn); }
</style>
