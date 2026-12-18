// Gemeinsame Brief-Logik für Brief-Editor und Vorlagen-Vorschau:
// Vorlage anwenden, Brief-JSON bauen, Platzhalter für Hinweise auflösen.

// Fallback, falls der Server (noch) keine Feldbeschreibung geliefert hat.
export const FIELD_KEYS = [
  "notes", "your_ref", "your_date", "our_ref", "our_date", "contact",
  "subject", "salutation", "body", "closing", "enclosures", "copies",
];

export const DRAFT_KEY = "briefwerk.entwurf";

export const today = () => new Date().toISOString().slice(0, 10);

export function germanDate(iso) {
  const [y, m, day] = (iso || today()).split("-");
  return `${day}.${m}.${y}`;
}

const lines = (text) => (text || "").split("\n").map((l) => l.trim()).filter(Boolean);

/** Vereinheitlicht Platzhalternamen wie der Server (placeholder.Key). */
export function placeholderKey(s) {
  let out = s.trim().toLowerCase()
    .replace(/ä/g, "ae").replace(/ö/g, "oe").replace(/ü/g, "ue").replace(/ß/g, "ss")
    .replace(/[^a-z0-9.]+/g, "_");
  let prev;
  do {
    prev = out;
    out = out.replace(/_\./g, ".").replace(/\._/g, ".").replace(/\.\./g, ".");
  } while (out !== prev);
  return out.replace(/^[._]+|[._]+$/g, "");
}

/** Platzhalter für die Anzeige auflösen (der Server macht es beim Rendern verbindlich). */
export function expand(text, vars) {
  return (text || "").replace(/\{\{\s*([^{}]{1,80}?)\s*\}\}/g, (m, name) => {
    const k = placeholderKey(name);
    if (k in vars) return vars[k];
    if (/^(empfaenger|absender)\./.test(k)) return "";
    return m;
  });
}

export const hasPlaceholder = (t) => /\{\{[^{}]+\}\}/.test(t || "");

/** Leerer Entwurf. */
export function freshDraft() {
  return {
    templateId: null,
    senderId: null,
    recipient: null, // { contact, fromBook }
    series: false, // Serienbrief: Empfänger in seriesContacts
    sheet: false, // Adressblatt: nur Anschrift (Fensterumschlag), kein Brieftext
    seriesContacts: [],
    seriesOutput: "print", // print | files | both
    duplex: false, // Druck-PDF: Leerseiten für beidseitigen Druck
    fields: Object.fromEntries(FIELD_KEYS.map((k) => [k, ""])),
    custom: {},
    date: today(),
    form: "B",
    marks: true,
    refStyle: "block",
    layout: "din5008",
    footerEveryPage: false,
    mode: "flat",
  };
}

/** Wandelt Entwürfe aus Version 0.1 (vor den Vorlagen) um. */
export function migrateDraft(saved) {
  const d = { ...freshDraft(), ...saved };
  delete d.postage; // Marken gehören seit Briefen auf dem Server nicht mehr in den Entwurf
  if ("yourRef" in saved) {
    d.fields = {
      ...d.fields,
      notes: saved.notes ?? "", your_ref: saved.yourRef ?? "", your_date: saved.yourMessage ?? "",
      our_ref: saved.ourRef ?? "", subject: saved.subject ?? "", body: saved.body ?? "",
      closing: saved.closing ?? "", enclosures: saved.enclosures ?? "",
      salutation: saved.salutationTouched ? saved.salutation : "{{empfaenger.anrede}}",
    };
    for (const k of ["notes", "yourRef", "yourMessage", "ourRef", "subject", "salutation", "salutationTouched", "body", "closing", "enclosures"]) delete d[k];
  }
  return d;
}

/**
 * Wendet eine Vorlage auf den Entwurf an. Eingegebene Inhalte bleiben
 * erhalten; Felder, die leer sind oder noch den Standardwert der vorigen
 * Vorlage haben, bekommen den neuen Standardwert. Gesperrte Felder immer.
 */
export function applyTemplate(d, tpl, prev) {
  if (!tpl) return;
  for (const [key, fc] of Object.entries(tpl.fields)) {
    const old = prev?.fields?.[key]?.default ?? "";
    const cur = d.fields[key] ?? "";
    if (fc.locked || cur.trim() === "" || cur === old) d.fields[key] = fc.default ?? "";
  }
  const custom = {};
  for (const cf of tpl.custom_fields) {
    const old = prev?.custom_fields?.find((p) => p.key === cf.key)?.default ?? "";
    const cur = d.custom[cf.key] ?? "";
    custom[cf.key] = cur.trim() === "" || cur === old ? cf.default : cur;
  }
  // Werte eigener Felder, die die neue Vorlage nicht kennt, aufheben
  for (const [k, v] of Object.entries(d.custom)) if (!(k in custom) && v.trim()) custom[k] = v;
  d.custom = custom;
  d.templateId = tpl.id;
  if (tpl.sender_id) d.senderId = tpl.sender_id;
  d.form = tpl.form;
  d.marks = tpl.marks;
  d.refStyle = tpl.ref_style;
  d.layout = tpl.layout;
  d.footerEveryPage = tpl.footer_every_page;
  d.mode = tpl.output_mode;
  d.paperless = !!tpl.paperless;
}

/** Wert eines Bausteins, wie er in den Brief kommt. */
export function fieldValue(d, tpl, key) {
  const fc = tpl?.fields?.[key];
  if (fc && (!fc.visible || fc.locked)) return fc.default ?? "";
  return d.fields[key] ?? "";
}

export function fieldLabel(tpl, spec) {
  return tpl?.fields?.[spec.key]?.label || spec.label;
}

/** Noch fehlende Pflichtangaben (für Hinweis und Download-Sperre). */
export function missingFields(d, tpl, specs, { sender, recipient }) {
  const miss = [];
  if (!sender) miss.push("Absender");
  if (!recipient) miss.push("Empfänger");
  if (d.sheet) return miss; // Adressblatt: keine Pflichtfelder der Vorlage
  for (const spec of specs) {
    const fc = tpl?.fields?.[spec.key] ?? spec.default;
    if (spec.key === "contact" || !fc.visible) continue;
    if ((fc.required || spec.key === "subject") && !fieldValue(d, tpl, spec.key).trim()) miss.push(fieldLabel(tpl, spec));
  }
  for (const cf of tpl?.custom_fields ?? []) {
    if (cf.required && !(d.custom[cf.key] ?? "").trim()) miss.push(cf.label);
  }
  return miss;
}

const SPEC_LABELS = {
  your_ref: "Ihr Zeichen", your_date: "Ihre Nachricht vom", our_ref: "Unser Zeichen", our_date: "Unsere Nachricht vom",
};

function infoItems(d, tpl, sender) {
  const v = (k) => fieldValue(d, tpl, k).trim();
  const label = (k) => tpl?.fields?.[k]?.label || SPEC_LABELS[k];
  const shown = (k) => tpl?.fields?.[k]?.visible ?? true;
  const custom = (tpl?.custom_fields ?? []).map((cf) => ({ label: cf.label, value: (d.custom[cf.key] ?? "").trim() }));
  const contact = shown("contact")
    ? [
        { label: "Ansprechpartner", value: sender.contact_person },
        { label: "Telefon", value: sender.phone },
        { label: "E-Mail", value: sender.email },
        { label: "Web", value: sender.website },
      ]
    : [];

  if (d.refStyle === "line") {
    // Bezugszeichenzeile: höchstens drei Spalten neben dem Datum
    const join = (...ks) => ks.filter(shown).map(v).filter(Boolean).join(", ");
    const cols = [
      { label: [label("your_ref"), label("your_date")].join(", "), value: join("your_ref", "your_date") },
      { label: [label("our_ref"), label("our_date").replace(/^Unsere /, "unsere ")].join(", "), value: join("our_ref", "our_date") },
      ...custom,
      shown("contact") && { label: "Telefon, Name", value: [sender.phone, sender.contact_person].filter(Boolean).join(", ") },
    ];
    return cols.filter((c) => c && c.value).slice(0, 3);
  }
  return [
    ...["your_ref", "your_date", "our_ref", "our_date"].filter(shown).map((k) => ({ label: label(k), value: v(k) })),
    ...custom,
    ...contact,
  ].filter((i) => i.value?.trim());
}

/** Empfänger eines Serienbriefs für /api/series. */
export const seriesRecipients = (contacts) =>
  contacts.map((c) => ({ contact_id: c.id, lines: c.address_lines, vars: c.placeholders ?? {} }));

/** Platzhalterwerte aus Empfänger und Absender. */
export function letterVars(sender, recipientView) {
  return { ...(recipientView?.placeholders ?? {}), ...(sender?.placeholders ?? {}) };
}

/** Baut das Brief-JSON für /api/render. stamped: Platzhalter für die Marke. */
export function buildLetter(d, tpl, sender, recipientView, stamped = false) {
  const s = sender;
  const f = (k) => fieldValue(d, tpl, k);
  const sheet = !!d.sheet && !d.series;
  return {
    ...(sheet ? { kind: "sheet" } : {}),
    layout: { name: d.layout, form: d.form, marks: d.marks, "ref-style": d.refStyle, "footer-every-page": d.footerEveryPage },
    sender: {
      name: s.name,
      tagline: s.tagline,
      "return-line": s.return_line,
      footer: s.footer,
      ...(s.logo_image_id ? { "logo-image": s.logo_image_id } : {}),
    },
    recipient: { notes: lines(f("notes")), lines: recipientView?.address_lines ?? [] },
    info: infoItems(d, tpl, s),
    date: germanDate(d.date),
    subject: f("subject"),
    salutation: f("salutation"),
    body: f("body"),
    closing: f("closing"),
    signature: {
      company: s.signature_company,
      name: s.signature_name,
      title: s.signature_title,
      ...(s.signature_image_id ? { "image-id": s.signature_image_id } : {}),
    },
    enclosures: lines(f("enclosures")),
    copies: lines(f("copies")),
    vars: letterVars(s, recipientView),
    ...(tpl?.id ? { "template-id": tpl.id } : {}),
    // Platzhalter in der Vorschau; die Marke setzt der Server beim Erzeugen ein
    ...(stamped && !d.series ? { postage: { placeholder: true } } : {}),
  };
}

/** Briefart für die Briefliste. */
export const letterKind = (d) => (d.series ? "series" : d.sheet ? "sheet" : "");

/**
 * Übersicht zum Speichern (POST/PUT /api/letters): Entwurf plus Betreff und
 * Anschrift für die Liste.
 */
export function letterSummary(d, tpl, recipientView) {
  const recipient = d.series
    ? [`Serienbrief an ${d.seriesContacts.length} Empfänger`]
    : recipientView?.address_lines ?? [];
  return {
    draft: d,
    kind: letterKind(d),
    subject: fieldValue(d, tpl, "subject"),
    recipient,
    contact_id: !d.series && d.recipient?.fromBook ? (d.recipient.contact.id ?? null) : null,
  };
}

/** Entwurf aus gespeicherten Briefdaten (ältere Briefe ohne Entwurf). */
export function draftFromLetter(l = {}) {
  const d = freshDraft();
  Object.assign(d.fields, {
    subject: l.subject ?? "", salutation: l.salutation ?? "", body: l.body ?? "", closing: l.closing ?? "",
    enclosures: (l.enclosures ?? []).join("\n"), copies: (l.copies ?? []).join("\n"),
    notes: (l.recipient?.notes ?? []).join("\n"),
  });
  d.form = l.layout?.form ?? "B";
  d.refStyle = l.layout?.["ref-style"] ?? "block";
  d.templateId = l["template-id"] ?? null;
  d.sheet = l.kind === "sheet";
  return d;
}

/** Entwurf aus dem Browser (vor den Briefen auf dem Server) einmalig übernehmen. */
export function takeLegacyDraft() {
  try {
    const saved = JSON.parse(localStorage.getItem(DRAFT_KEY) || "null");
    localStorage.removeItem(DRAFT_KEY);
    if (saved && typeof saved === "object") return migrateDraft(saved);
  } catch {}
  return null;
}

/**
 * Legt aus einem gespeicherten Brief (Entwurf oder Briefdaten) einen neuen
 * Brief an (Datum: heute) und öffnet ihn im Editor. Liefert, ob ein
 * Empfänger übernommen wurde.
 */
export async function openAsNewLetter(draft, letter, api) {
  const d = draft && typeof draft === "object" && draft.fields ? migrateDraft(draft) : draftFromLetter(letter || {});
  d.date = today();
  const rec = await api.post("letters", {
    draft: d,
    kind: letterKind(d),
    subject: d.fields.subject ?? "",
    recipient: d.series ? [] : d.recipient?.contact?.address_lines ?? [],
    contact_id: !d.series && d.recipient?.fromBook ? (d.recipient.contact.id ?? null) : null,
  });
  location.hash = `#/brief/${rec.id}`;
  return !!d.recipient || d.series;
}
