<script>
  import { onMount } from "svelte";
  import { api } from "../lib/api.js";
  import { toast, toastError } from "../lib/toast.svelte.js";
  import { euro } from "../lib/postage.js";
  import Modal from "../components/Modal.svelte";

  let info = $state(null);
  let busy = $state(false);
  let postage = $state(null); // { enabled, daily_limit_cents, spent_today_cents }
  let balance = $state(null);

  async function load() {
    try {
      info = await api.get("system");
      postage = await api.get("postage");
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

  let restore = $state(null); // geprüftes Backup: { name, label, stats, current, stamps_lost }
  let fileInput;

  async function askRestore(b) {
    busy = true;
    try {
      restore = { ...(await api.get(`backups/${b.name}/check`)), label: b.name };
    } catch (e) {
      toastError(e);
    } finally {
      busy = false;
    }
  }

  async function upload(e) {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    busy = true;
    try {
      const res = await fetch("api/backups/upload", { method: "PUT", headers: { "Content-Type": "application/vnd.sqlite3" }, body: file });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || (res.status === 413 ? "Die Datei ist dem Reverse Proxy zu groß (Upload-Grenze dort erhöhen)." : res.statusText));
      restore = { ...data, label: file.name };
    } catch (err) {
      toastError(err);
    } finally {
      busy = false;
    }
  }

  function closeRestore() {
    if (restore?.name === "upload" && !busy) api.del("backups/upload").catch(() => {});
    restore = null;
  }

  async function doRestore() {
    busy = true;
    try {
      const { saved } = await api.post(`backups/${restore.name}/restore`, {});
      restore = null;
      balance = null;
      await load();
      toast(`Wiederhergestellt. Der vorherige Stand liegt als ${saved} in der Liste.`);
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
        <p class="small mt"><a href="#/marken">Gekaufte Marken ansehen</a></p>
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
        <input type="file" accept=".db" hidden bind:this={fileInput} onchange={upload} />
        <button disabled={busy} onclick={() => fileInput.click()}>Backup hochladen …</button>
        <button class="primary" disabled={busy} onclick={backupNow}>Backup jetzt anlegen</button>
      </div>
      <p class="muted small">
        {#if info.backup_keep > 0}
          Briefwerk legt täglich automatisch ein Backup an und behält die letzten {info.backup_keep}
          (<code>BRIEFWERK_BACKUP_KEEP</code>).
        {:else}
          Automatische Backups sind abgeschaltet (<code>BRIEFWERK_BACKUP_KEEP=0</code>).
        {/if}
        Ein Backup enthält alles: Adressbuch, Absender mit Logos, Vorlagen, Marken und Briefe mit allen PDFs.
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
                <td><div class="actions"><button disabled={busy} onclick={() => askRestore(b)}>Wiederherstellen …</button><a class="button" href="api/backups/{b.name}" download={b.name}>Herunterladen</a></div></td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <p class="muted">Noch kein Backup vorhanden.</p>
      {/if}

      <p class="muted small mt">
        Wiederherstellen ersetzt alle Daten durch den Stand des Backups; der jetzige Stand wird vorher als Backup gesichert.
        Zum Umzug auf einen anderen Server dort „Backup hochladen …“ verwenden.
      </p>
    </section>
  {:else}
    <p class="muted">Lade …</p>
  {/if}
</div>

{#if restore}
  <Modal title="Backup wiederherstellen?" onclose={closeRestore}>
    <p><code>{restore.label}</code></p>
    <table class="kv">
      <thead><tr><th></th><th>jetzt</th><th>im Backup</th></tr></thead>
      <tbody>
        <tr><td>Kontakte</td><td>{restore.current.contacts}</td><td>{restore.stats.contacts}</td></tr>
        <tr><td>Absender</td><td>{restore.current.senders}</td><td>{restore.stats.senders}</td></tr>
        <tr><td>Vorlagen</td><td>{restore.current.templates}</td><td>{restore.stats.templates}</td></tr>
        <tr><td>Erzeugte PDF-Fassungen</td><td>{restore.current.letters}</td><td>{restore.stats.letters}</td></tr>
      </tbody>
    </table>
    {#if restore.stamps_lost}
      <p class="warn"><strong>{restore.stamps_lost === 1 ? "1 gekaufte Marke fehlt" : `${restore.stamps_lost} gekaufte Marken fehlen`} im Backup</strong> und {restore.stamps_lost === 1 ? "verschwindet" : "verschwinden"} aus Briefwerk. Das Geld bekommen Sie dadurch nicht zurück.</p>
    {/if}
    <p class="small">Alle Daten werden durch das Backup ersetzt. Der jetzige Stand wird vorher automatisch gesichert und steht danach in der Liste. Andere offene Briefwerk-Fenster bitte vorher schließen.</p>
    {#snippet footer()}
      <button disabled={busy} onclick={closeRestore}>Abbrechen</button>
      <button class="primary" disabled={busy} onclick={doRestore}>{busy ? "Stelle wieder her …" : "Jetzt wiederherstellen"}</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .mt { margin-top: 1rem; }
  .actions { display: flex; gap: .4rem; justify-content: flex-end; flex-wrap: wrap; }
  .warn { color: var(--warn); }
  .kv { width: 100%; border-collapse: collapse; }
  .kv td { padding: .3rem 0; border-bottom: 1px solid var(--line); }
  .kv td:last-child { text-align: right; font-variant-numeric: tabular-nums; }
  .kv th { text-align: right; font-weight: 600; font-size: .85rem; }
  .kv td:nth-child(2) { text-align: right; }
  .kv tr:last-child td { border-bottom: 0; }
  pre { background: var(--soft); padding: .6rem .8rem; border-radius: 6px; overflow: auto; }
  summary { cursor: pointer; font-weight: 600; }
</style>
