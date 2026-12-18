<script>
  // Internetmarke kaufen: Produkt wählen, Anschriften prüfen, Preis bestätigen.
  // Ohne festen Empfänger bzw. Absender werden sie hier gewählt (Seite Marken).
  import { onMount } from "svelte";
  import { api, debounce } from "../lib/api.js";
  import { toastError } from "../lib/toast.svelte.js";
  import { euro, limits, liabilityHint, addressLines } from "../lib/postage.js";
  import Modal from "./Modal.svelte";
  import RecipientPicker from "./RecipientPicker.svelte";

  // contact: Empfänger (Kontakt); senderId: Absenderprofil; letterId: gleich zuordnen
  let { contact = null, senderId = null, letterId = null, onclose, onbought } = $props();

  let senders = $state([]);
  let chosenSender = $state(null);
  let recipient = $state(null); // nur ohne festen Empfänger
  let manualView = $state(null);
  let products = $state([]);
  let productsError = $state("");
  let code = $state(null);
  let check = $state(null); // { receiver, problems, warnings }
  let info = $state(null);
  let balance = $state(null);
  let balanceError = $state("");
  let buying = $state(false);

  const sender = $derived(senders.find((s) => s.id === chosenSender) ?? null);
  const target = $derived(contact ?? (recipient ? (recipient.fromBook ? recipient.contact : manualView ?? recipient.contact) : null));
  const international = $derived(!!check?.receiver && check.receiver.country !== "DEU");
  const offered = $derived(products.filter((p) => p.transport === (international ? "international" : "national")).sort((a, b) => a.price_cents - b.price_cents));
  const product = $derived(offered.find((p) => p.code === code) ?? null);
  const problems = $derived([
    ...(target ? [] : ["Empfänger fehlt"]),
    ...(sender ? [] : ["Absender fehlt"]),
    ...(check?.problems ?? []),
    ...(product ? [] : ["Produkt wählen"]),
  ]);

  onMount(async () => {
    api.get("postage/products").then((r) => (products = r.products)).catch((e) => (productsError = e.message));
    api.get("postage").then((i) => (info = i)).catch(() => {});
    api.get("postage/balance").then((b) => (balance = b.balance_cents)).catch((e) => (balanceError = e.message));
    try {
      senders = await api.get("senders");
      chosenSender = senderId;
      if (!senders.find((s) => s.id === chosenSender)) chosenSender = (senders.find((s) => s.is_default) ?? senders[0])?.id ?? null;
    } catch (e) {
      toastError(e);
    }
  });

  // eingegebener Empfänger: Anschrift wie im Brief berechnen
  const preview = debounce(async (c) => {
    try {
      manualView = (await api.post("contacts/preview", c)).contact;
    } catch {
      manualView = null;
    }
  }, 250);
  $effect(() => {
    if (recipient && !recipient.fromBook) preview($state.snapshot(recipient.contact));
  });

  const runCheck = debounce(async (c, s) => {
    try {
      check = await api.post("postage/check", { contact: c, sender: s });
    } catch (e) {
      check = { problems: [e.message] };
    }
  }, 250);
  $effect(() => {
    if (!target || !sender) {
      check = null;
      return;
    }
    runCheck($state.snapshot(target), $state.snapshot(sender.postage_address ?? {}));
  });

  async function buy() {
    buying = true;
    try {
      const st = await api.post("postage/stamps", {
        product_code: product.code, price_cents: product.price_cents, sender_id: sender.id,
        contact: $state.snapshot(target), letter_id: letterId,
      });
      onbought?.(st);
    } catch (e) {
      toastError(e);
    } finally {
      buying = false;
    }
  }
</script>

<Modal title="Internetmarke kaufen" {onclose}>
  {#if senderId === null}
    <label for="b-sender">Absender</label>
    <select id="b-sender" bind:value={chosenSender}>
      {#each senders as s (s.id)}<option value={s.id}>{s.label} – {s.name}</option>{/each}
    </select>
  {/if}
  {#if contact === null}
    <h3>Empfänger</h3>
    <RecipientPicker bind:recipient />
  {/if}

  <label for="b-product" class="mt">Produkt ({international ? "Ausland" : "Inland"})</label>
  {#if productsError}<p class="err small">Produkte der Post nicht abrufbar: {productsError}</p>{/if}
  <select id="b-product" bind:value={code}>
    <option value={null}>– Produkt wählen –</option>
    {#each offered as p (p.code)}<option value={p.code}>{p.name} – {euro(p.price_cents)}</option>{/each}
  </select>
  {#if product}<p class="muted small">{limits(product) ? "Bis " + limits(product) + ". " : ""}{liabilityHint(product)}</p>{/if}

  {#if check?.receiver}
    <div class="lbl mt">An die Post geht</div>
    <div class="address card">{addressLines(check.receiver).join("\n")}</div>
  {/if}
  {#each check?.warnings ?? [] as w}<p class="warn small">{w}</p>{/each}
  {#each check?.problems ?? [] as p}
    <p class="err small">{p}{#if p.startsWith("Absender")} – <a href="#/absender" onclick={onclose}>Absender bearbeiten</a>{/if}</p>
  {/each}

  <p class="small muted">
    {#if balance !== null}Guthaben der Portokasse: {euro(balance)}.{:else if balanceError}Guthaben nicht abrufbar: {balanceError}.{:else}Guthaben wird abgefragt …{/if}
    {#if info?.enabled}Heute gekauft: {euro(info.spent_today_cents)} von {euro(info.daily_limit_cents)} Tageslimit.{/if}
  </p>
  <p class="small">Die Post druckt Rücksendeangabe, Marke und Anschrift als einen Block; Briefwerk setzt ihn unverändert ins Anschriftfeld (Fensterumschlag). Jede Marke darf nur einmal verwendet werden. Erstatten lässt sie sich innerhalb von 14 Tagen unter „Marken“; ob erstattet wird, entscheidet die Post.</p>
  {#if product && balance !== null && balance < product.price_cents}
    <p class="err small">Das Guthaben reicht nicht – bitte die Portokasse aufladen.</p>
  {/if}

  {#snippet footer()}
    <button onclick={onclose}>Abbrechen</button>
    <button class="primary" disabled={problems.length > 0 || buying} title={problems.join(", ")} onclick={buy}>
      {product ? `Für ${euro(product.price_cents)} kaufen` : "Kaufen"}
    </button>
  {/snippet}
</Modal>

<style>
  .mt { margin-top: .6rem; }
  .lbl { font-size: .75rem; color: var(--muted); text-transform: uppercase; letter-spacing: .05em; }
  .err { color: var(--err); }
</style>
