<script>
  // Textfeld mit Formatierungsleiste. Der Text bleibt Markdown; die Leiste
  // setzt oder entfernt die Zeichen (**fett**, *kursiv*, ~~durchgestrichen~~,
  // ## Überschrift, - Liste, 1. Liste). Rückgängig (Strg+Z) funktioniert.
  let { value = $bindable(""), id, rows = 16, label = "Text" } = $props();
  let ta;
  let active = $state({});

  const inline = {
    bold: { mark: "**", title: "Fett (Strg+B)" },
    italic: { mark: "*", title: "Kursiv (Strg+I)" },
    strike: { mark: "~~", title: "Durchgestrichen (Strg+Umschalt+X)" },
  };

  // --- Text ersetzen, ohne den Rückgängig-Verlauf zu verlieren ------------
  function replace(start, end, text, selStart, selEnd) {
    ta.focus();
    ta.setSelectionRange(start, end);
    const ok = document.execCommand?.("insertText", false, text);
    if (!ok) {
      ta.setRangeText(text, start, end, "end");
      ta.dispatchEvent(new Event("input", { bubbles: true }));
    }
    ta.setSelectionRange(selStart, selEnd);
    updateActive();
  }

  // Anzahl gleicher Zeichen direkt vor bzw. nach einer Position
  function runBefore(v, pos, ch) {
    let n = 0;
    while (pos - n - 1 >= 0 && v[pos - n - 1] === ch) n++;
    return n;
  }
  function runAfter(v, pos, ch) {
    let n = 0;
    while (pos + n < v.length && v[pos + n] === ch) n++;
    return n;
  }

  function hasMark(kind, v, s, e) {
    const ch = inline[kind].mark[0];
    const a = runBefore(v, s, ch), b = runAfter(v, e, ch);
    if (kind === "italic") return (a === 1 || a === 3) && (b === 1 || b === 3);
    return a >= 2 && b >= 2;
  }

  function toggleInline(kind) {
    const m = inline[kind].mark;
    const v = ta.value;
    let s = ta.selectionStart, e = ta.selectionEnd;

    // ohne Auswahl: Wort unter dem Cursor nehmen
    if (s === e) {
      while (s > 0 && /[\p{L}\p{N}_-]/u.test(v[s - 1])) s--;
      while (e < v.length && /[\p{L}\p{N}_-]/u.test(v[e])) e++;
    }
    // Leerzeichen am Rand nicht mit einschließen (sonst greift Markdown nicht)
    while (s < e && /\s/.test(v[s])) s++;
    while (e > s && /\s/.test(v[e - 1])) e--;

    if (s === e) {
      // nichts zum Formatieren: Zeichen einfügen, Cursor in die Mitte
      replace(s, s, m + m, s + m.length, s + m.length);
      return;
    }
    if (hasMark(kind, v, s, e)) {
      // ausschalten
      replace(s - m.length, e + m.length, v.slice(s, e), s - m.length, e - m.length);
      return;
    }
    const sel = v.slice(s, e);
    if (sel.startsWith(m) && sel.endsWith(m) && sel.length >= 2 * m.length) {
      const inner = sel.slice(m.length, sel.length - m.length);
      replace(s, e, inner, s, s + inner.length);
      return;
    }
    replace(s, e, m + sel + m, s + m.length, e + m.length);
  }

  // --- Zeilenformate ---------------------------------------------------------
  const blockRe = {
    heading: /^#{1,6}\s+/,
    bullet: /^\s*[-*+]\s+/,
    number: /^\s*\d+[.)]\s+/,
  };
  const anyPrefix = /^(\s*([-*+]|\d+[.)])\s+|#{1,6}\s+)/;

  function lineRange(v, s, e) {
    const start = v.lastIndexOf("\n", s - 1) + 1;
    let end = v.indexOf("\n", e > s && v[e - 1] === "\n" ? e - 1 : e);
    if (end < 0) end = v.length;
    return [start, end];
  }

  // Ohne Auswahl in einer Liste: die ganze zusammenhängende Liste umstellen
  function listBlock(v, start, end) {
    const isItem = (l) => blockRe.bullet.test(l) || blockRe.number.test(l);
    if (!isItem(v.slice(start, end))) return [start, end];
    while (start > 0) {
      const ps = v.lastIndexOf("\n", start - 2) + 1;
      if (!isItem(v.slice(ps, start - 1))) break;
      start = ps;
    }
    while (end < v.length) {
      let ne = v.indexOf("\n", end + 1);
      if (ne < 0) ne = v.length;
      if (!isItem(v.slice(end + 1, ne))) break;
      end = ne;
    }
    return [start, end];
  }

  function toggleBlock(kind) {
    const v = ta.value;
    let [start, end] = lineRange(v, ta.selectionStart, ta.selectionEnd);
    if (kind !== "heading" && ta.selectionStart === ta.selectionEnd) [start, end] = listBlock(v, start, end);
    const lines = v.slice(start, end).split("\n");
    const content = lines.filter((l) => l.trim());
    const isOn = content.length > 0 && content.every((l) => blockRe[kind].test(l));
    let n = 0;
    const out = lines.map((l) => {
      if (!l.trim()) return l;
      const bare = l.replace(anyPrefix, "");
      if (isOn) return bare;
      if (kind === "heading") return "## " + bare;
      if (kind === "bullet") return "- " + bare;
      return `${++n}. ` + bare;
    });
    let text = out.join("\n");
    // Listen und Überschriften brauchen eine Leerzeile zum vorherigen Absatz
    let prefix = "";
    if (!isOn && start > 0 && v[start - 2] !== undefined && v[start - 2] !== "\n" && !blockRe[kind].test(v.slice(v.lastIndexOf("\n", start - 2) + 1, start - 1))) {
      prefix = "\n";
    }
    text = prefix + text;
    replace(start, end, text, start + prefix.length, start + text.length);
  }

  // --- Enter in Listen: nächsten Punkt beginnen, leerer Punkt beendet Liste --
  function onkeydown(e) {
    const mod = e.ctrlKey || e.metaKey;
    if (mod && !e.shiftKey && e.key.toLowerCase() === "b") { e.preventDefault(); toggleInline("bold"); return; }
    if (mod && !e.shiftKey && e.key.toLowerCase() === "i") { e.preventDefault(); toggleInline("italic"); return; }
    if (mod && e.shiftKey && e.key.toLowerCase() === "x") { e.preventDefault(); toggleInline("strike"); return; }
    if (e.key === "Tab" && !mod && !e.altKey) {
      if (tableTab(e.shiftKey)) e.preventDefault();
      return;
    }
    if (e.key === "Escape" && picker) { picker = false; return; }
    if (e.key !== "Enter" || e.shiftKey || mod || ta.selectionStart !== ta.selectionEnd) return;
    const v = ta.value, pos = ta.selectionStart;
    const ls = v.lastIndexOf("\n", pos - 1) + 1;
    const line = v.slice(ls, pos);
    const m = /^(\s*)([-*+]|(\d+)([.)]))\s+/.exec(line);
    if (!m) return;
    e.preventDefault();
    if (line.trim() === m[0].trim()) {
      // leerer Listenpunkt → Liste beenden
      replace(ls, pos, "", ls, ls);
      return;
    }
    const next = m[3] ? `${m[1]}${+m[3] + 1}${m[4]} ` : `${m[1]}${m[2]} `;
    replace(pos, pos, "\n" + next, pos + 1 + next.length, pos + 1 + next.length);
  }

  // --- Tabellen ------------------------------------------------------------
  let picker = $state(false); // Größenauswahl sichtbar
  let pick = $state({ r: 0, c: 0 });
  const MAX_R = 8, MAX_C = 6;
  const isRow = (l) => /^\s*\|/.test(l);
  const isSep = (l) => /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$/.test(l);

  // Text so einfügen, dass davor und danach eine Leerzeile steht
  function insertBlock(text, selectFrom, selectTo) {
    const v = ta.value;
    let pos = ta.selectionStart;
    const ls = v.lastIndexOf("\n", pos - 1) + 1;
    let le = v.indexOf("\n", pos);
    if (le < 0) le = v.length;
    if (v.slice(ls, le).trim()) pos = le; // nicht mitten in einer Zeile
    const before = v.slice(0, pos);
    const after = v.slice(pos);
    const pre = before === "" ? "" : before.endsWith("\n\n") ? "" : before.endsWith("\n") ? "\n" : "\n\n";
    const post = after === "" ? "" : after.startsWith("\n\n") ? "" : after.startsWith("\n") ? "\n" : "\n\n";
    const ins = pre + text + post;
    replace(pos, pos, ins, pos + pre.length + selectFrom, pos + pre.length + selectTo);
  }

  function insertTable(rows, cols) {
    picker = false;
    const head = "| " + Array.from({ length: cols }, (_, i) => `Spalte ${i + 1}`).join(" | ") + " |";
    const sep = "|" + " --- |".repeat(cols);
    const body = Array.from({ length: rows }, () => "|" + "   |".repeat(cols));
    const text = [head, sep, ...body].join("\n");
    insertBlock(text, 2, 2 + "Spalte 1".length); // "Spalte 1" markiert
  }

  // Tabulator-getrennten Text (z. B. aus Excel) in eine Tabelle umwandeln
  function tsvToTable(tsv) {
    const lines = tsv.replace(/\r/g, "").replace(/\n+$/, "").split("\n");
    const rows = lines.map((l) => l.split("\t").map((c) => c.trim().replace(/\|/g, "\\|")));
    const cols = Math.max(...rows.map((r) => r.length));
    const fmt = (r) => "| " + Array.from({ length: cols }, (_, i) => r[i] ?? "").join(" | ") + " |";
    return [fmt(rows[0]), "|" + " --- |".repeat(cols), ...rows.slice(1).map(fmt)].join("\n");
  }
  const looksLikeTSV = (t) => {
    const lines = t.replace(/\r/g, "").replace(/\n+$/, "").split("\n");
    return lines.length >= 2 && lines.every((l) => l.includes("\t"));
  };

  function onTableButton() {
    const v = ta.value, s = ta.selectionStart, e = ta.selectionEnd;
    if (s !== e && looksLikeTSV(v.slice(s, e))) {
      const t = tsvToTable(v.slice(s, e));
      replace(s, e, t, s, s + t.length);
      return;
    }
    pick = { r: 0, c: 0 };
    picker = !picker;
  }

  function onpaste(e) {
    const text = e.clipboardData?.getData("text/plain") ?? "";
    if (!looksLikeTSV(text)) return;
    e.preventDefault();
    const t = tsvToTable(text);
    insertBlock(t, t.length, t.length);
  }

  // Zellgrenzen (Positionen der nicht maskierten "|") einer Zeile
  function pipes(line) {
    const out = [];
    for (let i = 0; i < line.length; i++) if (line[i] === "|" && line[i - 1] !== "\\") out.push(i);
    return out;
  }

  // Zelle k einer Zeile markieren (Inhalt ohne Randleerzeichen)
  function selectCell(lineStart, line, k) {
    const p = pipes(line);
    let a = p[k] + 1, b = p[k + 1];
    while (a < b && line[a] === " ") a++;
    while (b > a && line[b - 1] === " ") b--;
    if (a === b) a = b = Math.min(p[k] + 2, p[k + 1]); // leere Zelle: Cursor hinein
    ta.setSelectionRange(lineStart + a, lineStart + b);
    updateActive();
  }

  // Tab / Umschalt+Tab springt zur nächsten / vorigen Zelle; am Ende eine neue Zeile
  function tableTab(back) {
    const v = ta.value, pos = ta.selectionStart;
    const ls = v.lastIndexOf("\n", pos - 1) + 1;
    let le = v.indexOf("\n", pos);
    if (le < 0) le = v.length;
    const line = v.slice(ls, le);
    if (!isRow(line)) return false;
    const p = pipes(line);
    const col = pos - ls;
    let k = p.findLastIndex((x) => x < col);
    if (k < 0) k = 0;
    const ncell = p.length - 1;

    if (!back && k + 1 < ncell) return selectCell(ls, line, k + 1), true;
    if (back && k > 0) return selectCell(ls, line, k - 1), true;

    // in die nächste/vorige Tabellenzeile (Trennzeile überspringen)
    let s = ls, e2 = le;
    for (;;) {
      if (back) {
        if (s === 0) return true;
        e2 = s - 1;
        s = v.lastIndexOf("\n", e2 - 1) + 1;
      } else {
        if (e2 >= v.length) break;
        s = e2 + 1;
        e2 = v.indexOf("\n", s);
        if (e2 < 0) e2 = v.length;
      }
      const l = v.slice(s, e2);
      if (isSep(l)) continue;
      if (!isRow(l)) break;
      return selectCell(s, l, back ? pipes(l).length - 2 : 0), true;
    }
    if (back) return true;
    // Ende der Tabelle: neue Zeile anhängen
    const row = "\n|" + "   |".repeat(ncell);
    replace(le, le, row, le + 3, le + 3);
    return true;
  }

  // --- Zustand der Knöpfe an der Cursorposition ------------------------------
  function updateActive() {
    if (!ta) return;
    const v = ta.value, s = ta.selectionStart, e = ta.selectionEnd;
    const ls = v.lastIndexOf("\n", s - 1) + 1;
    const le = v.indexOf("\n", s) < 0 ? v.length : v.indexOf("\n", s);
    const line = v.slice(ls, le);
    active = {
      bold: hasMark("bold", v, s, e) || insideMark(line, s - ls, "**"),
      italic: hasMark("italic", v, s, e) || insideMark(line, s - ls, "*"),
      strike: hasMark("strike", v, s, e) || insideMark(line, s - ls, "~~"),
      heading: blockRe.heading.test(line),
      bullet: blockRe.bullet.test(line),
      number: blockRe.number.test(line),
      table: isRow(line),
    };
  }

  // Liegt der Cursor innerhalb eines Paares von Markierungen in dieser Zeile?
  function insideMark(line, col, mark) {
    const re = mark === "**" ? /\*\*(?!\s)(.+?)(?<!\s)\*\*/g
      : mark === "~~" ? /~~(?!\s)(.+?)(?<!\s)~~/g
      : /(?<!\*)\*(?![\s*])(.+?)(?<![\s*])\*(?!\*)/g;
    for (const m of line.matchAll(re)) {
      if (col > m.index && col < m.index + m[0].length) return true;
    }
    return false;
  }
</script>

<div class="editor">
  <div class="bar" role="toolbar" aria-label="Formatierung">
    <button type="button" class="fmt b" class:on={active.bold} title={inline.bold.title} aria-label="Fett" aria-pressed={!!active.bold} onmousedown={(e) => e.preventDefault()} onclick={() => toggleInline("bold")}>B</button>
    <button type="button" class="fmt i" class:on={active.italic} title={inline.italic.title} aria-label="Kursiv" aria-pressed={!!active.italic} onmousedown={(e) => e.preventDefault()} onclick={() => toggleInline("italic")}>I</button>
    <button type="button" class="fmt s" class:on={active.strike} title={inline.strike.title} aria-label="Durchgestrichen" aria-pressed={!!active.strike} onmousedown={(e) => e.preventDefault()} onclick={() => toggleInline("strike")}>S</button>
    <button type="button" class="fmt h" class:on={active.heading} title="Zwischenüberschrift" aria-label="Zwischenüberschrift" aria-pressed={!!active.heading} onmousedown={(e) => e.preventDefault()} onclick={() => toggleBlock("heading")}>H</button>
    <span class="sep"></span>
    <button type="button" class="fmt" class:on={active.bullet} title="Aufzählung" aria-label="Aufzählung" aria-pressed={!!active.bullet} onmousedown={(e) => e.preventDefault()} onclick={() => toggleBlock("bullet")}>
      <svg viewBox="0 0 20 20" aria-hidden="true"><circle cx="4" cy="5" r="1.6"/><circle cx="4" cy="10" r="1.6"/><circle cx="4" cy="15" r="1.6"/><rect x="8" y="4" width="10" height="2" rx="1"/><rect x="8" y="9" width="10" height="2" rx="1"/><rect x="8" y="14" width="10" height="2" rx="1"/></svg>
    </button>
    <button type="button" class="fmt" class:on={active.number} title="Nummerierte Liste" aria-label="Nummerierte Liste" aria-pressed={!!active.number} onmousedown={(e) => e.preventDefault()} onclick={() => toggleBlock("number")}>
      <svg viewBox="0 0 20 20" aria-hidden="true"><text x="1.5" y="7" font-size="5.5" font-family="sans-serif" font-weight="700">1</text><text x="1.5" y="12.2" font-size="5.5" font-family="sans-serif" font-weight="700">2</text><text x="1.5" y="17.4" font-size="5.5" font-family="sans-serif" font-weight="700">3</text><rect x="8" y="4" width="10" height="2" rx="1"/><rect x="8" y="9" width="10" height="2" rx="1"/><rect x="8" y="14" width="10" height="2" rx="1"/></svg>
    </button>
    <span class="sep"></span>
    <div class="tablewrap">
      <button type="button" class="fmt" class:on={active.table || picker} title="Tabelle einfügen (markierter Text mit Tabulatoren, z. B. aus Excel, wird umgewandelt)" aria-label="Tabelle" aria-expanded={picker} onmousedown={(e) => e.preventDefault()} onclick={onTableButton}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M2.5 3h15A1.5 1.5 0 0 1 19 4.5v11a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 1 15.5v-11A1.5 1.5 0 0 1 2.5 3Zm0 1.6v2.9h15V4.6Zm0 4.5v2.6H7V9.1Zm6.1 0v2.6h2.8V9.1Zm4.4 0v2.6h4.5V9.1ZM2.5 13.3v2.1H7v-2.1Zm6.1 0v2.1h2.8v-2.1Zm4.4 0v2.1h4.5v-2.1Z"/></svg>
      </button>
      {#if picker}
        <div class="picker card" role="dialog" aria-label="Tabellengröße wählen" onmouseleave={() => (pick = { r: 0, c: 0 })}>
          <div class="cells" style="grid-template-columns: repeat({MAX_C}, 18px)">
            {#each Array(MAX_R + 1) as _, r}
              {#each Array(MAX_C) as _, c}
                <button
                  type="button"
                  class="cell"
                  class:hl={r <= pick.r && c < pick.c && pick.c > 0}
                  class:head={r === 0}
                  aria-label="{r} Zeilen, {c + 1} Spalten"
                  onmousedown={(e) => e.preventDefault()}
                  onmouseenter={() => (pick = { r, c: c + 1 })}
                  onfocus={() => (pick = { r, c: c + 1 })}
                  onclick={() => insertTable(Math.max(1, r), c + 1)}
                ></button>
              {/each}
            {/each}
          </div>
          <div class="small muted pinfo">
            {#if pick.c}{pick.c} Spalten · Kopfzeile + {Math.max(1, pick.r)} Zeilen{:else}Größe wählen{/if}
          </div>
        </div>
      {/if}
    </div>
    <span class="hint" title="Markdown-Text. Seitenumbruch: <pagebreak> in eine eigene Zeile schreiben.">
      {active.table ? "Tab: nächste Zelle" : "Markdown"}
    </span>
  </div>
  <textarea
    bind:this={ta}
    bind:value
    {id}
    {rows}
    aria-label={label}
    spellcheck="true"
    lang="de"
    {onkeydown}
    {onpaste}
    onblur={() => (picker = false)}
    onkeyup={updateActive}
    onclick={updateActive}
    onselect={updateActive}
    oninput={updateActive}
  ></textarea>
</div>

<style>
  .editor { border: 1px solid var(--line); border-radius: var(--radius); background: var(--panel); overflow: hidden; }
  .editor:focus-within { border-color: var(--accent); outline: 2px solid color-mix(in srgb, var(--accent) 45%, transparent); }
  .bar { display: flex; align-items: center; gap: 2px; padding: 4px 6px; border-bottom: 1px solid var(--line); background: var(--soft); }
  .fmt {
    width: 32px; height: 30px; padding: 0; justify-content: center; border: 1px solid transparent; background: none;
    font-family: Georgia, "Times New Roman", serif; font-size: 17px; color: var(--fg); border-radius: 4px;
  }
  .fmt:hover { background: var(--panel); border-color: var(--line); }
  .fmt.on { background: var(--panel); border-color: var(--line); color: var(--accent); }
  .b { font-weight: 700; }
  .i { font-style: italic; }
  .s { text-decoration: line-through; }
  .h { font-family: system-ui, sans-serif; font-size: 15px; font-weight: 600; }
  .fmt svg { width: 18px; height: 18px; fill: currentColor; }
  .sep { width: 1px; height: 20px; background: var(--line); margin: 0 6px; }
  .tablewrap { position: relative; }
  .picker { position: absolute; top: 34px; left: 0; z-index: 30; padding: .5rem; box-shadow: 0 8px 24px rgb(0 0 0 / .15); }
  .cells { display: grid; gap: 3px; }
  .cell { width: 18px; height: 16px; padding: 0; border: 1px solid var(--line); border-radius: 2px; background: var(--panel); }
  .cell.head { background: var(--soft); }
  .cell.hl { background: color-mix(in srgb, var(--accent) 35%, var(--panel)); border-color: var(--accent); }
  .pinfo { margin-top: .4rem; white-space: nowrap; }
  .hint { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .hint { margin-left: auto; font-size: .75rem; color: var(--muted); padding-right: 4px; }
  textarea { display: block; border: 0; border-radius: 0; outline: none; font-family: ui-monospace, "Cascadia Code", Menlo, monospace; font-size: 13px; padding: .6rem .7rem; }
  textarea:focus { outline: none; }
  @container (max-width: 380px) { .hint { display: none; } }
</style>
