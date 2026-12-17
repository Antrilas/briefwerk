<script>
  import { onMount } from "svelte";
  import { api, uploadImage } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import Modal from "../components/Modal.svelte";

  let senders = $state([]);
  let editing = $state(null);
  let footerText = $state(["", "", "", ""]);
  let saving = $state(false);
  let postageOn = $state(false);
  let postageProblems = $state([]);

  const empty = () => ({
    label: "", name: "", tagline: "", return_line: "", footer: [], contact_person: "", phone: "",
    email: "", website: "", logo_image_id: null, signature_image_id: null, signature_name: "",
    signature_title: "", signature_company: "", is_default: false,
    postage_address: emptyPostal(),
  });
  const emptyPostal = () => ({ name: "", additional_name: "", street: "", extra: "", postcode: "", city: "", country: "DEU" });

  async function load() {
    try {
      senders = await api.get("senders");
    } catch (e) {
      toastError(e);
    }
  }
  onMount(() => {
    load();
    api.get("version").then((v) => (postageOn = !!v.postage)).catch(() => {});
  });

  // Anschrift für die Internetmarke gegen die Grenzen der Post prüfen
  $effect(() => {
    const a = editing && postageOn ? $state.snapshot(editing.postage_address) : null;
    if (!a || !Object.entries(a).some(([k, v]) => k !== "country" && v)) return void (postageProblems = []);
    api.post("postage/check", { sender: a }).then((r) => (postageProblems = r.problems)).catch(() => {});
  });

  function fillPostal() {
    const a = editing.postage_address;
    a.name ||= editing.name;
    // Zeile unter dem Namen, z. B. "Musterweg 12 · 12345 Musterstadt"
    const parts = editing.tagline.split(/\s*[·|,]\s*/).filter(Boolean);
    const zip = parts.findIndex((p) => /^\d{5}\s/.test(p));
    if (zip > 0) {
      a.street ||= parts[zip - 1];
      a.postcode ||= parts[zip].slice(0, 5);
      a.city ||= parts[zip].slice(6).trim();
    }
  }

  function open(p) {
    editing = structuredClone($state.snapshot(p ?? empty()));
    editing.postage_address = { ...emptyPostal(), ...(editing.postage_address ?? {}) };
    if (!editing.postage_address.country) editing.postage_address.country = "DEU";
    footerText = [0, 1, 2, 3].map((i) => (editing.footer[i] ?? []).join("\n"));
  }

  function suggestReturnLine() {
    const parts = [editing.name, ...editing.tagline.split(/\s*[·|,]\s*/)].filter(Boolean);
    editing.return_line = parts.join(" · ");
  }

  async function pick(kind, e) {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    try {
      editing[kind] = await uploadImage(file);
    } catch (err) {
      toastError(err);
    }
  }

  async function save() {
    saving = true;
    try {
      const p = $state.snapshot(editing);
      p.footer = footerText.map((t) => t.split("\n").map((l) => l.trim()).filter(Boolean)).filter((c) => c.length);
      if (p.id) await api.put(`senders/${p.id}`, p);
      else await api.post("senders", p);
      toast("Absender gespeichert");
      editing = null;
      load();
    } catch (e) {
      toastError(e);
    } finally {
      saving = false;
    }
  }

  async function remove() {
    if (!confirm(`Absender „${editing.label}“ löschen?`)) return;
    try {
      await api.del(`senders/${editing.id}`);
      editing = null;
      load();
    } catch (e) {
      toastError(e);
    }
  }

  async function makeDefault(p, e) {
    e.stopPropagation();
    try {
      await api.post(`senders/${p.id}/default`);
      load();
    } catch (err) {
      toastError(err);
    }
  }
</script>

<div class="page">
  <div class="toolbar">
    <h1 style="margin:0">Absender</h1>
    <span style="flex:1"></span>
    <button class="primary" onclick={() => open()}>+ Neuer Absender</button>
  </div>

  {#if senders.length === 0}
    <div class="empty card">
      Noch kein Absender angelegt. Ein Absender enthält Briefkopf, Rücksendeangabe, Fußzeile und Unterschrift.
    </div>
  {:else}
    <div class="cards">
      {#each senders as p (p.id)}
        <div class="card sender" role="button" tabindex="0" onclick={() => open(p)} onkeydown={(e) => e.key === "Enter" && open(p)}>
          <div class="head">
            <strong>{p.label}</strong>
            {#if p.is_default}<span class="tag active">Standard</span>{/if}
          </div>
          <div class="name">{p.name}</div>
          <div class="muted small">{p.tagline}</div>
          <div class="imgs">
            {#if p.logo_image_id}<img src="api/images/{p.logo_image_id}" alt="Logo" />{/if}
            {#if p.signature_image_id}<img src="api/images/{p.signature_image_id}" alt="Unterschrift" />{/if}
          </div>
          {#if !p.is_default}
            <button class="link small" onclick={(e) => makeDefault(p, e)}>Als Standard setzen</button>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

{#if editing}
  <Modal title={editing.id ? "Absender bearbeiten" : "Neuer Absender"} onclose={() => (editing = null)} wide>
    <div class="grid g2">
      <div>
        <label for="s-label">Bezeichnung des Profils</label>
        <input id="s-label" bind:value={editing.label} placeholder="Privat, Firma, Verein …" />
      </div>
      <label class="check" style="align-self:end"><input type="checkbox" bind:checked={editing.is_default} /> Standard-Absender</label>
    </div>

    <h3>Briefkopf</h3>
    <div class="grid g2">
      <div>
        <label for="s-name">Name</label>
        <input id="s-name" bind:value={editing.name} />
      </div>
      <div>
        <label for="s-tag">Zeile unter dem Namen</label>
        <input id="s-tag" bind:value={editing.tagline} placeholder="Musterweg 12 · 12345 Musterstadt" />
      </div>
      <div class="full">
        <label for="s-ret">Rücksendeangabe (kleine Zeile über der Anschrift)</label>
        <div class="row">
          <input id="s-ret" bind:value={editing.return_line} />
          <button type="button" onclick={suggestReturnLine}>Vorschlag</button>
        </div>
      </div>
      <div>
        <span class="lbl">Logo (PNG, JPEG oder SVG)</span>
        <div class="img-pick">
          {#if editing.logo_image_id}<img src="api/images/{editing.logo_image_id}" alt="Logo" />{/if}
          <label class="button">{editing.logo_image_id ? "Ersetzen" : "Hochladen"}<input type="file" accept="image/png,image/jpeg,image/svg+xml" hidden onchange={(e) => pick("logo_image_id", e)} /></label>
          {#if editing.logo_image_id}<button type="button" class="link" onclick={() => (editing.logo_image_id = null)}>Entfernen</button>{/if}
        </div>
      </div>
    </div>

    {#if postageOn}
      <h3>Anschrift für die Internetmarke</h3>
      <p class="muted small">Die Post druckt daraus die Rücksendeangabe über der Marke. Grenzen der Post: Name 50, Firma 40, Straße 50, Zusatz 60, Ort 40 Zeichen.
        <button type="button" class="link" onclick={fillPostal}>Aus dem Briefkopf übernehmen</button></p>
      <div class="grid g3">
        <div><label for="s-pn">Name</label><input id="s-pn" maxlength="50" bind:value={editing.postage_address.name} /></div>
        <div><label for="s-pa">Firma (optional)</label><input id="s-pa" maxlength="40" bind:value={editing.postage_address.additional_name} /></div>
        <div><label for="s-ps">Straße und Hausnummer</label><input id="s-ps" maxlength="50" bind:value={editing.postage_address.street} /></div>
        <div><label for="s-pe">Adresszusatz (optional)</label><input id="s-pe" maxlength="60" bind:value={editing.postage_address.extra} /></div>
        <div><label for="s-pz">PLZ</label><input id="s-pz" bind:value={editing.postage_address.postcode} /></div>
        <div><label for="s-pc">Ort</label><input id="s-pc" maxlength="40" bind:value={editing.postage_address.city} /></div>
        <div><label for="s-pl">Land (ISO-3, z. B. DEU)</label><input id="s-pl" maxlength="3" bind:value={editing.postage_address.country} /></div>
      </div>
      {#each postageProblems as p}<p class="err small">{p}</p>{/each}
    {/if}

    <h3>Kontaktdaten für den Infoblock</h3>
    <div class="grid g4">
      <div><label for="s-cp">Ansprechpartner</label><input id="s-cp" bind:value={editing.contact_person} /></div>
      <div><label for="s-ph">Telefon</label><input id="s-ph" bind:value={editing.phone} /></div>
      <div><label for="s-em">E-Mail</label><input id="s-em" bind:value={editing.email} /></div>
      <div><label for="s-web">Web</label><input id="s-web" bind:value={editing.website} /></div>
    </div>

    <h3>Fußzeile (bis zu 4 Spalten, eine Angabe pro Zeile)</h3>
    <div class="grid g4">
      {#each footerText as _, i}
        <textarea rows="4" bind:value={footerText[i]} aria-label="Fußzeile Spalte {i + 1}"></textarea>
      {/each}
    </div>

    <h3>Unterschrift</h3>
    <div class="grid g3">
      <div><label for="s-sn">Name</label><input id="s-sn" bind:value={editing.signature_name} /></div>
      <div><label for="s-st">Funktion</label><input id="s-st" bind:value={editing.signature_title} placeholder="Geschäftsführerin" /></div>
      <div><label for="s-sc">Firma (über der Unterschrift)</label><input id="s-sc" bind:value={editing.signature_company} /></div>
      <div class="full">
        <span class="lbl">Unterschrift als Bild (optional, am besten PNG mit transparentem Hintergrund)</span>
        <div class="img-pick">
          {#if editing.signature_image_id}<img src="api/images/{editing.signature_image_id}" alt="Unterschrift" />{/if}
          <label class="button">{editing.signature_image_id ? "Ersetzen" : "Hochladen"}<input type="file" accept="image/png,image/jpeg,image/svg+xml" hidden onchange={(e) => pick("signature_image_id", e)} /></label>
          {#if editing.signature_image_id}<button type="button" class="link" onclick={() => (editing.signature_image_id = null)}>Entfernen</button>{/if}
        </div>
      </div>
    </div>

    {#snippet footer()}
      {#if editing.id}<button class="danger" onclick={remove}>Löschen</button>{/if}
      <span style="flex:1"></span>
      <button onclick={() => (editing = null)}>Abbrechen</button>
      <button class="primary" disabled={saving} onclick={save}>Speichern</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 1rem; }
  .sender { display: flex; flex-direction: column; align-items: flex-start; gap: .25rem; text-align: left; cursor: pointer; font-size: .95rem; white-space: normal; }
  .sender:hover { border-color: var(--accent); }
  .head { display: flex; gap: .5rem; align-items: center; width: 100%; justify-content: space-between; }
  .name { font-size: 1.05rem; }
  .imgs { display: flex; gap: .75rem; margin: .4rem 0; }
  .imgs img { max-height: 36px; max-width: 120px; }
  .link { color: var(--accent); cursor: pointer; }
  .row { display: flex; gap: .5rem; }
  .lbl { display: block; font-size: .8rem; color: var(--muted); margin-bottom: .2rem; }
  .img-pick { display: flex; gap: .75rem; align-items: center; }
  .img-pick img { max-height: 48px; max-width: 160px; background: #fff; border: 1px solid var(--line); border-radius: 4px; padding: 2px; }
  .img-pick label.button { margin: 0; font-size: .9rem; color: var(--fg); }
</style>
