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
    <span class="hint">Markdown · Seitenumbruch: &lt;pagebreak&gt;</span>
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
  .hint { margin-left: auto; font-size: .75rem; color: var(--muted); padding-right: 4px; }
  textarea { display: block; border: 0; border-radius: 0; outline: none; font-family: ui-monospace, "Cascadia Code", Menlo, monospace; font-size: 13px; padding: .6rem .7rem; }
  textarea:focus { outline: none; }
  @container (max-width: 380px) { .hint { display: none; } }
</style>
