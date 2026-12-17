// Porto per Internetmarke: Hilfen für Anzeige und Auswahl.

export const euro = (cents) => (cents / 100).toLocaleString("de-DE", { style: "currency", currency: "EUR" });

/** Gültig bis 31.12. des dritten Folgejahres (AGB INTERNETMARKE 2 (3)). */
export const validUntil = (createdAt) => `31.12.${new Date(createdAt).getFullYear() + 3}`;

export const isRegistered = (p) => /EINSCHREIBEN/i.test(p?.name ?? "");

/** Haftung laut AGB Brief National 6 (2), (3); international nicht belegt. */
export function liabilityHint(p) {
  if (!p || !isRegistered(p)) return "Ohne Einschreiben haftet die Post nicht für Verlust.";
  if (p.transport !== "national") return "Einschreiben international – Haftung siehe AGB Brief International.";
  return /EINWURF/i.test(p.name) ? "Einschreiben Einwurf: Haftung bis 20 €." : "Einschreiben: Haftung bis 25 €.";
}

/** Maße/Gewicht aus der Products API (mm, g). */
export function limits(p) {
  const dims = p.max_length && p.max_width ? `${p.max_length} × ${p.max_width}${p.max_height ? " × " + p.max_height : ""} mm` : "";
  const w = p.max_weight ? `${p.max_weight.toLocaleString("de-DE")} g` : "";
  return [dims, w].filter(Boolean).join(", bis ");
}

/** Zeilen einer Post-Anschrift in Druckreihenfolge (wie im Testkauf beobachtet). */
export function addressLines(a) {
  if (!a) return [];
  return [a.additional_name, a.name, a.street, a.extra, [a.postcode, a.city].filter(Boolean).join(" "), a.country && a.country !== "DEU" ? a.country : ""].filter(Boolean);
}

export function stampRefundable(st, days = 14) {
  return !st.refund_status && Date.now() - new Date(st.created_at).getTime() < days * 864e5;
}

export const refundLabel = { open: "Erstattung beantragt", refunded: "erstattet", rejected: "Erstattung abgelehnt" };
