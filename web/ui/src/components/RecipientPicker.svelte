<script>
  // Empfängerauswahl: Suche im Adressbuch oder neuen Empfänger eingeben.
  import { api, debounce } from "../lib/api.js";
  import ContactFields from "./ContactFields.svelte";

  // recipient: { contact: {...}, fromBook: bool }
  let { recipient = $bindable(), onchange } = $props();
  let query = $state("");
  let results = $state([]);
  let open = $state(false);
  let active = $state(0);
  // Ein aus dem Entwurf wiederhergestellter, nicht gespeicherter Empfänger
  // wird direkt im Eingabemodus angezeigt.
  let manual = $state(!!recipient && !recipient.fromBook);

  const search = debounce(async () => {
    try {
      results = await api.get("contacts?limit=8&q=" + encodeURIComponent(query));
      active = 0;
    } catch {
      results = [];
    }
  }, 150);

  function choose(c) {
    recipient = { contact: structuredClone($state.snapshot(c)), fromBook: true };
    manual = false;
    open = false;
    query = "";
    onchange?.();
  }

  function startManual() {
    recipient = {
      fromBook: false,
      contact: { salutation: "", title: "", first_name: "", last_name: "", company: "", department: "",
        address_extra: "", street: "", postcode: "", city: "", country: "" },
    };
    manual = true;
    open = false;
  }

  function clear() {
    recipient = null;
    manual = false;
    onchange?.();
  }

  function onkey(e) {
    if (!open || !results.length) return;
    if (e.key === "ArrowDown") { active = (active + 1) % results.length; e.preventDefault(); }
    if (e.key === "ArrowUp") { active = (active - 1 + results.length) % results.length; e.preventDefault(); }
    if (e.key === "Enter") { choose(results[active]); e.preventDefault(); }
    if (e.key === "Escape") open = false;
  }
</script>

{#if recipient && !manual}
  <div class="chosen card">
    <div class="address">{recipient.contact.address_lines?.join("\n")}</div>
    <div class="actions">
      {#if recipient.fromBook}<span class="tag">aus Adressbuch</span>{/if}
      <button class="link small" onclick={() => { manual = true; recipient.fromBook = false; recipient.contact.id = undefined; }}>Anpassen</button>
      <button class="link small" onclick={clear}>Anderer Empfänger</button>
    </div>
  </div>
{:else if manual && recipient}
  <div class="card">
    <ContactFields bind:contact={recipient.contact} showExtras={false} />
    <div class="actions">
      <span class="muted small">Neue Empfänger werden nach dem Herunterladen zum Übernehmen ins Adressbuch angeboten.</span>
      <button class="link small" onclick={clear}>Abbrechen</button>
    </div>
  </div>
{:else}
  <div class="search">
    <input
      type="search"
      placeholder="Empfänger suchen (Name, Firma, Ort …)"
      bind:value={query}
      oninput={() => { open = true; search(); }}
      onfocus={() => { open = true; search(); }}
      onblur={() => setTimeout(() => (open = false), 150)}
      onkeydown={onkey}
      aria-label="Empfänger suchen"
    />
    {#if open}
      <ul class="results card">
        {#each results as c, i (c.id)}
          <li>
            <button class:active={i === active} onmousedown={() => choose(c)}>
              <strong>{c.display_name}</strong>
              <span class="muted small">{[c.street, [c.postcode, c.city].join(" ")].filter((s) => s.trim()).join(", ")}</span>
            </button>
          </li>
        {:else}
          <li class="muted small none">{query ? "Kein Treffer im Adressbuch" : "Adressbuch ist leer"}</li>
        {/each}
      </ul>
    {/if}
    <button class="link small new" onclick={startManual}>+ Neuen Empfänger eingeben</button>
  </div>
{/if}

<style>
  .search { position: relative; }
  .results { position: absolute; z-index: 20; left: 0; right: 0; top: 2.5rem; margin: 0; padding: .25rem; list-style: none; max-height: 320px; overflow: auto; box-shadow: 0 8px 24px rgb(0 0 0 / .12); }
  .results button { display: flex; flex-direction: column; align-items: flex-start; width: 100%; border: 0; background: none; padding: .4rem .6rem; white-space: normal; text-align: left; }
  .results button.active, .results button:hover { background: var(--soft); }
  .none { padding: .5rem .6rem; }
  .new { margin-top: .4rem; }
  .chosen { display: flex; justify-content: space-between; gap: 1rem; }
  .actions { display: flex; gap: .75rem; align-items: center; justify-content: flex-end; margin-top: .5rem; flex-wrap: wrap; }
  .chosen .actions { flex-direction: column; align-items: flex-end; margin: 0; }
</style>
