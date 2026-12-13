// CodeMirror-Einrichtung für den Brieftext. Wird erst bei Bedarf geladen
// (eigener Chunk), damit die übrige Oberfläche schlank bleibt.
import { EditorState, StateEffect, RangeSetBuilder } from "@codemirror/state";
import { EditorView, keymap, Decoration, ViewPlugin, placeholder as cmPlaceholder, drawSelection } from "@codemirror/view";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { parser as mdParser, GFM } from "@lezer/markdown";
import { HighlightStyle, syntaxHighlighting, indentUnit, Language, LanguageSupport, defineLanguageFacet } from "@codemirror/language";
import { autocompletion, completionKeymap } from "@codemirror/autocomplete";
import { searchKeymap, highlightSelectionMatches } from "@codemirror/search";
import { tags as t } from "@lezer/highlight";
import { placeholderKey } from "./letter.js";

const highlight = HighlightStyle.define([
  { tag: t.heading, fontWeight: "700", color: "var(--accent)" },
  { tag: t.strong, fontWeight: "700" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strikethrough, textDecoration: "line-through" },
  { tag: [t.processingInstruction, t.meta, t.contentSeparator], color: "var(--muted)" },
  { tag: t.list, color: "var(--accent)" },
  { tag: [t.angleBracket, t.tagName, t.attributeName], color: "var(--warn)" },
  { tag: t.link, color: "var(--accent)", textDecoration: "underline" },
  { tag: t.monospace, color: "var(--muted)" },
]);

const theme = EditorView.theme({
  "&": { backgroundColor: "var(--panel)", color: "var(--fg)", fontSize: "13px" },
  ".cm-scroller": { fontFamily: 'ui-monospace, "Cascadia Code", Menlo, monospace', lineHeight: "1.55", minHeight: "330px" },
  ".cm-content": { padding: ".6rem .2rem", caretColor: "var(--fg)" },
  "&.cm-focused": { outline: "none" },
  ".cm-cursor": { borderLeftColor: "var(--fg)" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": {
    backgroundColor: "color-mix(in srgb, var(--accent) 30%, transparent) !important",
  },
  ".cm-placeholder": { color: "var(--muted)" },
  ".cm-ph": { borderRadius: "3px", padding: "0 1px" },
  ".cm-ph-ok": { backgroundColor: "color-mix(in srgb, var(--ok) 18%, transparent)" },
  ".cm-ph-empty": { backgroundColor: "color-mix(in srgb, var(--warn) 22%, transparent)" },
  ".cm-ph-bad": { backgroundColor: "color-mix(in srgb, var(--err) 22%, transparent)", textDecoration: "wavy underline var(--err)" },
  ".cm-tooltip": { backgroundColor: "var(--panel)", border: "1px solid var(--line)", borderRadius: "6px" },
  ".cm-tooltip-autocomplete ul li[aria-selected]": { backgroundColor: "var(--accent)", color: "var(--accent-fg)" },
  ".cm-completionDetail": { fontStyle: "normal", opacity: ".7", marginLeft: "1em" },
});

// Markdown mit GFM (Tabellen, Durchstreichen); ohne eingebettete HTML/CSS/JS-
// Sprachen, die @codemirror/lang-markdown mitbringen würde (spart ~450 KB).
const markdownSupport = new LanguageSupport(new Language(defineLanguageFacet(), mdParser.configure([GFM]), [], "markdown"));

const PH = /\{\{\s*([^{}]{1,80}?)\s*\}\}/g;
const refresh = StateEffect.define();

/** Platzhalter einfärben: bekannt (grün), leer (gelb), unbekannt (rot). */
function placeholderMarks(getVars) {
  const build = (view) => {
    const b = new RangeSetBuilder();
    const vars = getVars();
    for (const { from, to } of view.visibleRanges) {
      const text = view.state.doc.sliceString(from, to);
      for (const m of text.matchAll(PH)) {
        const k = placeholderKey(m[1]);
        let cls = "cm-ph-bad", title = "Unbekannter Platzhalter";
        if (k in vars) {
          cls = vars[k] ? "cm-ph-ok" : "cm-ph-empty";
          title = vars[k] ? "→ " + vars[k] : "leer";
        } else if (/^(heute|datum|jahr)$/.test(k)) {
          cls = "cm-ph-ok";
          title = "wird beim Erzeugen eingesetzt";
        } else if (/^(empfaenger|absender)\./.test(k)) {
          cls = "cm-ph-empty";
          title = "für diesen Brief leer";
        }
        b.add(from + m.index, from + m.index + m[0].length, Decoration.mark({ class: "cm-ph " + cls, attributes: { title } }));
      }
    }
    return b.finish();
  };
  return ViewPlugin.fromClass(
    class {
      constructor(view) {
        this.decorations = build(view);
      }
      update(u) {
        if (u.docChanged || u.viewportChanged || u.transactions.some((tr) => tr.effects.some((e) => e.is(refresh)))) {
          this.decorations = build(u.view);
        }
      }
    },
    { decorations: (v) => v.decorations },
  );
}

/** Autovervollständigung nach "{{". */
function placeholderCompletion(getOptions) {
  return (ctx) => {
    const m = ctx.matchBefore(/\{\{[^{}\n]{0,60}$/);
    if (!m) return null;
    const after = ctx.state.doc.sliceString(ctx.pos, ctx.pos + 2);
    return {
      from: m.from,
      to: after === "}}" ? ctx.pos + 2 : ctx.pos,
      options: getOptions().map((o) => ({
        label: `{{${o.name}}}`,
        detail: o.detail,
        info: o.info,
        type: "variable",
        apply: `{{${o.name}}}`,
      })),
      filter: true,
    };
  };
}

/**
 * Erzeugt den Editor.
 * opts: { parent, doc, label, onChange(doc), onSelection(), keys: {bold, italic, strike, tab(back)}, onPaste(e), getVars(), getOptions() }
 */
export function createEditor(opts) {
  const keys = [
    { key: "Enter", run: () => opts.keys.enter() },
    { key: "Mod-b", run: () => (opts.keys.bold(), true) },
    { key: "Mod-i", run: () => (opts.keys.italic(), true) },
    { key: "Mod-Shift-x", run: () => (opts.keys.strike(), true) },
    // Tab nur in Tabellen abfangen, sonst verlässt Tab das Feld (Tastaturbedienung)
    { key: "Tab", run: () => opts.keys.tab(false), shift: () => opts.keys.tab(true) },
  ];
  const view = new EditorView({
    parent: opts.parent,
    state: EditorState.create({
      doc: opts.doc,
      extensions: [
        history(),
        drawSelection(),
        EditorView.lineWrapping,
        indentUnit.of("   "),
        markdownSupport,
        syntaxHighlighting(highlight),
        highlightSelectionMatches(),
        autocompletion({ override: [placeholderCompletion(opts.getOptions)], icons: false }),
        placeholderMarks(opts.getVars),
        keymap.of([...completionKeymap, ...keys, ...historyKeymap, ...searchKeymap, ...defaultKeymap]),
        cmPlaceholder(opts.placeholder ?? ""),
        EditorView.contentAttributes.of({ spellcheck: "true", lang: "de", "aria-label": opts.label, "aria-multiline": "true" }),
        EditorView.domEventHandlers({ paste: (e) => opts.onPaste(e) }),
        EditorView.updateListener.of((u) => {
          if (u.docChanged) opts.onChange(u.state.doc.toString());
          if (u.docChanged || u.selectionSet) opts.onSelection();
        }),
        theme,
      ],
    }),
  });
  return {
    view,
    /** Platzhalter neu einfärben (z. B. nach Empfängerwechsel). */
    refreshMarks: () => view.dispatch({ effects: refresh.of(null) }),
    /** Text von außen setzen (Vorlagenwechsel, neuer Brief). */
    setDoc(text) {
      if (text === view.state.doc.toString()) return;
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } });
    },
  };
}
