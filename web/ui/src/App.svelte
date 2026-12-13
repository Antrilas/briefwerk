<script>
  import { onMount } from "svelte";
  import { api } from "./lib/api.js";
  import { toasts } from "./lib/toast.svelte.js";
  import Letter from "./pages/Letter.svelte";
  import Contacts from "./pages/Contacts.svelte";
  import Senders from "./pages/Senders.svelte";
  import Templates from "./pages/Templates.svelte";
  import Archive from "./pages/Archive.svelte";
  import System from "./pages/System.svelte";

  const pages = [
    { path: "brief", label: "Brief", component: Letter },
    { path: "adressbuch", label: "Adressbuch", component: Contacts },
    { path: "absender", label: "Absender", component: Senders },
    { path: "vorlagen", label: "Vorlagen", component: Templates },
    { path: "archiv", label: "Archiv", component: Archive },
    { path: "system", label: "System", component: System },
  ];

  let route = $state(currentRoute());
  let version = $state("");
  const page = $derived(pages.find((p) => p.path === route) ?? pages[0]);

  function currentRoute() {
    return location.hash.replace(/^#\/?/, "").split("/")[0] || "brief";
  }

  onMount(() => {
    const onHash = () => (route = currentRoute());
    addEventListener("hashchange", onHash);
    api.get("version").then((v) => (version = v.briefwerk)).catch(() => {});
    return () => removeEventListener("hashchange", onHash);
  });
</script>

<header class="topbar">
  <a class="brand" href="#/brief">Briefwerk</a>
  <nav>
    {#each pages as p}
      <a href="#/{p.path}" class:active={p === page}>{p.label}</a>
    {/each}
  </nav>
  <span class="version">{version}</span>
</header>

<main>
  {#key page.path}
    <page.component />
  {/key}
</main>

<div class="toasts" aria-live="polite">
  {#each toasts as t (t.id)}
    <div class="toast {t.kind}">{t.text}</div>
  {/each}
</div>
