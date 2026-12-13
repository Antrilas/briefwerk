<script>
  let { title, onclose, children, footer, wide = false } = $props();
  let dialog;

  $effect(() => {
    dialog.showModal();
  });
</script>

<dialog bind:this={dialog} class:wide onclose={onclose} onclick={(e) => e.target === dialog && dialog.close()}>
  <div class="inner">
    <header>
      <h2>{title}</h2>
      <button class="link close" type="button" aria-label="Schließen" onclick={() => dialog.close()}>✕</button>
    </header>
    <div class="body">{@render children()}</div>
    {#if footer}
      <footer>{@render footer()}</footer>
    {/if}
  </div>
</dialog>

<style>
  dialog { border: 1px solid var(--line); border-radius: 10px; padding: 0; width: min(620px, 94vw); max-height: 90vh; background: var(--panel); color: var(--fg); box-shadow: 0 20px 60px rgb(0 0 0 / .25); }
  dialog.wide { width: min(860px, 96vw); }
  dialog::backdrop { background: rgb(0 0 0 / .35); }
  .inner { display: flex; flex-direction: column; max-height: 90vh; }
  header { display: flex; align-items: center; justify-content: space-between; padding: .9rem 1.1rem .4rem; }
  header h2 { margin: 0; }
  .close { font-size: 1.1rem; color: var(--muted); }
  .body { padding: .4rem 1.1rem 1rem; overflow: auto; }
  footer { display: flex; gap: .5rem; justify-content: flex-end; padding: .75rem 1.1rem; border-top: 1px solid var(--line); }
</style>
