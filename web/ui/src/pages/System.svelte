<script>
  import { onMount } from "svelte";
  import { api } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import { euro, refundLabel } from "../lib/postage.js";

  let info = $state(null);
  let busy = $state(false);
  let postage = $state(null); // { enabled, daily_limit_cents, spent_today_cents }
  let stamps = $state([]);
  let balance = $state(null);

  async function load() {
    try {
      info = await api.get("system");
      postage = await api.get("postage");
      if (postage.enabled) stamps = (await api.get("postage/stamps")).stamps;
    } catch (e) {
      toastError(e);
    }
  }

  async function checkBalance() {
    try {
      balance = euro((await api.get("postage/balance")).balance_cents);
    } catch (e) {
      balance = null;
      toastError(e);
    }
  }
  onMount(load);

  async function backupNow() {
    busy = true;
    try {
      const { name } = await api.post("backups");
      toast(`Backup ${name} angelegt`);
      await load();
    } catch (e) {
      toastError(e);
    } finally {
      busy = false;
    }
  }

  const size = (n) => (n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + " MB" : Math.max(1, Math.round(n / 1024)) + " KB");
  const when = (iso) => new Date(iso).toLocaleString("de-DE", { dateStyle: "medium", timeStyle: "short" });
</script>

<div class="page">
  <h1>System</h1>
  {#if info}
    <div class="grid g2">
      <section class="card">
        <h3>Daten</h3>
        <table class="kv">
          <tbody>
            <tr><td>Kontakte</td><td>{info.stats.contacts}</td></tr>
            <tr><td>Absender</td><td>{info.stats.senders}</td></tr>
            <tr><td>Vorlagen</td><td>{info.stats.templates}</td></tr>
            <tr><td>Archivierte Briefe</td><td>{info.stats.letters} ({size(info.stats.archive_bytes)} PDFs)</td></tr>
            <tr><td>Datenbank</td><td>{size(info.db_size)}</td></tr>
          </tbody>
        </table>
      </section>
      <section class="card">
        <h3>Version</h3>
        <table class="kv">
          <tbody>
            <tr><td>Briefwerk</td><td>{info.version}</td></tr>
            <tr><td>Typst</td><td>{info.typst}</td></tr>
            <tr><td>Datenbank-Schema</td><td>{info.stats.schema_version}</td></tr>
          </tbody>
        </table>
      </section>
    </div>

    <section class="card mt">
      <h3>Paperless</h3>
      {#if info.paperless?.enabled}
        <table class="kv">
          <tbody>
            <tr><td>Status</td><td>eingeschaltet</td></tr>
            <tr><td>Adresse</td><td><code>{info.paperless.url}</code></td></tr>
            <tr><td>Tags (IDs)</td><td>{info.paperless.tags?.length ? info.paperless.tags.join(", ") : "–"}</td></tr>
            <tr><td>Dokumenttyp (ID)</td><td>{info.paperless.document_type || "–"}</td></tr>
          </tbody>
        </table>
        <p class="muted small">Briefe gehen nur an Paperless, wenn beim Erzeugen „an Paperless“ angehakt ist oder sie im Archiv gesendet werden.</p>
      {:else}
        <p class="muted small">
          Ausgeschaltet. Einschalten mit <code>BRIEFWERK_PAPERLESS=on</code>, <code>BRIEFWERK_PAPERLESS_URL</code> und
          <code>BRIEFWERK_PAPERLESS_TOKEN</code> (siehe README).
        </p>
      {/if}
    </section>

    <section class="card mt">
      <h3>Porto (Internetmarke)</h3>
      {#if postage?.enabled}
        <table class="kv">
          <tbody>
            <tr><td>Status</td><td>eingeschaltet</td></tr>
            <tr><td>Heute gekauft</td><td>{euro(postage.spent_today_cents)} von {euro(postage.daily_limit_cents)} Tageslimit</td></tr>
            <tr><td>Guthaben</td><td>{#if balance}{balance}{:else}<button class="link" onclick={checkBalance}>Portokasse abfragen</button>{/if}</td></tr>
          </tbody>
        </table>
        {#if stamps.length}
          <table class="kv mt">
            <tbody>
              {#each stamps.slice(0, 10) as st (st.id)}
                <tr>
                  <td class="nowrap">{when(st.created_at)}</td>
                  <td>{st.product_name} · {euro(st.price_cents)} · <code>{st.voucher_id}</code>
                    {#if st.refund_status}<span class="tag">{refundLabel[st.refund_status]}</span>{/if}
                    {#if st.archive_id}<a class="small" href="#/archiv">Archiv Nr. {st.archive_id}</a>{:else if st.prints.length}<span class="muted small"> – ausgegeben, Archiveintrag gelöscht</span>{:else if !st.refund_status}<span class="warn"> – keinem Brief zugeordnet (Brief erneut erzeugen oder erstatten)</span>{/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        {/if}
      {:else}
        <p class="muted small">
          Ausgeschaltet. Einschalten mit <code>BRIEFWERK_PORTO=on</code> und den Zugangsdaten der App und der Portokasse (siehe README).
        </p>
      {/if}
    </section>

    <section class="card mt">
      <div class="toolbar">
        <h3 style="margin:0">Backups</h3>
        <span style="flex:1"></span>
        <button class="primary" disabled={busy} onclick={backupNow}>Backup jetzt anlegen</button>
      </div>
      <p class="muted small">
        {#if info.backup_keep > 0}
          Briefwerk legt täglich automatisch ein Backup an und behält die letzten {info.backup_keep}
          (<code>BRIEFWERK_BACKUP_KEEP</code>).
        {:else}
          Automatische Backups sind abgeschaltet (<code>BRIEFWERK_BACKUP_KEEP=0</code>).
        {/if}
        Ein Backup enthält alles: Adressbuch, Absender mit Logos, Vorlagen und das Archiv mit allen PDFs.
        Die Backups liegen im Datenordner unter <code>backups/</code> – kopiere sie zusätzlich auf einen
        anderen Rechner oder lade sie hier herunter.
      </p>
      {#if info.backups.length}
        <table class="list">
          <thead><tr><th>Datei</th><th>Angelegt</th><th>Größe</th><th></th></tr></thead>
          <tbody>
            {#each info.backups as b (b.name)}
              <tr>
                <td><code>{b.name}</code></td>
                <td>{when(b.created)}</td>
                <td>{size(b.size)}</td>
                <td style="text-align:right"><a class="button" href="api/backups/{b.name}" download={b.name}>Herunterladen</a></td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <p class="muted">Noch kein Backup vorhanden.</p>
      {/if}

      <details class="mt">
        <summary>Backup wiederherstellen</summary>
        <p class="small">
          Wiederherstellen geht bewusst nur bei gestopptem Briefwerk. Die bisherige Datenbank bleibt als
          <code>briefwerk.db.vor-wiederherstellung-…</code> erhalten.
        </p>
<pre class="small">docker compose stop briefwerk
docker compose run --rm briefwerk restore {info.backups[0]?.name ?? "briefwerk-JJJJ-MM-TT_hhmmss.db"}
docker compose start briefwerk</pre>
        <p class="small muted">
          Ein heruntergeladenes Backup legst du vorher in den Ordner <code>data/backups/</code>.
        </p>
      </details>
    </section>
  {:else}
    <p class="muted">Lade …</p>
  {/if}
</div>

<style>
  .mt { margin-top: 1rem; }
  .kv { width: 100%; border-collapse: collapse; }
  .kv td { padding: .3rem 0; border-bottom: 1px solid var(--line); }
  .kv td:last-child { text-align: right; font-variant-numeric: tabular-nums; }
  .kv tr:last-child td { border-bottom: 0; }
  pre { background: var(--soft); padding: .6rem .8rem; border-radius: 6px; overflow: auto; }
  summary { cursor: pointer; font-weight: 600; }
</style>
