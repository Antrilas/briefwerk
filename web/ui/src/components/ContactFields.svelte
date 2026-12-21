<script>
  // Eingabefelder für einen Kontakt mit Live-Vorschau der DIN-Anschrift.
  import { api, debounce } from "../lib/api.js";

  let { contact = $bindable(), showExtras = true } = $props();

  // PLZ-Hinweis (nur Warnung, keine Sperre): Deutschland 5 Ziffern, Polen 00-000
  const land = $derived((contact.country ?? "").trim().toLowerCase());
  const domestic = $derived(["", "de", "deu", "d", "deutschland", "germany", "bundesrepublik deutschland"].includes(land));
  const poland = $derived(["pl", "pol", "polen", "poland", "polska"].includes(land));
  const zip = $derived((contact.postcode ?? "").trim());
  const zipHint = $derived(
    !zip ? "" :
    domestic && !/^\d{5}$/.test(zip) ? "Deutsche Postleitzahlen haben 5 Ziffern." :
    poland && /^\d{5}$/.test(zip) ? "pl-fix" :
    poland && !/^\d{2}-\d{3}$/.test(zip) ? "Polnische Postleitzahlen haben die Form 00-950." : ""
  );
  const fixPolish = () => (contact.postcode = zip.slice(0, 2) + "-" + zip.slice(2));
  let preview = $state(null);
  let tagText = $state((contact.tags ?? []).join(", "));
  let fieldRows = $state(Object.entries(contact.fields ?? {}).map(([k, v]) => ({ k, v })));

  const refresh = debounce(async (c) => {
    try {
      preview = await api.post("contacts/preview", c);
    } catch {
      preview = null;
    }
  }, 250);

  $effect(() => {
    refresh($state.snapshot(contact));
  });

  $effect(() => {
    contact.tags = tagText.split(",").map((t) => t.trim()).filter(Boolean);
  });

  $effect(() => {
    contact.fields = Object.fromEntries(fieldRows.filter((r) => r.k.trim()).map((r) => [r.k.trim(), r.v]));
  });
</script>

<div class="cq"><div class="wrap">
  <div class="grid g4 fields">
    <div>
      <label for="cf-sal">Anrede</label>
      <select id="cf-sal" bind:value={contact.salutation}>
        <option value="">–</option>
        <option value="frau">Frau</option>
        <option value="herr">Herr</option>
        <option value="familie">Familie</option>
        <option value="paar">Herr und Frau</option>
        <option value="divers">divers / neutral</option>
      </select>
    </div>
    <div>
      <label for="cf-title">Titel</label>
      <input id="cf-title" bind:value={contact.title} placeholder="Dr." />
    </div>
    <div>
      <label for="cf-first">Vorname</label>
      <input id="cf-first" bind:value={contact.first_name} placeholder={contact.salutation === "familie" || contact.salutation === "paar" ? "meist leer" : ""} />
    </div>
    <div>
      <label for="cf-last">Nachname</label>
      <input id="cf-last" bind:value={contact.last_name} />
    </div>
    <div class="span2">
      <label for="cf-company">Firma / Behörde</label>
      <input id="cf-company" bind:value={contact.company} />
    </div>
    <div class="span2">
      <label for="cf-dept">Abteilung</label>
      <input id="cf-dept" bind:value={contact.department} />
    </div>
    <div class="span2">
      <label for="cf-street">Straße und Hausnummer</label>
      <input id="cf-street" bind:value={contact.street} />
    </div>
    <div class="span2">
      <label for="cf-extra">Adresszusatz / Postfach</label>
      <input id="cf-extra" bind:value={contact.address_extra} placeholder="c/o …, Postfach …" />
    </div>
    <div>
      <label for="cf-zip">PLZ</label>
      <input id="cf-zip" bind:value={contact.postcode} inputmode={domestic ? "numeric" : "text"} aria-describedby="cf-zip-hint" />
      {#if zipHint === "pl-fix"}
        <div id="cf-zip-hint" class="zip-hint small">Polnische PLZ schreibt man 00-950. <button type="button" class="link" onclick={fixPolish}>In {zip.slice(0, 2)}-{zip.slice(2)} ändern</button></div>
      {:else if zipHint}
        <div id="cf-zip-hint" class="zip-hint small">{zipHint}</div>
      {/if}
    </div>
    <div class="span2">
      <label for="cf-city">Ort</label>
      <input id="cf-city" bind:value={contact.city} />
    </div>
    <div>
      <label for="cf-country">Land</label>
      <input id="cf-country" bind:value={contact.country} placeholder="Deutschland" />
    </div>
    {#if showExtras}
      <div class="span2">
        <label for="cf-mail">E-Mail</label>
        <input id="cf-mail" type="email" bind:value={contact.email} />
      </div>
      <div class="span2">
        <label for="cf-phone">Telefon</label>
        <input id="cf-phone" bind:value={contact.phone} />
      </div>
      <div class="full">
        <label for="cf-tags">Tags (kommagetrennt)</label>
        <input id="cf-tags" bind:value={tagText} placeholder="Kunde, Behörde, Familie" />
      </div>
      <div class="full">
        <label for="cf-fields">Eigene Felder (z. B. Kundennummer – später als Platzhalter nutzbar)</label>
        {#each fieldRows as row, i}
          <div class="fieldrow">
            <input bind:value={row.k} placeholder="Name" aria-label="Feldname" />
            <input bind:value={row.v} placeholder="Wert" aria-label="Feldwert" />
            <button type="button" class="link" onclick={() => fieldRows.splice(i, 1)} aria-label="Feld entfernen">✕</button>
          </div>
        {/each}
        <button type="button" class="link small" id="cf-fields" onclick={() => fieldRows.push({ k: "", v: "" })}>+ Feld hinzufügen</button>
      </div>
      <div class="full">
        <label for="cf-notes">Notizen</label>
        <textarea id="cf-notes" rows="2" bind:value={contact.notes}></textarea>
      </div>
    {/if}
  </div>

  <aside class="card preview">
    <h3>Anschrift im Brief</h3>
    {#if preview}
      <div class="address">{preview.contact.address_lines.join("\n") || "–"}</div>
      <h3>Anrede</h3>
      <div>{preview.contact.letter_salutation}</div>
      {#if !preview.valid}
        <p class="error">{preview.error}</p>
      {/if}
    {:else}
      <div class="muted">…</div>
    {/if}
  </aside>
</div></div>

<style>
  .zip-hint { color: var(--warn, #b26b00); margin-top: .2rem; }
  /* Layout richtet sich nach der verfügbaren Breite (Dialog oder schmales Formular) */
  .cq { container-type: inline-size; }
  .wrap { display: grid; grid-template-columns: 1fr 220px; gap: 1rem; align-items: start; }
  .preview { position: sticky; top: 0; font-size: .9rem; }
  .preview h3:first-child { margin-top: 0; }
  .fieldrow { display: grid; grid-template-columns: 1fr 1fr auto; gap: .4rem; margin-bottom: .35rem; }
  @container (max-width: 680px) {
    .wrap { grid-template-columns: 1fr; }
    .preview { position: static; }
  }
  @container (max-width: 460px) {
    .fields { grid-template-columns: 1fr 1fr; }
    .fields :global(.span2) { grid-column: 1 / -1; }
  }
</style>
