// Dünne Hülle um fetch: wirft bei Fehlern eine Error mit der Meldung des Servers.

async function request(method, path, body) {
  const opts = { method, headers: {} };
  if (body instanceof FormData) {
    opts.body = body;
  } else if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch("api/" + path, opts);
  if (!res.ok) {
    let msg = res.statusText;
    try {
      msg = (await res.json()).error || msg;
    } catch {}
    throw new Error(msg);
  }
  if (res.status === 204) return null;
  const type = res.headers.get("Content-Type") || "";
  return type.includes("application/json") ? res.json() : res;
}

export const api = {
  get: (p) => request("GET", p),
  post: (p, b) => request("POST", p, b),
  put: (p, b) => request("PUT", p, b),
  del: (p) => request("DELETE", p),
};

export async function uploadImage(file) {
  const fd = new FormData();
  fd.append("file", file);
  return (await api.post("images", fd)).id;
}

/** Rendert einen Brief und liefert {blob, filename}. */
export async function renderLetter(letter, mode = "flat") {
  const res = await fetch(`api/render?mode=${mode}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(letter),
  });
  if (!res.ok) {
    const data = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(data.error);
  }
  const m = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") || "");
  let warnings = [];
  try {
    warnings = JSON.parse(decodeURIComponent(res.headers.get("X-Briefwerk-Warnings") || "[]"));
  } catch {}
  return { blob: await res.blob(), filename: m ? m[1] : "brief.pdf", warnings };
}

/**
 * Gespeicherte Fassung bzw. Datei ausgeben. Bei Briefen mit Internetmarke ist
 * jede weitere Ausgabe ein Nachdruck: der Server verlangt dann reprint=1
 * (weiche Sperre). confirmReprint(message) entscheidet; false = abgebrochen.
 */
async function fetchOutput(url, confirmReprint) {
  let res = await fetch(url);
  if (res.status === 409) {
    const data = await res.json().catch(() => ({}));
    if (!data.reprint_required) throw new Error(data.error || res.statusText);
    if (!confirmReprint(data.error)) return false;
    res = await fetch(url + (url.includes("?") ? "&" : "?") + "reprint=1");
  }
  if (!res.ok) {
    const data = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(data.error);
  }
  const m = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") || "");
  return { blob: await res.blob(), filename: m ? m[1] : "brief.pdf" };
}

/** Fassung herunterladen (ein PDF oder ZIP); wird im Brief vermerkt. */
export const downloadVersion = (archiveId, confirmReprint) => fetchOutput(`api/archive/${archiveId}/download`, confirmReprint);

/** Einzelne Datei einer Fassung (download: als Herunterladen vermerken). */
export const fetchArchiveFile = (archiveId, fileId, confirmReprint, asDownload = true) =>
  fetchOutput(`api/archive/${archiveId}/files/${fileId}${asDownload ? "?download=1" : ""}`, confirmReprint);

/** Rückfrage vor einem Nachdruck einer frankierten Fassung. */
export const confirmReprint = (msg) =>
  confirm(msg + "\n\nNur erneut ausgeben, wenn das erste Blatt nicht verschickt wird (z. B. Fehldruck). Der Nachdruck wird vermerkt.\n\nTrotzdem erneut ausgeben?");

/**
 * Serienbrief: letter ist der gemeinsame Brief, recipients die Empfänger
 * ({contact_id, lines, vars}). output: print | files | both.
 */
export async function createSeries(letter, recipients, draft, mode, output, duplex = false, paperless = false, letterId = null) {
  const res = await fetch("api/series", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ letter, recipients, draft, mode, output, duplex, paperless, letter_id: letterId }),
  });
  if (!res.ok) {
    const data = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(data.error);
  }
  const m = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") || "");
  let warnings = [];
  try {
    warnings = JSON.parse(decodeURIComponent(res.headers.get("X-Briefwerk-Warnings") || "[]"));
  } catch {}
  return {
    blob: await res.blob(),
    filename: m ? m[1] : "serienbrief.zip",
    warnings,
    count: Number(res.headers.get("X-Briefwerk-Count")) || 0,
    seriesId: res.headers.get("X-Briefwerk-Series-Id"),
    paperless: Number(res.headers.get("X-Briefwerk-Paperless")) || 0,
  };
}

export function download(blob, filename) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

/** Lädt eine Datei hoch (multipart, Feld "file"). */
export async function uploadFile(path, file) {
  const fd = new FormData();
  fd.append("file", file);
  return api.post(path, fd);
}

export function debounce(fn, ms) {
  let t;
  return (...args) => {
    clearTimeout(t);
    t = setTimeout(() => fn(...args), ms);
  };
}
