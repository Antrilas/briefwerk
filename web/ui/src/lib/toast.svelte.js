// Kurze Rückmeldungen unten rechts.
export const toasts = $state([]);
let next = 1;

export function toast(text, kind = "ok", ms = 3500) {
  const id = next++;
  toasts.push({ id, text, kind });
  setTimeout(() => {
    const i = toasts.findIndex((t) => t.id === id);
    if (i >= 0) toasts.splice(i, 1);
  }, ms);
}

export const toastError = (e) => toast(e?.message || String(e), "error", 7000);
