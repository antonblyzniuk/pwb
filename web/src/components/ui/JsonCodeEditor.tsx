import {
  autocompletion,
  closeBrackets,
  closeBracketsKeymap,
  completionKeymap,
} from "@codemirror/autocomplete";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { json, jsonParseLinter } from "@codemirror/lang-json";
import {
  bracketMatching,
  defaultHighlightStyle,
  foldGutter,
  foldKeymap,
  HighlightStyle,
  indentOnInput,
  indentUnit,
  syntaxHighlighting,
} from "@codemirror/language";
import { linter, lintGutter, lintKeymap } from "@codemirror/lint";
import { highlightSelectionMatches, searchKeymap } from "@codemirror/search";
import { Annotation, Compartment, EditorState } from "@codemirror/state";
import {
  drawSelection,
  dropCursor,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  highlightSpecialChars,
  keymap,
  lineNumbers,
  rectangularSelection,
} from "@codemirror/view";
import { tags } from "@lezer/highlight";
import { useLayoutEffect, useRef } from "preact/hooks";

import { useThemeStore } from "../../store/themeStore";

/** GitHub's colours */
const colours = (of: Record<"bracket" | "key" | "number" | "null" | "text" | "bool", string>) =>
  syntaxHighlighting(
    HighlightStyle.define([
      { tag: tags.bracket, color: of.bracket },
      { tag: tags.propertyName, color: of.key },
      { tag: tags.number, color: of.number },
      { tag: tags.keyword, color: of.null },
      { tag: tags.string, color: of.text },
      { tag: tags.bool, color: of.bool },
    ]),
  );

const SELECTION =
  "&.cm-focused .cm-selectionBackground, & .cm-line::selection, & .cm-selectionLayer .cm-selectionBackground, .cm-content ::selection";

const light = [
  EditorView.theme({
    "&": { backgroundColor: "#fff", color: "#24292e" },
    ".cm-gutters": { backgroundColor: "#fff", color: "#6e7781" },
    ".cm-activeLineGutter": {},
    [SELECTION]: { background: "#BBDFFF !important" },
    "& .cm-selectionMatch": { backgroundColor: "#BBDFFF" },
  }),
  colours({
    bracket: "#6a737d",
    key: "#6f42c1",
    number: "#005cc5",
    null: "#d73a49",
    text: "#032f62",
    bool: "#e36209",
  }),
];

const dark = [
  EditorView.theme(
    {
      "&": { backgroundColor: "#0f172a", color: "#c9d1d9" },
      ".cm-gutters": {
        backgroundColor: "#1e293b",
        color: "#475569",
        borderRightColor: "transparent",
      },
      ".cm-content": { caretColor: "#94a3b8" },
      ".cm-cursor, .cm-dropCursor": { borderLeftColor: "#94a3b8" },
      ".cm-activeLine": { backgroundColor: "rgba(255,255,255,0.025)" },
      ".cm-activeLineGutter": { backgroundColor: "rgba(255,255,255,0.025)" },
      [SELECTION]: { background: "rgba(148,163,184,0.2) !important" },
      "& .cm-selectionMatch": { backgroundColor: "rgba(148,163,184,0.12)" },
    },
    { dark: true },
  ),
  colours({
    bracket: "#8b949e",
    key: "#d2a8ff",
    number: "#79c0ff",
    null: "#ff7b72",
    text: "#a5d6ff",
    bool: "#ffab70",
  }),
];

const setup = [
  lineNumbers(),
  highlightActiveLineGutter(),
  highlightSpecialChars(),
  history(),
  foldGutter(),
  drawSelection(),
  dropCursor(),
  EditorState.allowMultipleSelections.of(true),
  indentOnInput(),
  syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
  bracketMatching(),
  closeBrackets(),
  autocompletion(),
  rectangularSelection(),
  highlightActiveLine(),
  highlightSelectionMatches(),
  indentUnit.of("  "),
  keymap.of([
    ...closeBracketsKeymap,
    ...defaultKeymap,
    ...searchKeymap,
    ...historyKeymap,
    ...foldKeymap,
    ...completionKeymap,
    ...lintKeymap,
  ]),
  keymap.of([indentWithTab]),
];
const language = [
  json(),
  linter(jsonParseLinter()),
  lintGutter(),
  EditorView.theme({ ".cm-scroller": { overscrollBehavior: "contain" } }),
];

/** Marks a change that the page made, not the person who types. */
const fromOutside = Annotation.define<boolean>();

interface JsonCodeEditorProps {
  value: string;
  onChange: (value: string) => void;
  height: string;
}

export function JsonCodeEditor({ value, onChange, height }: JsonCodeEditorProps) {
  const place = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const theme = useRef(new Compartment()).current;
  const change = useRef(onChange);
  change.current = onChange;
  const colourScheme = useThemeStore().theme === "dark" ? dark : light;

  useLayoutEffect(() => {
    const editor = new EditorView({
      parent: place.current!,
      doc: value,
      extensions: [
        EditorView.updateListener.of((update) => {
          if (!update.docChanged || update.transactions.some((t) => t.annotation(fromOutside))) return;
          change.current(update.state.doc.toString());
        }),
        EditorView.theme({ "&": { height }, "& .cm-scroller": { height: "100% !important" } }),
        setup,
        theme.of(colourScheme),
        language,
      ],
    });
    view.current = editor;
    return () => editor.destroy();
  }, []);

  useLayoutEffect(() => {
    view.current!.dispatch({ effects: theme.reconfigure(colourScheme) });
  }, [colourScheme]);

  useLayoutEffect(() => {
    const { doc } = view.current!.state;
    if (doc.toString() === value) return;
    view.current!.dispatch({
      changes: { from: 0, to: doc.length, insert: value },
      annotations: fromOutside.of(true),
    });
  }, [value]);

  return (
    <div className="rounded-xl overflow-hidden border border-slate-200 dark:border-slate-700/50 text-xs">
      <div ref={place} className="cm-theme" />
    </div>
  );
}
