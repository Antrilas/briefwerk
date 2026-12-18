<script>
  import { onMount } from "svelte";
  import { api } from "./lib/api.js";
  import { toasts } from "./lib/toast.svelte.js";
  import { applyTheme, loadTheme, themeLabels, themes } from "./lib/theme.js";
  import Letter from "./pages/Letter.svelte";
  import Contacts from "./pages/Contacts.svelte";
  import Senders from "./pages/Senders.svelte";
  import Templates from "./pages/Templates.svelte";
  import Letters from "./pages/Letters.svelte";
  import Stamps from "./pages/Stamps.svelte";
  import System from "./pages/System.svelte";

  const pages = [
    { path: "briefe", label: "Briefe", component: Letters },
    { path: "brief", label: "Schreiben", component: Letter },
    { path: "marken", label: "Marken", component: Stamps },
    { path: "adressbuch", label: "Adressbuch", component: Contacts },
    { path: "absender", label: "Absender", component: Senders },
    { path: "vorlagen", label: "Vorlagen", component: Templates },
    { path: "system", label: "System", component: System },
  ];

  // alte Adressen (vor der Briefliste)
  if (/^#\/?archiv/.test(location.hash)) location.replace(location.hash.replace(/^#\/?archiv/, "#/briefe"));

  let route = $state(currentRoute());
  let visit = $state(0); // Brief-Editor bei jedem Aufruf neu aufbauen (#/brief, #/brief/<id>)
  let version = $state("");
  let theme = $state(loadTheme());

  function setTheme(t) {
    theme = t;
    applyTheme(t);
  }
  const page = $derived(pages.find((p) => p.path === route) ?? pages[0]);

  function currentRoute() {
    return location.hash.replace(/^#\/?/, "").split("/")[0] || "briefe";
  }

  onMount(() => {
    const onHash = () => {
      route = currentRoute();
      if (route === "brief") visit++;
    };
    addEventListener("hashchange", onHash);
    api.get("version").then((v) => (version = v.briefwerk)).catch(() => {});
    return () => removeEventListener("hashchange", onHash);
  });
</script>

<header class="topbar">
  <a class="brand" href="#/briefe">Briefwerk</a>
  <nav>
    {#each pages as p}
      <a href="#/{p.path}" class:active={p === page}>{p.label}</a>
    {/each}
  </nav>
  <div class="theme-switch" role="radiogroup" aria-label="Farbschema">
    {#each themes as t}
      <button type="button" role="radio" aria-checked={theme === t} title={t === "auto" ? "Wie im Betriebssystem eingestellt" : `Immer ${themeLabels[t].toLowerCase()}`} onclick={() => setTheme(t)}>{themeLabels[t]}</button>
    {/each}
  </div>
  <span class="version">{version}</span>
</header>

<main>
  {#key page.path === "brief" ? `brief-${visit}` : page.path}
    <page.component />
  {/key}
</main>

<div class="toasts" aria-live="polite">
  {#each toasts as t (t.id)}
    <div class="toast {t.kind}">{t.text}</div>
  {/each}
</div>
