// Farbschema: "auto" folgt dem System, "light"/"dark" erzwingen es.
// Gespeichert nur im Browser (localStorage), nicht auf dem Server.
const KEY = "briefwerk.theme";
export const themes = ["auto", "light", "dark"];
export const themeLabels = { auto: "Auto", light: "Hell", dark: "Dunkel" };

export function loadTheme() {
  try {
    const t = localStorage.getItem(KEY);
    return themes.includes(t) ? t : "auto";
  } catch {
    return "auto";
  }
}

export function applyTheme(t) {
  const el = document.documentElement;
  if (t === "auto") el.removeAttribute("data-theme");
  else el.setAttribute("data-theme", t);
  try {
    if (t === "auto") localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, t);
  } catch {}
}
