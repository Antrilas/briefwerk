<script>
  import { onMount } from "svelte";
  import { api } from "../lib/api.js";
  import { euro, validUntil, stampRefundable, addressLines, stampState, stampFree } from "../lib/postage.js";
  import { freshDraft } from "../lib/letter.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import BuyStamp from "../components/BuyStamp.svelte";

  let info = $state(null); // { enabled, daily_limit_cents, spent_today_cents }
  let stamps = $state([]);
  let loading = $state(true);
  let balance = $state("");
  let buying = $state(false);
  let onlyFree = $state(false);

  async function load() {
    try {
      info = await api.get("postage");
      stamps = (await api.get("postage/stamps")).stamps;
    } catch (e) {
      toastError(e);
    } finally {
      loading = false;
    }
  }
  onMount(load);

  async function checkBalance() {
    try {
      balance = euro((await api.get("postage/balance")).balance_cents);
    } catch (e) {
      toastError(e);
    }
  }

  function bought(st) {
    buying = false;
    toast(`Marke gekauft: ${st.product_name} für ${euro(st.price_cents)}`);
    load();
  }

  async function refund(st) {
    if (!st.refund_status && !confirm(`Erstattung der Marke ${st.voucher_id} (${euro(st.price_cents)}) bei der Post beantragen?\n\nDie Marke darf danach nicht mehr verwendet werden – ein schon gedrucktes Blatt vernichten.`)) return;
    try {
      const r = await api.post(`postage/stamps/${st.id}/refund`);
      toast(r.refund_status === "refunded" ? "Die Post hat die Marke erstattet" : r.refund_status === "rejected" ? "Die Post hat die Erstattung abgelehnt" : "Erstattung beantragt – Status später erneut abfragen");
      load();
    } catch (e) {
      toastError(e);
    }
  }

  // neuer Brief mit dieser Marke: Empfänger kommt von der Marke
  async function newLetter(st) {
    try {
      const rec = await api.post("letters", { draft: freshDraft(), kind: "", subject: "", recipient: [] });
      await api.put(`letters/${rec.id}/stamp`, { stamp_id: st.id });
      location.hash = `#/brief/${rec.id}`;
    } catch (e) {
      toastError(e);
    }
  }

  const when = (iso) => new Date(iso).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" });
  const shown = $derived(onlyFree ? stamps.filter(stampFree) : stamps);
</script>

<div class="page">
  <div class="toolbar">
    <h1 style="margin:0">Marken</h1>
    <label class="check small"><input type="checkbox" bind:checked={onlyFree} /> nur freie</label>
    <span style="flex:1"></span>
    {#if info?.enabled}
      <span class="small muted">Heute {euro(info.spent_today_cents)} von {euro(info.daily_limit_cents)} · Guthaben {#if balance}{balance}{:else}<button class="link" onclick={checkBalance}>abfragen</button>{/if}</span>
      <button class="primary" onclick={() => (buying = true)}>Marke kaufen …</button>
    {/if}
  </div>
  {#if info && !info.enabled}
    <p class="muted small">Porto ist ausgeschaltet. Einschalten mit <code>BRIEFWERK_PORTO=on</code> und den Zugangsdaten (siehe README). Gekaufte Marken bleiben hier sichtbar.</p>
  {/if}
  <p class="muted small">Eine Marke gehört zu einem Empfänger. „Frei“ heißt: gekauft, keinem Brief zugeordnet und noch nicht ausgegeben – sie lässt sich im Brief beim Empfänger zuordnen oder hier mit „Neuer Brief“ verwenden. Ausgegeben ist sie, sobald ein PDF mit ihr heruntergeladen wurde.</p>

  {#if !loading && shown.length === 0}
    <div class="empty card">{onlyFree ? "Keine freie Marke." : "Noch keine Marke gekauft."}</div>
  {:else}
    <table class="list">
      <thead><tr><th>Gekauft</th><th>Produkt</th><th>Empfänger</th><th>Sendungsnummer</th><th>Brief</th><th>Stand</th><th></th></tr></thead>
      <tbody>
        {#each shown as st (st.id)}
          <tr class="plain">
            <td class="nowrap">{when(st.created_at)}<div class="small muted">gültig bis {validUntil(st.created_at)}</div></td>
            <td>{st.product_name}<div class="small muted">{euro(st.price_cents)}</div></td>
            <td class="small">{addressLines(st.receiver).join(", ")}</td>
            <td><code class="small">{st.voucher_id}</code></td>
            <td class="nowrap">{#if st.letter_id}<a href="#/brief/{st.letter_id}">Nr. {st.letter_id}</a>{:else}<span class="muted">–</span>{/if}</td>
            <td><span class="tag" class:free={stampFree(st)}>{stampState(st)}</span>
              {#each st.prints as p}<div class="small" class:warn={p.reprint}>{p.reprint ? "Nachdruck" : "ausgegeben"} {when(p.printed_at)}</div>{/each}
            </td>
            <td class="nowrap actions">
              {#if stampFree(st)}<button onclick={() => newLetter(st)}>Neuer Brief</button>{/if}
              {#if info?.enabled && (st.refund_status === "open" || stampRefundable(st))}
                <button onclick={() => refund(st)}>{st.refund_status === "open" ? "Status abfragen" : "Erstatten"}</button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>

{#if buying}
  <BuyStamp onclose={() => (buying = false)} onbought={bought} />
{/if}

<style>
  .nowrap { white-space: nowrap; }
  .tag.free { color: var(--ok, #1a7f37); }
  .actions button { font-size: .8rem; padding: .2rem .55rem; }
  tr.plain { cursor: default; }
</style>
